package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"

	"eucli-ctx-devtools/internal/toolutil"
)

const markerFileName = ".eucli-testdata.json"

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
	{Name: "base-minimal", Description: "必备基底：最小合法 config.json、基准 HTTP 上游占位与基础预设"},
	{Name: "multi-upstream", Description: "多上游组合：含变量插值与菱形 includes 复用的 showcase 预设集"},
	{Name: "bulk-random", Description: "受控随机批量：按 --seed 与 --count 确定性生成多节点预设图"},
	{Name: "edge-degrade", Description: "边界降级与截断：可选失败降级来源、中文截断样本与隔离非法环路样本"},
	{Name: "corrupt-state", Description: "冻结坏状态样本：供退出码 3 拒回退验证的损坏 JSON 状态目录"},
}

var presetCatalog = []presetInfo{
	{Name: "minimal", Description: "最小可运行基底态", Topics: []string{"base-minimal"}},
	{Name: "showcase", Description: "功能验收全场景包", Topics: []string{"base-minimal", "multi-upstream", "edge-degrade", "corrupt-state"}},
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
	endpoint string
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
	fmt.Print(`eucli-testdata (eucli-ctx) - 测试数据即代码生成器

用法:
  eucli-testdata list [--json]
  eucli-testdata generate --out <DIR> [--preset minimal|showcase|stress] [--topic <T> ...]
                          [--seed N] [--count N] [--endpoint URL] [--repo-root DIR]
                          [--append] [--reset] [--json]
`)
}

func runList(args []string) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "以 JSON 输出目录")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"topics": topicCatalog, "presets": presetCatalog})
		return 0
	}
	fmt.Println("主题原子：")
	for _, t := range topicCatalog {
		fmt.Printf("  - %-16s %s\n", t.Name, t.Description)
	}
	fmt.Println("叠层预设：")
	for _, p := range presetCatalog {
		fmt.Printf("  - %-16s [%s] %s\n", p.Name, strings.Join(p.Topics, ", "), p.Description)
	}
	return 0
}

func runGenerate(args []string) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	var opts generateOpts
	var topics stringListFlag
	fs.StringVar(&opts.outDir, "out", "", "必填：外部输出目录")
	fs.StringVar(&opts.repoRoot, "repo-root", "", "源码仓根目录（用于越界拦截）")
	fs.StringVar(&opts.preset, "preset", "", "预设名：minimal | showcase | stress")
	fs.Var(&topics, "topic", "主题原子名（可重复或逗号分隔）")
	fs.Int64Var(&opts.seed, "seed", 20261214, "确定性随机种子")
	fs.IntVar(&opts.count, "count", 16, "bulk-random 生成规模")
	fs.StringVar(&opts.endpoint, "endpoint", "http://127.0.0.1:18420", "模拟 HTTP 上游地址")
	fs.BoolVar(&opts.append, "append", false, "防重增量追加模式")
	fs.BoolVar(&opts.reset, "reset", false, "仅在存在生成器标记时重置目录")
	fs.BoolVar(&opts.asJSON, "json", false, "输出 JSON 摘要")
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
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(summary)
		return 0
	}
	fmt.Printf("[OK]   generated eucli-ctx testdata at %s (topics=%s, seed=%d)\n",
		summary["outDir"], strings.Join(summary["topics"].([]string), ","), opts.seed)
	return 0
}

