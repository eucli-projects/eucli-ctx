package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	euclictx "eucli-ctx"
	"eucli-ctx/internal/datadir"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/graph"
	"eucli-ctx/internal/store"
)

type appContext struct {
	stdin        io.Reader
	stdout       io.Writer
	stderr       io.Writer
	jsonMode     bool
	dataDirSet   bool
	dataDirValue string
	stdinUsed    bool
}

type jsonEnvelope struct {
	OK    bool               `json:"ok"`
	Data  any                `json:"data,omitempty"`
	Error *exitcode.AppError `json:"error,omitempty"`
}

// Run is the main CLI entry point returning a semantic exit code.
func Run(rawArgs []string, stdin io.Reader, stdout, stderr io.Writer) int {
	app := &appContext{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	}

	args, showHelp, showVersion, err := app.extractGlobalFlags(rawArgs)
	if err != nil {
		return app.writeError(err)
	}
	if showVersion {
		return app.cmdVersion()
	}
	if showHelp && len(args) == 0 {
		_, _ = fmt.Fprint(app.stdout, mainHelpText())
		return exitcode.OK
	}
	if len(args) == 0 {
		_, _ = fmt.Fprint(app.stdout, mainHelpText())
		return exitcode.OK
	}

	cmd := strings.ToLower(args[0])
	rest := args[1:]
	if showHelp {
		return app.cmdHelp([]string{cmd})
	}

	var runErr error
	switch cmd {
	case "get":
		runErr = app.cmdGet(rest)
	case "portal":
		runErr = app.cmdPortal(rest)
	case "preset":
		runErr = app.cmdPreset(rest)
	case "search":
		runErr = app.cmdSearch(rest)
	case "index":
		runErr = app.cmdIndex(rest)
	case "config":
		runErr = app.cmdConfig(rest)
	case "guide":
		runErr = app.cmdGuide(rest)
	case "version":
		return app.cmdVersion()
	case "help":
		return app.cmdHelp(rest)
	default:
		runErr = exitcode.InvalidArg(fmt.Sprintf("未知命令 %q；运行 ectx --help 查看所有可用命令", args[0]))
	}
	if runErr != nil {
		return app.writeError(runErr)
	}
	return exitcode.OK
}

// extractGlobalFlags pulls global --json / --data-dir / -v / --version / -h / --help
// from anywhere before `--` so users can pass flags before or after subcommands.
func (a *appContext) extractGlobalFlags(raw []string) ([]string, bool, bool, error) {
	var (
		rest        []string
		showHelp    bool
		showVersion bool
	)
	for i := 0; i < len(raw); i++ {
		arg := raw[i]
		if arg == "--" {
			rest = append(rest, raw[i:]...)
			break
		}
		switch {
		case arg == "--json":
			a.jsonMode = true
		case arg == "--data-dir":
			if i+1 >= len(raw) {
				return nil, false, false, exitcode.InvalidArg("--data-dir 缺少目录路径参数")
			}
			a.dataDirSet = true
			a.dataDirValue = raw[i+1]
			i++
		case strings.HasPrefix(arg, "--data-dir="):
			a.dataDirSet = true
			a.dataDirValue = strings.TrimPrefix(arg, "--data-dir=")
		case arg == "-v" || arg == "--version":
			if len(rest) == 0 {
				showVersion = true
			} else {
				rest = append(rest, arg)
			}
		case arg == "-h" || arg == "--help":
			showHelp = true
		default:
			rest = append(rest, arg)
		}
	}
	return rest, showHelp, showVersion, nil
}

func (a *appContext) openStore() (*store.Store, datadir.Resolved, error) {
	res, err := datadir.Resolve(a.dataDirSet, a.dataDirValue)
	if err != nil {
		return nil, datadir.Resolved{}, err
	}
	return store.New(res.Path), res, nil
}

func (a *appContext) writeJSON(data any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(jsonEnvelope{OK: true, Data: data}); err != nil {
		return exitcode.InternalErr("输出 JSON 失败", err)
	}
	_, err := a.stdout.Write(buf.Bytes())
	return err
}

func (a *appContext) writeError(err error) int {
	appErr := exitcode.FromError(err)
	if a.jsonMode {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(jsonEnvelope{OK: false, Error: appErr})
		_, _ = a.stdout.Write(buf.Bytes())
	} else {
		_, _ = fmt.Fprintf(a.stderr, "错误 [%s]：%s\n", appErr.Code, appErr.Message)
	}
	return appErr.ExitCode
}

