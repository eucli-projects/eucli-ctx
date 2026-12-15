package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"eucli-ctx-devtools/internal/toolutil"
)

const (
	markerFileName = ".eucli-testdata.json"
	fixedTimestamp = "2026-12-16T00:00:00Z"
	schemaVersion  = 2
)

type topicInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type presetInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Topics      []string `json:"topics"`
}

var topicCatalog = []topicInfo{
	{Name: "base-minimal", Description: "必备基底：最小合法 config.json、portal.json、基础文本与程序预设及同步 index.json"},
	{Name: "nested-tree", Description: "多层嵌套与菱形复用：root -> mid-a/mid-b -> 叶子文本与共享命令预设"},
	{Name: "bulk-random", Description: "受控随机批量：按 --seed 与 --count 确定性生成无环随机 DAG 预设集"},
	{Name: "edge-cycle", Description: "隔离回环样本：cycle-data-dir 含手工改坏的双向循环引用，用于验收运行期退出码 6 快速拒跑"},
	{Name: "corrupt-state", Description: "冻结坏状态样本：corrupt-data-dir 含损坏 JSON，用于验收退出码 3 拒回退"},
}

var presetCatalog = []presetInfo{
	{Name: "minimal", Description: "最小可运行基底态", Topics: []string{"base-minimal"}},
	{Name: "showcase", Description: "功能验收全场景包", Topics: []string{"base-minimal", "nested-tree", "edge-cycle", "corrupt-state"}},
	{Name: "stress", Description: "高压批量随机预设图", Topics: []string{"base-minimal", "bulk-random"}},
}

type markerData struct {
	Generator string   `json:"generator"`
	Seed      int64    `json:"seed"`
	Count     int      `json:"count"`
	Batches   []string `json:"batches"`
}

type generateOpts struct {
	outDir   string
	repoRoot string
	preset   string
	topics   []string
	seed     int64
	count    int
	append   bool
	reset    bool
	asJSON   bool
	cmdBin   string
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if t := strings.TrimSpace(part); t != "" {
			*s = append(*s, t)
		}
	}
	return nil
}

type tdConfig struct {
	SchemaVersion    int `json:"schemaVersion"`
	DefaultTimeoutMs int `json:"defaultTimeoutMs"`
	MaxOutputBytes   int `json:"maxOutputBytes"`
	MaxTotalChars    int `json:"maxTotalChars"`
	MaxNestingDepth  int `json:"maxNestingDepth"`
}

type tdPortal struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       uint64 `json:"version"`
	Content       string `json:"content"`
	UpdatedAt     string `json:"updatedAt"`
}

