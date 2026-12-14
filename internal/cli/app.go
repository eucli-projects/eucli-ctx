package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	euclictx "eucli-ctx"
	"eucli-ctx/internal/datadir"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/store"
)

type globalFlags struct {
	dataDirProvided bool
	dataDir         string
	jsonOutput      bool
	showHelp        bool
	showVersion     bool
}

type runtimeEnv struct {
	globals globalFlags
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	dataDir *datadir.Resolved
}

type jsonMeta struct {
	Version       string `json:"version"`
	DataDir       string `json:"dataDir,omitempty"`
	DataDirSource string `json:"dataDirSource,omitempty"`
	IsOverride    bool   `json:"isOverride,omitempty"`
}

type jsonSuccess struct {
	OK      bool     `json:"ok"`
	Command string   `json:"command"`
	Data    any      `json:"data"`
	Meta    jsonMeta `json:"meta"`
}

type jsonFailure struct {
	OK    bool               `json:"ok"`
	Error *exitcode.AppError `json:"error"`
	Meta  jsonMeta           `json:"meta"`
}

// Run executes the ectx CLI and returns the semantic exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	globals, rest, err := extractGlobalFlags(args)
	env := &runtimeEnv{
		globals: globals,
		stdin:   stdin,
		stdout:  stdout,
		stderr:  stderr,
	}
	if err != nil {
		return env.fail(err)
	}

	if globals.showVersion && len(rest) == 0 {
		return env.runVersion()
	}
	if len(rest) == 0 {
		env.out(rootHelp())
		return exitcode.OK
	}

	cmd := rest[0]
	subArgs := rest[1:]

	if cmd == "help" {
		return env.runHelp(subArgs)
	}
	if cmd == "version" {
		if globals.showHelp {
			env.out(versionHelp())
			return exitcode.OK
		}
		if len(subArgs) > 0 {
			return env.fail(exitcode.InvalidArg(fmt.Sprintf("version 命令不接受多余参数：%s", strings.Join(subArgs, " "))))
		}
		return env.runVersion()
	}
	if cmd == "guide" {
		if globals.showHelp {
			env.out(guideHelp())
			return exitcode.OK
		}
		return env.runGuide(subArgs)
	}

	if globals.showHelp {
		return env.showCommandHelp(cmd, subArgs)
	}

	var runErr error
	switch cmd {
	case "config":
		runErr = env.runConfig(subArgs)
	case "upstream":
		runErr = env.runUpstream(subArgs)
	case "preset":
		runErr = env.runPreset(subArgs)
	case "get":
		runErr = env.runGet(context.Background(), subArgs)
	default:
		runErr = exitcode.InvalidArg(fmt.Sprintf("未知命令 %q（运行 `ectx --help` 查看可用命令）", cmd))
	}

	if runErr != nil {
		return env.fail(runErr)
	}
	return exitcode.OK
}

func extractGlobalFlags(args []string) (globalFlags, []string, error) {
	var g globalFlags
	rest := make([]string, 0, len(args))
	stopParsing := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if stopParsing {
			rest = append(rest, arg)
			continue
		}
		if arg == "--" {
			stopParsing = true
			rest = append(rest, arg)
			continue
		}
		switch {
		case arg == "--json":
			g.jsonOutput = true
		case arg == "-h" || arg == "--help":
			g.showHelp = true
		case arg == "-v" || arg == "--version":
			g.showVersion = true
		case arg == "--data-dir":
			if i+1 >= len(args) {
				return g, nil, exitcode.InvalidArg("选项 --data-dir 缺少目录路径参数")
			}
			i++
			g.dataDirProvided = true
			g.dataDir = args[i]
		case strings.HasPrefix(arg, "--data-dir="):
			g.dataDirProvided = true
			g.dataDir = strings.TrimPrefix(arg, "--data-dir=")
		default:
			rest = append(rest, arg)
		}
	}
	return g, rest, nil
}

func (e *runtimeEnv) openStore() (*store.Store, error) {
	resolved, err := datadir.Resolve(e.globals.dataDirProvided, e.globals.dataDir)
	if err != nil {
		return nil, err
	}
	e.dataDir = &resolved
	return store.New(resolved), nil
}

