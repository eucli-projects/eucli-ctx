package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

const maxStderrBytes = 64 * 1024

// Options configures execution safety boundaries for a command preset.
type Options struct {
	TimeoutMs      int
	MaxOutputBytes int
}

// Result holds verbatim stdout and timing metadata from an external command preset.
type Result struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr,omitempty"`
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
}

// Executor runs a command-kind preset and returns its raw stdout verbatim.
type Executor interface {
	Run(ctx context.Context, preset model.Preset, opts Options) (Result, error)
}

// OSExecutor executes real local OS commands without any protocol wrapper.
type OSExecutor struct{}

// NewOSExecutor creates a production OS process executor.
func NewOSExecutor() *OSExecutor {
	return &OSExecutor{}
}

// Run executes preset.Command with preset.Args/Env/WorkDir, enforcing timeout,
// output size cap, and full process-tree termination on abort.
func (e *OSExecutor) Run(ctx context.Context, preset model.Preset, opts Options) (Result, error) {
	timeoutMs, maxOut, err := resolveRunConfig(preset, opts)
	if err != nil {
		return Result{}, err
	}
	if err := validateWorkDir(preset.ID, preset.WorkDir); err != nil {
		return Result{}, err
	}

	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	cmd := buildExecCmd(preset)
	stdoutPipe, stderrPipe, err := openPipes(cmd)
	if err != nil {
		return Result{}, err
	}

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Result{}, classifyStartError(preset, err)
	}

	guard := attachProcessGuard(cmd)
	defer guard.Close()

	stdoutBuf, stderrBuf, overflowed, timedOut, waitErr := collectAndWait(runCtx, cmd, guard, stdoutPipe, stderrPipe, maxOut)
	elapsed := time.Since(start).Milliseconds()

	if err := classifyCompletionError(preset, runCtx, waitErr, overflowed, timedOut, timeoutMs, maxOut, stderrBuf); err != nil {
		return Result{}, err
	}

	out := stdoutBuf
	if preset.TrimTrailingNewline {
		out = strings.TrimRight(out, "\r\n")
	}
	return Result{
		Stdout:     out,
		Stderr:     strings.TrimSpace(stderrBuf),
		ExitCode:   0,
		DurationMs: elapsed,
	}, nil
}

func resolveRunConfig(preset model.Preset, opts Options) (int, int, error) {
	if preset.Kind != model.KindCommand {
		return 0, 0, exitcode.Validation(fmt.Sprintf("预设 %q 不是程序型预设（kind=%s）", preset.ID, preset.Kind))
	}
	if strings.TrimSpace(preset.Command) == "" {
		return 0, 0, exitcode.Validation(fmt.Sprintf("程序型预设 %q 缺少 command", preset.ID))
	}
	timeoutMs := opts.TimeoutMs
	if preset.TimeoutMs > 0 {
		timeoutMs = preset.TimeoutMs
	}
	if timeoutMs <= 0 {
		timeoutMs = model.DefaultTimeoutMs
	}
	maxOut := opts.MaxOutputBytes
	if maxOut <= 0 {
		maxOut = model.DefaultMaxOutputBytes
	}
	return timeoutMs, maxOut, nil
}

func validateWorkDir(presetID, workDir string) error {
	wd := strings.TrimSpace(workDir)
	if wd == "" {
		return nil
	}
	info, err := os.Stat(wd)
	if err != nil {
		return exitcode.CommandErr(
			"COMMAND_WORKDIR_INVALID",
			fmt.Sprintf("预设 %q 的工作目录不可访问：%s（%v）", presetID, wd, err),
			err,
		).WithDetail("presetId", presetID).WithDetail("workDir", wd)
	}
	if !info.IsDir() {
		return exitcode.CommandErr(
			"COMMAND_WORKDIR_INVALID",
			fmt.Sprintf("预设 %q 的工作目录不是文件夹：%s", presetID, wd),
			nil,
		).WithDetail("presetId", presetID).WithDetail("workDir", wd)
	}
	return nil
}

