package runner_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/runner"
)

// TestHelperProcess serves as an in-binary cross-platform external command for runner tests.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ECTX_RUNNER_HELPER") != "1" {
		return
	}
	mode := os.Getenv("ECTX_HELPER_MODE")
	switch mode {
	case "echo":
		_, _ = fmt.Fprint(os.Stdout, os.Getenv("ECTX_HELPER_OUT"))
		os.Exit(0)
	case "cwd":
		wd, _ := os.Getwd()
		_, _ = fmt.Fprint(os.Stdout, wd)
		os.Exit(0)
	case "fail":
		_, _ = fmt.Fprintln(os.Stderr, "boom diagnostic stderr")
		os.Exit(7)
	case "sleep":
		time.Sleep(5 * time.Second)
		os.Exit(0)
	case "big":
		_, _ = fmt.Fprint(os.Stdout, strings.Repeat("A", 4096))
		os.Exit(0)
	default:
		os.Exit(0)
	}
}

func helperPreset(mode string, extraEnv map[string]string) model.Preset {
	env := map[string]string{
		"ECTX_RUNNER_HELPER": "1",
		"ECTX_HELPER_MODE":   mode,
	}
	for k, v := range extraEnv {
		env[k] = v
	}
	return model.Preset{
		SchemaVersion: model.SchemaVersion,
		ID:            "cmd-" + mode,
		Kind:          model.KindCommand,
		Command:       os.Args[0],
		Args:          []string{"-test.run=^TestHelperProcess$"},
		Env:           env,
	}
}

func TestRunnerRawStdoutAndTrimOption(t *testing.T) {
	exec := runner.NewOSExecutor()
	raw := "第一行\n含字面占位符 {{not-a-ref}}\n"
	p := helperPreset("echo", map[string]string{"ECTX_HELPER_OUT": raw})

	res, err := exec.Run(context.Background(), p, runner.Options{TimeoutMs: 5000, MaxOutputBytes: 1024 * 1024})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.Stdout != raw {
		t.Fatalf("raw stdout = %q, want %q", res.Stdout, raw)
	}

	p.TrimTrailingNewline = true
	resTrim, err := exec.Run(context.Background(), p, runner.Options{TimeoutMs: 5000, MaxOutputBytes: 1024 * 1024})
	if err != nil {
		t.Fatalf("Run trim failed: %v", err)
	}
	if resTrim.Stdout != strings.TrimRight(raw, "\r\n") {
		t.Fatalf("trimmed stdout = %q, want %q", resTrim.Stdout, strings.TrimRight(raw, "\r\n"))
	}
}

func TestRunnerWorkDirAndMissingWorkDir(t *testing.T) {
	exec := runner.NewOSExecutor()
	dir := t.TempDir()
	p := helperPreset("cwd", nil)
	p.WorkDir = dir

	res, err := exec.Run(context.Background(), p, runner.Options{TimeoutMs: 5000, MaxOutputBytes: 1024 * 1024})
	if err != nil {
		t.Fatalf("Run cwd failed: %v", err)
	}
	evalWant, _ := filepath.EvalSymlinks(dir)
	evalGot, _ := filepath.EvalSymlinks(strings.TrimSpace(res.Stdout))
	if !strings.EqualFold(evalGot, evalWant) {
		t.Fatalf("cwd = %q, want %q", evalGot, evalWant)
	}

	p.WorkDir = filepath.Join(dir, "does-not-exist")
	_, err = exec.Run(context.Background(), p, runner.Options{TimeoutMs: 5000, MaxOutputBytes: 1024 * 1024})
	if err == nil {
		t.Fatalf("expected error for missing WorkDir")
	}
}

func TestRunnerNonZeroTimeoutAndOutputLimit(t *testing.T) {
	exec := runner.NewOSExecutor()

	// Non-zero exit fails fast with COMMAND_FAILED and stderr summary.
	_, err := exec.Run(context.Background(), helperPreset("fail", nil), runner.Options{TimeoutMs: 5000, MaxOutputBytes: 1024 * 1024})
	if err == nil {
		t.Fatalf("expected COMMAND_FAILED")
	}
	appErr := exitcode.FromError(err)
	if appErr.Code != "COMMAND_FAILED" || appErr.ExitCode != exitcode.CommandFailed || !strings.Contains(appErr.Message, "boom diagnostic") {
		t.Fatalf("unexpected non-zero error: code=%s exit=%d msg=%q", appErr.Code, appErr.ExitCode, appErr.Message)
	}

	// Timeout aborts quickly with COMMAND_TIMEOUT.
	start := time.Now()
	_, err = exec.Run(context.Background(), helperPreset("sleep", nil), runner.Options{TimeoutMs: 250, MaxOutputBytes: 1024 * 1024})
	if err == nil {
		t.Fatalf("expected COMMAND_TIMEOUT")
	}
	if exitcode.FromError(err).Code != "COMMAND_TIMEOUT" {
		t.Fatalf("got code=%s, want COMMAND_TIMEOUT", exitcode.FromError(err).Code)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("timeout took too long: %v", time.Since(start))
	}

	// Output exceeding MaxOutputBytes fails with COMMAND_OUTPUT_TOO_LARGE.
	_, err = exec.Run(context.Background(), helperPreset("big", nil), runner.Options{TimeoutMs: 5000, MaxOutputBytes: 512})
	if err == nil {
		t.Fatalf("expected COMMAND_OUTPUT_TOO_LARGE")
	}
	if exitcode.FromError(err).Code != "COMMAND_OUTPUT_TOO_LARGE" {
		t.Fatalf("got code=%s, want COMMAND_OUTPUT_TOO_LARGE", exitcode.FromError(err).Code)
	}
}