type tdPreset struct {
	SchemaVersion       int               `json:"schemaVersion"`
	ID                  string            `json:"id"`
	Kind                string            `json:"kind"`
	Description         string            `json:"description,omitempty"`
	Tags                []string          `json:"tags,omitempty"`
	Version             uint64            `json:"version"`
	CreatedAt           string            `json:"createdAt"`
	UpdatedAt           string            `json:"updatedAt"`
	Content             string            `json:"content,omitempty"`
	Command             string            `json:"command,omitempty"`
	Args                []string          `json:"args,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
	WorkDir             string            `json:"workDir,omitempty"`
	TimeoutMs           int               `json:"timeoutMs,omitempty"`
	TrimTrailingNewline bool              `json:"trimTrailingNewline,omitempty"`
}

type tdIndexEntry struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Version     uint64   `json:"version"`
	Refs        []string `json:"refs,omitempty"`
	Command     string   `json:"command,omitempty"`
	UpdatedAt   string   `json:"updatedAt"`
}

type tdIndex struct {
	SchemaVersion int                 `json:"schemaVersion"`
	GeneratedAt   string              `json:"generatedAt"`
	Entries       []tdIndexEntry      `json:"entries"`
	Callers       map[string][]string `json:"callers"`
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printHelp()
		return 0
	}
	switch args[0] {
	case "list":
		return runList(args[1:])
	case "generate":
		return runGenerate(args[1:])
	default:
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 未知子命令 %q（可用：list / generate）\n", args[0])
		return 2
	}
}

func printHelp() {
	fmt.Print(`eucli-testdata (eucli-ctx) - 测试数据即代码生成器（v2 统一预设模型）

用法:
  eucli-testdata list [--json]
  eucli-testdata generate --out <DIR> [--preset minimal|showcase|stress] [--topic <T> ...]
                          [--seed N] [--count N] [--cmd-bin PATH] [--repo-root DIR]
                          [--append] [--reset] [--json]
`)
}

func runList(args []string) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{
			"topics":  topicCatalog,
			"presets": presetCatalog,
		}, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Println("可用主题（--topic）：")
	for _, t := range topicCatalog {
		fmt.Printf("  %-15s %s\n", t.Name, t.Description)
	}
	fmt.Println("\n可用预设（--preset）：")
	for _, p := range presetCatalog {
		fmt.Printf("  %-15s %s [%s]\n", p.Name, p.Description, strings.Join(p.Topics, ", "))
	}
	return 0
}

func runGenerate(args []string) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	var opts generateOpts
	var topics stringListFlag
	fs.StringVar(&opts.outDir, "out", "", "外部输出目录（必填）")
	fs.StringVar(&opts.repoRoot, "repo-root", "", "仓库根目录（用于防误写守卫）")
	fs.StringVar(&opts.preset, "preset", "", "预设组合（minimal / showcase / stress）")
	fs.Var(&topics, "topic", "主题原子（可重复）")
	fs.Int64Var(&opts.seed, "seed", 20261216, "确定性随机种子")
	fs.IntVar(&opts.count, "count", 20, "bulk-random 主题的随机预设数量")
	fs.StringVar(&opts.cmdBin, "cmd-bin", "go", "程序型预设使用的命令路径")
	fs.BoolVar(&opts.append, "append", false, "在既有目录中增量追加新批次")
	fs.BoolVar(&opts.reset, "reset", false, "清空带标记的既有输出目录并重新生成")
	fs.BoolVar(&opts.asJSON, "json", false, "以 JSON 输出摘要")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	opts.topics = topics
	summary, err := generateData(opts)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	if opts.asJSON {
		b, _ := json.MarshalIndent(summary, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("[OK]   generated eucli-ctx v2 testdata -> %s (presets=%d)\n", summary["outDir"], summary["presetCount"])
	return 0
}

func resolveTopics(preset string, explicit []string) ([]string, error) {
	seen := make(map[string]bool)
	var ordered []string
	add := func(name string) error {
		valid := false
		for _, t := range topicCatalog {
			if t.Name == name {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("未知主题 %q", name)
		}
		if !seen[name] {
			seen[name] = true
			ordered = append(ordered, name)
		}
		return nil
	}

	if preset == "" && len(explicit) == 0 {
		preset = "minimal"
	}
	if preset != "" {
		matched := false
		for _, p := range presetCatalog {
			if p.Name == preset {
				matched = true
				for _, t := range p.Topics {
					_ = add(t)
				}
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("未知预设 %q", preset)
		}
	}
	for _, t := range explicit {
		if err := add(t); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func generateData(opts generateOpts) (map[string]any, error) {
	if opts.append && opts.reset {
		return nil, fmt.Errorf("--append 与 --reset 互斥")
	}
	absOut, err := toolutil.ValidateOutDir(opts.outDir, opts.repoRoot, "ECTX_DATA_DIR")
	if err != nil {
		return nil, err
	}
	topics, err := resolveTopics(opts.preset, opts.topics)
	if err != nil {
		return nil, err
	}
	if opts.count <= 0 {
		opts.count = 10
	}
	if strings.TrimSpace(opts.cmdBin) == "" {
		opts.cmdBin = "go"
	}

	markerPath := filepath.Join(absOut, markerFileName)
	marker, err := prepareOutDir(absOut, markerPath, opts.reset, opts.append)
	if err != nil {
		return nil, err
	}

	dataDir := filepath.Join(absOut, "data-dir")
	presetsDir := filepath.Join(dataDir, "presets")
	if err := os.MkdirAll(presetsDir, 0o755); err != nil {
		return nil, err
	}

	presets := make(map[string]tdPreset)
	if opts.append {
		loadExistingPresets(presetsDir, presets)
	}
	suffix := batchSuffix(opts.append, len(marker.Batches))

	for _, topic := range topics {
		if err := applyTopic(topic, absOut, opts, suffix, presets); err != nil {
			return nil, err
		}
	}

	ids, err := persistDataset(dataDir, presetsDir, presets)
	if err != nil {
		return nil, err
	}

	marker.Generator = "eucli-ctx/eucli-testdata-v2"
	marker.Seed = opts.seed
	marker.Count = opts.count
	marker.Batches = append(marker.Batches, strings.Join(topics, "+"))
	if err := writeJSON(markerPath, marker); err != nil {
		return nil, err
	}

	return map[string]any{
		"outDir":      absOut,
		"dataDir":     dataDir,
		"topics":      topics,
		"seed":        opts.seed,
		"presetCount": len(ids),
	}, nil
}

func prepareOutDir(absOut, markerPath string, reset, appendMode bool) (markerData, error) {
	var marker markerData
	if reset {
		if _, err := os.Stat(markerPath); err != nil {
			return marker, fmt.Errorf("--reset 拒绝清空无 %s 标记的目录：%s", markerFileName, absOut)
		}
		if err := os.RemoveAll(absOut); err != nil {
			return marker, err
		}
	}
	if appendMode {
		if raw, err := os.ReadFile(markerPath); err == nil {
			_ = json.Unmarshal(raw, &marker)
		}
	}
	if err := os.MkdirAll(absOut, 0o755); err != nil {
		return marker, err
	}
	return marker, nil
}

func loadExistingPresets(presetsDir string, dst map[string]tdPreset) {
	entries, err := os.ReadDir(presetsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(presetsDir, e.Name()))
		if err != nil {
			continue
		}
		var p tdPreset
		if json.Unmarshal(raw, &p) == nil && p.ID != "" {
			dst[p.ID] = p
		}
	}
}

func batchSuffix(appendMode bool, existingBatches int) string {
	if appendMode && existingBatches > 0 {
		return fmt.Sprintf("-b%d", existingBatches+1)
	}
	return ""
}

func addStampedPreset(presets map[string]tdPreset, p tdPreset) {
	p.SchemaVersion = schemaVersion
	p.Version = 1
	p.CreatedAt = fixedTimestamp
	p.UpdatedAt = fixedTimestamp
	presets[p.ID] = p
}

func applyTopic(topic, absOut string, opts generateOpts, suffix string, presets map[string]tdPreset) error {
	switch topic {
	case "base-minimal":
		addBaseMinimal(presets, opts.cmdBin, suffix)
	case "nested-tree":
		addNestedTree(presets, opts.cmdBin, suffix)
	case "bulk-random":
		addBulkRandom(presets, opts.seed, opts.count, suffix)
	case "edge-cycle":
		return writeEdgeCycle(absOut)
	case "corrupt-state":
		return writeCorruptState(absOut)
	}
	return nil
}

func addBaseMinimal(presets map[string]tdPreset, cmdBin, suffix string) {
	addStampedPreset(presets, tdPreset{
		ID:          "cmd-version" + suffix,
		Kind:        "command",
		Description: "外部命令示例：输出工具版本",
		Tags:        []string{"base", "cmd"},
		Command:     cmdBin,
		Args:        []string{"version"},
	})
	addStampedPreset(presets, tdPreset{
		ID:          "intro" + suffix,
		Kind:        "text",
		Description: "基础说明文本预设",
		Tags:        []string{"base", "doc"},
		Content:     "# 基础上下文\n欢迎使用 ectx v2 统一预设模型。\n命令输出：{{cmd-version" + suffix + "}}",
	})
}

func addNestedTree(presets map[string]tdPreset, cmdBin, suffix string) {
	cmdID := "cmd-version" + suffix
	if _, ok := presets[cmdID]; !ok {
		addStampedPreset(presets, tdPreset{
			ID:          cmdID,
			Kind:        "command",
			Description: "外部命令示例",
			Tags:        []string{"cmd"},
			Command:     cmdBin,
			Args:        []string{"version"},
		})
	}
	addStampedPreset(presets, tdPreset{
		ID:          "leaf-rules" + suffix,
		Kind:        "text",
		Description: "底层开发守则",
		Tags:        []string{"rules"},
		Content:     "守则正文：保持原子化，字面示例 \\{{not-a-placeholder}}",
	})
	addStampedPreset(presets, tdPreset{
		ID:          "leaf-checklist" + suffix,
		Kind:        "text",
		Description: "底层验收清单",
		Tags:        []string{"checklist"},
		Content:     "验收清单：静态检查 + 单元测试 + 端到端",
	})
	addStampedPreset(presets, tdPreset{
		ID:          "mid-dev" + suffix,
		Kind:        "text",
		Description: "中层开发预设（复用命令）",
		Tags:        []string{"mid"},
		Content:     "[DEV]\n{{leaf-rules" + suffix + "}}\n{{cmd-version" + suffix + "}}",
	})
	addStampedPreset(presets, tdPreset{
		ID:          "mid-qa" + suffix,
		Kind:        "text",
		Description: "中层测试预设（菱形复用同一命令）",
		Tags:        []string{"mid"},
		Content:     "[QA]\n{{leaf-checklist" + suffix + "}}\n{{cmd-version" + suffix + "}}",
	})
	addStampedPreset(presets, tdPreset{
		ID:          "root-context" + suffix,
		Kind:        "text",
		Description: "顶层综合入口预设",
		Tags:        []string{"top"},
		Content:     "# 顶层聚合\n{{mid-dev" + suffix + "}}\n---\n{{mid-qa" + suffix + "}}",
	})
}

func addBulkRandom(presets map[string]tdPreset, seed int64, count int, suffix string) {
	rng := rand.New(rand.NewSource(seed))
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("rand-%03d%s", i, suffix)
		var refs []string
		for j := i + 1; j < count && len(refs) < 3; j++ {
			if rng.Intn(5) == 0 {
				refs = append(refs, fmt.Sprintf("{{rand-%03d%s}}", j, suffix))
			}
		}
		body := fmt.Sprintf("随机节点 %03d（seed=%d）", i, seed)
		if len(refs) > 0 {
			body += "\n" + strings.Join(refs, "\n")
		}
		addStampedPreset(presets, tdPreset{
			ID:          id,
			Kind:        "text",
			Description: fmt.Sprintf("随机 DAG 节点 %03d", i),
			Tags:        []string{"stress", fmt.Sprintf("bucket-%d", i%4)},
			Content:     body,
		})
	}
}

func writeEdgeCycle(absOut string) error {
	cycDir := filepath.Join(absOut, "cycle-data-dir", "presets")
	if err := os.MkdirAll(cycDir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(absOut, "cycle-data-dir", "config.json"), defaultConfig()); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(cycDir, "cyc-a.json"), tdPreset{
		SchemaVersion: schemaVersion, ID: "cyc-a", Kind: "text", Version: 1,
		CreatedAt: fixedTimestamp, UpdatedAt: fixedTimestamp, Content: "{{cyc-b}}",
	}); err != nil {
		return err
	}
	return writeJSON(filepath.Join(cycDir, "cyc-b.json"), tdPreset{
		SchemaVersion: schemaVersion, ID: "cyc-b", Kind: "text", Version: 1,
		CreatedAt: fixedTimestamp, UpdatedAt: fixedTimestamp, Content: "{{cyc-a}}",
	})
}

func writeCorruptState(absOut string) error {
	corruptDir := filepath.Join(absOut, "corrupt-data-dir", "presets")
	if err := os.MkdirAll(corruptDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(corruptDir, "broken.json"), []byte("{not-valid-json"), 0o644)
}

func persistDataset(dataDir, presetsDir string, presets map[string]tdPreset) ([]string, error) {
	if err := writeJSON(filepath.Join(dataDir, "config.json"), defaultConfig()); err != nil {
		return nil, err
	}
	if err := writeJSON(filepath.Join(dataDir, "portal.json"), tdPortal{
		SchemaVersion: schemaVersion,
		Version:       1,
		Content:       "# 测试顶层导读\n- `root-context`: 顶层综合入口\n- `intro`: 基础说明",
		UpdatedAt:     fixedTimestamp,
	}); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(presets))
	for id := range presets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := writeJSON(filepath.Join(presetsDir, id+".json"), presets[id]); err != nil {
			return nil, err
		}
	}
	if err := writeJSON(filepath.Join(dataDir, "index.json"), buildIndex(presets, ids)); err != nil {
		return nil, err
	}
	return ids, nil
}

func defaultConfig() tdConfig {
	return tdConfig{
		SchemaVersion:    schemaVersion,
		DefaultTimeoutMs: 30000,
		MaxOutputBytes:   10 * 1024 * 1024,
		MaxTotalChars:    0,
		MaxNestingDepth:  0,
	}
}

func buildIndex(presets map[string]tdPreset, sortedIDs []string) tdIndex {
	entries := make([]tdIndexEntry, 0, len(sortedIDs))
	callerSets := make(map[string]map[string]struct{})
	for _, id := range sortedIDs {
		p := presets[id]
		var refs []string
		if p.Kind == "text" {
			refs = extractRefsSimple(p.Content)
			for _, r := range refs {
				if callerSets[r] == nil {
					callerSets[r] = make(map[string]struct{})
				}
				callerSets[r][id] = struct{}{}
			}
		}
		entries = append(entries, tdIndexEntry{
			ID:          p.ID,
			Kind:        p.Kind,
			Description: p.Description,
			Tags:        p.Tags,
			Version:     p.Version,
			Refs:        refs,
			Command:     p.Command,
			UpdatedAt:   p.UpdatedAt,
		})
	}
	callers := make(map[string][]string, len(callerSets))
	for target, set := range callerSets {
		list := make([]string, 0, len(set))
		for c := range set {
			list = append(list, c)
		}
		sort.Strings(list)
		callers[target] = list
	}
	return tdIndex{
		SchemaVersion: schemaVersion,
		GeneratedAt:   fixedTimestamp,
		Entries:       entries,
		Callers:       callers,
	}
}

func extractRefsSimple(s string) []string {
	var refs []string
	seen := make(map[string]bool)
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+2 < len(s) && s[i+1] == '{' && s[i+2] == '{' {
			i += 3
			continue
		}
		if i+1 < len(s) && s[i] == '{' && s[i+1] == '{' {
			end := strings.Index(s[i+2:], "}}")
			if end < 0 {
				break
			}
			id := strings.TrimSpace(s[i+2 : i+2+end])
			if id != "" && !seen[id] {
				seen[id] = true
				refs = append(refs, id)
			}
			i += 2 + end + 2
			continue
		}
		i++
	}
	return refs
}

func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