func buildExecCmd(preset model.Preset) *exec.Cmd {
	cmd := exec.Command(preset.Command, preset.Args...)
	prepareCmd(cmd)
	if wd := strings.TrimSpace(preset.WorkDir); wd != "" {
		cmd.Dir = wd
	}
	if len(preset.Env) > 0 {
		env := append([]string(nil), os.Environ()...)
		for k, v := range preset.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	return cmd
}

func openPipes(cmd *exec.Cmd) (io.ReadCloser, io.ReadCloser, error) {
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, exitcode.InternalErr("创建标准输出管道失败", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, exitcode.InternalErr("创建标准错误管道失败", err)
	}
	return stdoutPipe, stderrPipe, nil
}

func classifyStartError(preset model.Preset, err error) error {
	if errors.Is(err, exec.ErrNotFound) || os.IsNotExist(err) {
		return exitcode.CommandErr(
			"COMMAND_NOT_FOUND",
			fmt.Sprintf("预设 %q 的外部程序未找到：%s", preset.ID, preset.Command),
			err,
		).WithDetail("presetId", preset.ID).WithDetail("command", preset.Command)
	}
	return exitcode.CommandErr(
		"COMMAND_START_FAILED",
		fmt.Sprintf("预设 %q 启动外部程序 %q 失败：%v", preset.ID, preset.Command, err),
		err,
	).WithDetail("presetId", preset.ID).WithDetail("command", preset.Command)
}

func collectAndWait(
	runCtx context.Context,
	cmd *exec.Cmd,
	guard *processGuard,
	stdoutPipe, stderrPipe io.ReadCloser,
	maxOut int,
) (string, string, bool, bool, error) {
	var (
		overflowed atomic.Bool
		timedOut   atomic.Bool
		doneCh     = make(chan struct{})
		stdoutBuf  bytes.Buffer
		stderrBuf  bytes.Buffer
		wg         sync.WaitGroup
	)

	go func() {
		select {
		case <-runCtx.Done():
			if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				timedOut.Store(true)
			}
			guard.TerminateTree()
		case <-doneCh:
		}
	}()

	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&stdoutBuf, io.LimitReader(stdoutPipe, int64(maxOut)+1))
		if stdoutBuf.Len() > maxOut {
			overflowed.Store(true)
			guard.TerminateTree()
			_, _ = io.Copy(io.Discard, stdoutPipe)
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&stderrBuf, io.LimitReader(stderrPipe, maxStderrBytes))
		_, _ = io.Copy(io.Discard, stderrPipe)
	}()

	wg.Wait()
	waitErr := cmd.Wait()
	close(doneCh)
	return stdoutBuf.String(), stderrBuf.String(), overflowed.Load(), timedOut.Load(), waitErr
}

func classifyCompletionError(
	preset model.Preset,
	runCtx context.Context,
	waitErr error,
	overflowed, timedOut bool,
	timeoutMs, maxOut int,
	rawStderr string,
) error {
	if overflowed {
		return exitcode.CommandErr(
			"COMMAND_OUTPUT_TOO_LARGE",
			fmt.Sprintf("预设 %q 的标准输出超过上限 %d 字节，已中止执行", preset.ID, maxOut),
			nil,
		).WithDetail("presetId", preset.ID).WithDetail("maxOutputBytes", maxOut)
	}
	if timedOut || errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return exitcode.CommandErr(
			"COMMAND_TIMEOUT",
			fmt.Sprintf("预设 %q 执行超过 %d 毫秒超时限制，已清理子进程树", preset.ID, timeoutMs),
			runCtx.Err(),
		).WithDetail("presetId", preset.ID).WithDetail("timeoutMs", timeoutMs)
	}
	if runCtx.Err() != nil {
		return exitcode.CommandErr(
			"COMMAND_CANCELED",
			fmt.Sprintf("预设 %q 执行被取消：%v", preset.ID, runCtx.Err()),
			runCtx.Err(),
		).WithDetail("presetId", preset.ID)
	}
	if waitErr == nil {
		return nil
	}
	code := -1
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		code = exitErr.ExitCode()
	}
	stderrText := strings.TrimSpace(rawStderr)
	msg := fmt.Sprintf("预设 %q 执行失败（退出码 %d）", preset.ID, code)
	if stderrText != "" {
		msg += "：" + excerpt(stderrText, 400)
	}
	return exitcode.CommandErr("COMMAND_FAILED", msg, waitErr).
		WithDetail("presetId", preset.ID).
		WithDetail("command", preset.Command).
		WithDetail("exitCode", code).
		WithDetail("stderr", excerpt(stderrText, 1024))
}

func excerpt(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