func (a *appContext) cmdVersion() int {
	ver := euclictx.Version()
	if a.jsonMode {
		_ = a.writeJSON(map[string]any{
			"name":    "ectx",
			"version": ver,
		})
		return exitcode.OK
	}
	_, _ = fmt.Fprintf(a.stdout, "ectx %s\n", ver)
	return exitcode.OK
}

func (a *appContext) cmdHelp(args []string) int {
	topic := ""
	if len(args) > 0 {
		topic = strings.ToLower(strings.TrimSpace(args[0]))
	}
	text, ok := helpFor(topic)
	if !ok {
		return a.writeError(exitcode.InvalidArg(fmt.Sprintf("未知帮助主题 %q；运行 ectx --help 查看命令总览", topic)))
	}
	_, _ = fmt.Fprint(a.stdout, text)
	return exitcode.OK
}

func (a *appContext) readFileOrStdin(path string) ([]byte, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, exitcode.InvalidArg("文件路径不能为空")
	}
	if trimmed == "-" {
		if a.stdinUsed {
			return nil, exitcode.InvalidArg("同一条命令只能从标准输入 '-' 读取一次")
		}
		a.stdinUsed = true
		data, err := io.ReadAll(a.stdin)
		if err != nil {
			return nil, exitcode.InternalErr(fmt.Sprintf("读取标准输入失败：%v", err), err)
		}
		return data, nil
	}
	data, err := os.ReadFile(trimmed)
	if err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("无法读取文件 %q：%v", trimmed, err))
	}
	return data, nil
}

func parseUint64Flag(raw, name string) (*uint64, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("参数 %s 需要非负整数（收到 %q）", name, raw))
	}
	return &v, nil
}

func parseIntFlag(raw, name string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, exitcode.InvalidArg(fmt.Sprintf("参数 %s 需要整数（收到 %q）", name, raw))
	}
	return v, nil
}

func parseKeyValue(raw, flagName string) (string, string, error) {
	idx := strings.IndexByte(raw, '=')
	if idx <= 0 {
		return "", "", exitcode.InvalidArg(fmt.Sprintf("参数 %s 格式必须为 KEY=VALUE（收到 %q）", flagName, raw))
	}
	return raw[:idx], raw[idx+1:], nil
}

// splitFlag decomposes `--name=value` into ("--name", "value", true) or returns (arg, "", false).
func splitFlag(arg string) (string, string, bool) {
	if strings.HasPrefix(arg, "--") {
		if eq := strings.IndexByte(arg, '='); eq > 2 {
			return arg[:eq], arg[eq+1:], true
		}
	}
	return arg, "", false
}

// consumeFlagValue returns inline `=value` if present, otherwise consumes the next slice element.
func consumeFlagValue(args []string, idx *int, name, inlineVal string, hasInline bool) (string, error) {
	if hasInline {
		return inlineVal, nil
	}
	if *idx+1 >= len(args) {
		return "", exitcode.InvalidArg(fmt.Sprintf("%s 缺少参数值", name))
	}
	*idx++
	return args[*idx], nil
}

// formatTree renders a forward or reverse graph.TreeNode into a crisp ASCII tree.
func formatTree(root *graph.TreeNode) string {
	if root == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(formatTreeLabel(root))
	sb.WriteByte('\n')
	for i, child := range root.Children {
		writeTreeChild(&sb, child, "", i == len(root.Children)-1)
	}
	return sb.String()
}

func writeTreeChild(sb *strings.Builder, node *graph.TreeNode, prefix string, isLast bool) {
	connector := "├── "
	nextPrefix := prefix + "│   "
	if isLast {
		connector = "└── "
		nextPrefix = prefix + "    "
	}
	sb.WriteString(prefix)
	sb.WriteString(connector)
	sb.WriteString(formatTreeLabel(node))
	sb.WriteByte('\n')
	for i, child := range node.Children {
		writeTreeChild(sb, child, nextPrefix, i == len(node.Children)-1)
	}
}

func formatTreeLabel(n *graph.TreeNode) string {
	var tags []string
	if n.Kind != "" {
		tags = append(tags, string(n.Kind))
	}
	if n.Missing {
		tags = append(tags, "MISSING")
	}
	if n.Cycle {
		tags = append(tags, "CYCLE")
	}
	if n.Truncated {
		tags = append(tags, "...")
	}
	label := n.ID
	if len(tags) > 0 {
		label += " [" + strings.Join(tags, ", ") + "]"
	}
	if n.Description != "" {
		label += " - " + n.Description
	}
	return label
}