func generateData(opts generateOpts) (map[string]any, error) {
	if opts.append && opts.reset {
		return nil, fmt.Errorf("--append 与 --reset 互斥")
	}
	absOut, err := toolutil.ValidateOutDir(opts.outDir, opts.repoRoot, "ECTX_DATA_DIR")
	if err != nil {
		return nil, err
	}

	resolvedTopics, err := resolveTopicSelection(opts.preset, opts.topics, opts.append)
	if err != nil {
		return nil, err
	}

	markerPath := filepath.Join(absOut, markerFileName)
	if opts.reset {
		if err := safeResetDir(absOut, markerPath); err != nil {
			return nil, err
		}
	}

	var marker markerData
	if opts.append {
		raw, err := os.ReadFile(markerPath)
		if err != nil {
			return nil, fmt.Errorf("--append 要求目标目录已存在 %s 标记: %w", markerFileName, err)
		}
		if err := json.Unmarshal(raw, &marker); err != nil {
			return nil, fmt.Errorf("解析既有标记文件失败: %w", err)
		}
	} else {
		if err := os.MkdirAll(absOut, 0o755); err != nil {
			return nil, err
		}
		marker = markerData{Generator: "eucli-ctx-testdata", Seed: opts.seed, Count: opts.count}
	}

	batchSuffix := ""
	if opts.append {
		batchSuffix = fmt.Sprintf("-b%d", len(marker.Batches)+1)
	}

	stateDir := filepath.Join(absOut, "data-dir")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, err
	}

	state, err := loadOrInitState(stateDir, opts.append, opts.endpoint)
	if err != nil {
		return nil, err
	}

	for _, topic := range resolvedTopics {
		if err := applyTopic(absOut, state, topic, opts, batchSuffix); err != nil {
			return nil, err
		}
	}

	if err := saveState(stateDir, state); err != nil {
		return nil, err
	}

	marker.Batches = append(marker.Batches, strings.Join(resolvedTopics, "+"))
	if err := writeJSONFile(markerPath, marker); err != nil {
		return nil, err
	}

	return map[string]any{
		"outDir":      absOut,
		"dataDir":     stateDir,
		"topics":      resolvedTopics,
		"seed":        opts.seed,
		"presetCount": len(state.presets),
		"append":      opts.append,
	}, nil
}

func safeResetDir(absOut, markerPath string) error {
	info, err := os.Stat(absOut)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("目标路径不是目录：%s", absOut)
	}
	if _, err := os.Stat(markerPath); err != nil {
		return fmt.Errorf("拒绝重置非生成器创建的目录（缺少 %s）：%s", markerFileName, absOut)
	}
	return os.RemoveAll(absOut)
}

