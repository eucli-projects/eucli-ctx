package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"eucli-ctx-devtools/common/testdatagen"
)

const (
	defaultSeed  = int64(20261216)
	defaultCount = 20
	protectedEnv = "ECTX_DATA_DIR"
)

type multiString []string

func (m *multiString) String() string { return strings.Join(*m, ",") }
func (m *multiString) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if t := strings.TrimSpace(part); t != "" {
			*m = append(*m, t)
		}
	}
	return nil
}

type generateSummary struct {
	OutDir      string   `json:"outDir"`
	DataDir     string   `json:"dataDir"`
	Mode        string   `json:"mode"`
	BatchIndex  int      `json:"batchIndex"`
	BatchPrefix string   `json:"batchPrefix"`
	Seed        int64    `json:"seed"`
	Topics      []string `json:"topics"`
	PresetCount int      `json:"presetCount"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printTopUsage(stdout)
		return 0
	}
	reg := newCtxRegistry()
	switch args[0] {
	case "list":
		return runList(reg, args[1:], stdout, stderr)
	case "generate":
		return runGenerate(reg, args[1:], stdout, stderr)
	case "clean":
		return runClean(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 未知子命令 %q（可选: list | generate | clean）\n", args[0])
		return 2
	}
}

func printTopUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "用法: eucli-testdata <list|generate|clean> [选项]")
	_, _ = fmt.Fprintln(w, "  list      列出已注册预设与业务主题原子（v2 统一预设模型）")
	_, _ = fmt.Fprintln(w, "  generate  向显式外部目录 --out 生成/追加/重置确定性测试数据")
	_, _ = fmt.Fprintln(w, "  clean     按标记清单安全清理已生成的外部测试数据目录")
}

func runList(reg *testdatagen.Registry, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "以 JSON 输出清单")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata list [--json]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	cat := reg.Catalog()
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(cat)
		return 0
	}
	_, _ = fmt.Fprintln(stdout, "可用主题（--topic）：")
	for _, t := range cat.Topics {
		_, _ = fmt.Fprintf(stdout, "  %-15s %s\n", t.Name, t.Description)
	}
	_, _ = fmt.Fprintln(stdout, "\n可用预设（--preset）：")
	for _, p := range cat.Presets {
		_, _ = fmt.Fprintf(stdout, "  %-15s %s [%s]\n", p.Name, p.Description, strings.Join(p.Topics, ", "))
	}
	return 0
}

func runGenerate(reg *testdatagen.Registry, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "", "必填：外部输出目录路径")
	repoRoot := fs.String("repo-root", ".", "受保护源码仓库根目录")
	preset := fs.String("preset", "", "预设组合（minimal / showcase / stress）")
	var topics multiString
	fs.Var(&topics, "topic", "主题原子名（可重复或逗号分隔）")
	seed := fs.Int64("seed", defaultSeed, "确定性随机种子")
	count := fs.Int("count", defaultCount, "bulk-random 主题的随机预设数量")
	scale := fs.Int("scale", 0, "随机主题规模别名（未显式传 --count 时生效）")
	cmdBin := fs.String("cmd-bin", "go", "程序型预设使用的外部命令路径")
	appendMode := fs.Bool("append", false, "在既有合法数据目录防重增量追加")
	resetMode := fs.Bool("reset", false, "清空既有合法数据目录并重建")
	asJSON := fs.Bool("json", false, "以 JSON 输出摘要")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata generate --out <DIR> [--preset minimal|showcase|stress] [--topic <T> ...] [选项]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	countSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "count" {
			countSet = true
		}
	})
	effectiveCount := *count
	if !countSet && *scale > 0 {
		effectiveCount = *scale
	}
	if effectiveCount <= 0 {
		effectiveCount = defaultCount
	}

	effectiveCmd := strings.TrimSpace(*cmdBin)
	if effectiveCmd == "" {
		effectiveCmd = "go"
	}

	res, err := reg.Generate(testdatagen.GenerateOptions{
		OutDir:           *outDir,
		RepoRoot:         *repoRoot,
		ProtectedEnvVars: []string{protectedEnv},
		Preset:           *preset,
		Topics:           topics,
		Seed:             *seed,
		Scale:            effectiveCount,
		Append:           *appendMode,
		Reset:            *resetMode,
		Custom: map[string]any{
			"cmdBin": effectiveCmd,
		},
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 生成失败: %v\n", err)
		return 1
	}

	dataDir := filepath.Join(res.OutDir, "data-dir")
	summary := generateSummary{
		OutDir:      res.OutDir,
		DataDir:     dataDir,
		Mode:        res.Mode,
		BatchIndex:  res.BatchIndex,
		BatchPrefix: res.BatchPrefix,
		Seed:        res.Seed,
		Topics:      res.Topics,
		PresetCount: countPresets(filepath.Join(dataDir, "presets")),
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(summary)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "[eucli-testdata] OK mode=%s batch=%s topics=%s presets=%d out=%s\n",
		summary.Mode, summary.BatchPrefix, strings.Join(summary.Topics, ","), summary.PresetCount, summary.OutDir)
	return 0
}

func runClean(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "", "必填：待清理外部目录路径")
	repoRoot := fs.String("repo-root", ".", "受保护源码仓库根目录")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata clean --out <DIR> [--repo-root <DIR>]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if err := testdatagen.Clean(testdatagen.CleanOptions{
		OutDir:           *outDir,
		RepoRoot:         *repoRoot,
		ProtectedEnvVars: []string{protectedEnv},
	}); err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 清理失败: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "[eucli-testdata] CLEANED %s\n", *outDir)
	return 0
}