func (e *runtimeEnv) meta() jsonMeta {
	m := jsonMeta{Version: euclictx.Version()}
	if e.dataDir != nil {
		m.DataDir = e.dataDir.Path
		m.DataDirSource = e.dataDir.Source
		m.IsOverride = e.dataDir.IsOverride
	}
	return m
}

func (e *runtimeEnv) emitJSON(command string, data any) error {
	payload := jsonSuccess{
		OK:      true,
		Command: command,
		Data:    data,
		Meta:    e.meta(),
	}
	return writeJSON(e.stdout, payload)
}

func (e *runtimeEnv) fail(err error) int {
	appErr := exitcode.FromError(err)
	if e.globals.jsonOutput {
		payload := jsonFailure{
			OK:    false,
			Error: appErr,
			Meta:  e.meta(),
		}
		_ = writeJSON(e.stdout, payload)
	} else {
		e.errf("错误 [%s]：%s\n", appErr.Code, appErr.Message)
	}
	return appErr.ExitCode
}

func (e *runtimeEnv) out(s string) {
	_, _ = io.WriteString(e.stdout, s)
}

func (e *runtimeEnv) outln(args ...any) {
	_, _ = fmt.Fprintln(e.stdout, args...)
}

func (e *runtimeEnv) outf(format string, args ...any) {
	_, _ = fmt.Fprintf(e.stdout, format, args...)
}

func (e *runtimeEnv) errf(format string, args ...any) {
	_, _ = fmt.Fprintf(e.stderr, format, args...)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return exitcode.InternalErr(fmt.Sprintf("输出 JSON 失败：%v", err), err)
	}
	return nil
}

func (e *runtimeEnv) runVersion() int {
	v := euclictx.Version()
	if e.globals.jsonOutput {
		_ = e.emitJSON("version", map[string]string{
			"name":    "ectx",
			"version": v,
		})
		return exitcode.OK
	}
	e.outf("ectx %s\n", v)
	return exitcode.OK
}

func (e *runtimeEnv) readInputSource(pathOrDash string) ([]byte, error) {
	if pathOrDash == "-" {
		raw, err := io.ReadAll(e.stdin)
		if err != nil {
			return nil, exitcode.InvalidArg(fmt.Sprintf("读取 stdin 失败：%v", err))
		}
		return bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), nil
	}
	raw, err := os.ReadFile(pathOrDash)
	if err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("读取文件 %q 失败：%v", pathOrDash, err))
	}
	return bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), nil
}

func parseIntFlag(name, raw string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, exitcode.InvalidArg(fmt.Sprintf("选项 %s 需要整数值，收到 %q", name, raw))
	}
	return v, nil
}

func parseInt64Flag(name, raw string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, exitcode.InvalidArg(fmt.Sprintf("选项 %s 需要整数值，收到 %q", name, raw))
	}
	return v, nil
}

func parseKeyValue(flagName, raw string) (string, string, error) {
	idx := strings.IndexByte(raw, '=')
	if idx <= 0 {
		return "", "", exitcode.InvalidArg(fmt.Sprintf("选项 %s 需要 KEY=VALUE 格式，收到 %q", flagName, raw))
	}
	key := strings.TrimSpace(raw[:idx])
	val := raw[idx+1:]
	if key == "" {
		return "", "", exitcode.InvalidArg(fmt.Sprintf("选项 %s 的键名不能为空", flagName))
	}
	return key, val, nil
}

func nextFlagValue(args []string, idx *int, flagName string) (string, error) {
	if *idx+1 >= len(args) {
		return "", exitcode.InvalidArg(fmt.Sprintf("选项 %s 缺少参数值", flagName))
	}
	*idx++
	return args[*idx], nil
}

func splitFlagToken(arg string) (string, string, bool) {
	if !strings.HasPrefix(arg, "--") {
		return arg, "", false
	}
	if idx := strings.IndexByte(arg, '='); idx > 0 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}