func resolveTopicSelection(preset string, extraTopics []string, isAppend bool) ([]string, error) {
	var selected []string
	if !isAppend {
		selected = append(selected, "base-minimal")
	}
	if preset != "" {
		found := false
		for _, p := range presetCatalog {
			if p.Name == preset {
				selected = append(selected, p.Topics...)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("未知预设 %q", preset)
		}
	}
	selected = append(selected, extraTopics...)
	if len(selected) == 0 {
		return nil, fmt.Errorf("请至少指定 --preset 或 --topic")
	}

	validSet := make(map[string]bool, len(topicCatalog))
	for _, t := range topicCatalog {
		validSet[t.Name] = true
	}
	seen := make(map[string]bool)
	dedup := make([]string, 0, len(selected))
	for _, t := range selected {
		if !validSet[t] {
			return nil, fmt.Errorf("未知主题原子 %q", t)
		}
		if !seen[t] {
			seen[t] = true
			dedup = append(dedup, t)
		}
	}
	return dedup, nil
}

type generatedState struct {
	config    map[string]any
	upstreams map[string]map[string]any
	presets   map[string]map[string]any
}

func loadOrInitState(stateDir string, isAppend bool, endpoint string) (*generatedState, error) {
	st := &generatedState{
		config: map[string]any{
			"schemaVersion":    1,
			"version":          1,
			"connectTimeoutMs": 2000,
			"probeTimeoutMs":   3000,
			"fetchTimeoutMs":   10000,
			"maxResponseBytes": 10485760,
			"defaultMaxChars":  0,
		},
		upstreams: map[string]map[string]any{},
		presets:   map[string]map[string]any{},
	}
	if !isAppend {
		st.upstreams["mock-kb"] = map[string]any{
			"id":          "mock-kb",
			"kind":        "http",
			"description": "生成测试数据用模拟知识库上游",
			"endpoint":    endpoint,
			"version":     1,
		}
		return st, nil
	}

	if raw, err := os.ReadFile(filepath.Join(stateDir, "upstreams.json")); err == nil {
		var uf struct {
			Items map[string]map[string]any `json:"items"`
		}
		if err := json.Unmarshal(raw, &uf); err != nil {
			return nil, err
		}
		if uf.Items != nil {
			st.upstreams = uf.Items
		}
	}
	if raw, err := os.ReadFile(filepath.Join(stateDir, "presets.json")); err == nil {
		var pf struct {
			Items map[string]map[string]any `json:"items"`
		}
		if err := json.Unmarshal(raw, &pf); err != nil {
			return nil, err
		}
		if pf.Items != nil {
			st.presets = pf.Items
		}
	}
	return st, nil
}

func applyTopic(absOut string, st *generatedState, topic string, opts generateOpts, suffix string) error {
	switch topic {
	case "base-minimal":
		name := "base-spec" + suffix
		st.presets[name] = map[string]any{
			"name":        name,
			"description": "必备基底规范预设",
			"tags":        []string{"base"},
			"vars":        map[string]any{"repo": map[string]any{"required": false, "default": "开发规范仓库"}},
			"sources": []any{map[string]any{
				"id": "base-doc", "upstream": "mock-kb",
				"params": map[string]any{"mode": "ok", "repo": "{{repo}}", "key": "base"},
			}},
			"version": 1,
		}
	case "multi-upstream":
		pLeft := "doc-layer" + suffix
		pRight := "test-layer" + suffix
		pShow := "dev-showcase" + suffix
		baseName := "base-spec"
		if _, ok := st.presets[baseName]; !ok {
			baseName = "base-spec" + suffix
		}
		st.presets[pLeft] = map[string]any{
			"name": pLeft, "includes": []string{baseName}, "tags": []string{"docs"},
			"sources": []any{map[string]any{
				"id": "doc-item", "upstream": "mock-kb",
				"params": map[string]any{"mode": "ok", "key": "docs"},
			}},
			"version": 1,
		}
		st.presets[pRight] = map[string]any{
			"name": pRight, "includes": []string{baseName}, "tags": []string{"test"},
			"vars": map[string]any{"topic": map[string]any{"required": true}},
			"sources": []any{map[string]any{
				"id": "test-item", "upstream": "mock-kb",
				"params": map[string]any{"mode": "ok", "key": "{{topic}}"},
			}},
			"version": 1,
		}
		st.presets[pShow] = map[string]any{
			"name":        pShow,
			"description": "菱形复用多来源展示预设",
			"tags":        []string{"showcase"},
			"includes":    []string{pLeft, pRight},
			"sources": []any{map[string]any{
				"id": "final-summary", "upstream": "mock-kb",
				"params": map[string]any{"mode": "ok", "key": "summary"},
			}},
			"version": 1,
		}
	case "edge-degrade":
		name := "edge-degrade" + suffix
		st.presets[name] = map[string]any{
			"name":        name,
			"description": "验证可选降级与中文预算截断",
			"tags":        []string{"edge"},
			"sources": []any{
				map[string]any{"id": "ok-cn", "upstream": "mock-kb", "params": map[string]any{"mode": "cn", "key": "cn1"}},
				map[string]any{"id": "opt-fail", "upstream": "mock-kb", "optional": true, "params": map[string]any{"mode": "fail"}},
				map[string]any{"id": "ok-cn2", "upstream": "mock-kb", "params": map[string]any{"mode": "cn", "key": "cn2"}},
			},
			"version": 1,
		}
	case "bulk-random":
		rng := rand.New(rand.NewSource(opts.seed))
		n := opts.count
		if n <= 0 {
			n = 8
		}
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("bulk-%03d%s", i, suffix)
			var includes []string
			if i > 0 && rng.Intn(2) == 0 {
				parentIdx := rng.Intn(i)
				includes = append(includes, fmt.Sprintf("bulk-%03d%s", parentIdx, suffix))
			}
			st.presets[name] = map[string]any{
				"name":        name,
				"description": fmt.Sprintf("种子 %d 确定性批量预设 #%d", opts.seed, i),
				"tags":        []string{"bulk"},
				"includes":    includes,
				"sources": []any{map[string]any{
					"id":       fmt.Sprintf("s%03d", i),
					"upstream": "mock-kb",
					"params":   map[string]any{"mode": "ok", "key": fmt.Sprintf("item-%d-%d", i, rng.Intn(1000))},
				}},
				"version": 1,
			}
		}
	case "corrupt-state":
		corruptDir := filepath.Join(absOut, "corrupt-data")
		if err := os.MkdirAll(corruptDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(corruptDir, "config.json"), []byte("{corrupt-frozen-sample"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func saveState(stateDir string, st *generatedState) error {
	if err := writeJSONFile(filepath.Join(stateDir, "config.json"), st.config); err != nil {
		return err
	}
	upEnvelope := map[string]any{"schemaVersion": 1, "version": 1, "items": st.upstreams}
	if err := writeJSONFile(filepath.Join(stateDir, "upstreams.json"), upEnvelope); err != nil {
		return err
	}
	// Deterministic output ordering is guaranteed by encoding/json sorting map keys.
	prEnvelope := map[string]any{"schemaVersion": 1, "version": 1, "items": st.presets}
	if err := writeJSONFile(filepath.Join(stateDir, "presets.json"), prEnvelope); err != nil {
		return err
	}
	return nil
}

func writeJSONFile(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}
