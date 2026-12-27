package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"eucli-ctx-devtools/common/testdatagen"
	"eucli-ctx-devtools/common/toolutil"
)

const ctxSchemaVersion = 2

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

func newCtxRegistry() *testdatagen.Registry {
	reg := testdatagen.NewRegistry(seedDataDirBase)
	reg.RegisterTopic(testdatagen.TopicAtom{
		Name:        "base-minimal",
		Description: "必备基底：最小合法 config.json、portal.json、基础文本与程序预设及同步 index.json",
		Run:         runTopicBaseMinimal,
	})
	reg.RegisterTopic(testdatagen.TopicAtom{
		Name:        "nested-tree",
		Description: "多层嵌套与菱形复用：root-context -> mid-dev/mid-qa -> 叶子文本与共享命令预设",
		Run:         runTopicNestedTree,
	})
	reg.RegisterTopic(testdatagen.TopicAtom{
		Name:        "bulk-random",
		Description: "受控随机批量：按 --seed 与 --count 确定性生成无环随机 DAG 预设集",
		Run:         runTopicBulkRandom,
	})
	reg.RegisterTopic(testdatagen.TopicAtom{
		Name:        "edge-cycle",
		Description: "隔离回环样本：cycle-data-dir 含手工改坏的双向循环引用，用于验收运行期退出码 6 快速拒跑",
		Run:         runTopicEdgeCycle,
	})
	reg.RegisterTopic(testdatagen.TopicAtom{
		Name:        "corrupt-state",
		Description: "冻结坏状态样本：corrupt-data-dir 含损坏 JSON，用于验收退出码 3 拒回退",
		Run:         runTopicCorruptState,
	})

	reg.RegisterPreset(testdatagen.Preset{
		Name:        "minimal",
		Description: "最小可运行基底态",
		Topics:      []string{"base-minimal"},
	})
	reg.RegisterPreset(testdatagen.Preset{
		Name:        "showcase",
		Description: "功能验收全场景包",
		Topics:      []string{"base-minimal", "nested-tree", "edge-cycle", "corrupt-state"},
	})
	reg.RegisterPreset(testdatagen.Preset{
		Name:        "stress",
		Description: "高压批量随机预设图",
		Topics:      []string{"base-minimal", "bulk-random"},
	})
	return reg
}

func seedDataDirBase(ctx *testdatagen.AtomContext) error {
	if err := writeUnescapedJSON(ctx, "data-dir/config.json", defaultConfig()); err != nil {
		return err
	}
	return writeUnescapedJSON(ctx, "data-dir/portal.json", tdPortal{
		SchemaVersion: ctxSchemaVersion,
		Version:       1,
		Content:       "# 测试顶层导读\n- `root-context`: 顶层综合入口\n- `intro`: 基础说明",
		UpdatedAt:     ctx.Clock.UTC().Format(time.RFC3339),
	})
}

func cmdBinFromContext(ctx *testdatagen.AtomContext) string {
	if ctx.Custom != nil {
		if raw, ok := ctx.Custom["cmdBin"].(string); ok && strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	return "go"
}

func batchSuffix(ctx *testdatagen.AtomContext) string {
	if ctx.BatchIndex <= 1 {
		return ""
	}
	return "-" + ctx.BatchPrefix
}

func stampPreset(ctx *testdatagen.AtomContext, p tdPreset) tdPreset {
	ts := ctx.Clock.UTC().Format(time.RFC3339)
	p.SchemaVersion = ctxSchemaVersion
	p.Version = 1
	p.CreatedAt = ts
	p.UpdatedAt = ts
	return p
}

func runTopicBaseMinimal(ctx *testdatagen.AtomContext) error {
	suffix := batchSuffix(ctx)
	cmdBin := cmdBinFromContext(ctx)
	items := []tdPreset{
		stampPreset(ctx, tdPreset{
			ID:          "cmd-version" + suffix,
			Kind:        "command",
			Description: "外部命令示例：输出工具版本",
			Tags:        []string{"base", "cmd"},
			Command:     cmdBin,
			Args:        []string{"version"},
		}),
		stampPreset(ctx, tdPreset{
			ID:          "intro" + suffix,
			Kind:        "text",
			Description: "基础说明文本预设",
			Tags:        []string{"base", "doc"},
			Content:     "# 基础上下文\n欢迎使用 ectx v2 统一预设模型。\n命令输出：{{cmd-version" + suffix + "}}",
		}),
	}
	return persistPresetsAndIndex(ctx, items)
}

func runTopicNestedTree(ctx *testdatagen.AtomContext) error {
	suffix := batchSuffix(ctx)
	cmdBin := cmdBinFromContext(ctx)
	cmdID := "cmd-version" + suffix
	var items []tdPreset
	cmdPath := filepath.Join(ctx.OutDir, "data-dir", "presets", cmdID+".json")
	if !toolutil.PathFileExists(cmdPath) {
		items = append(items, stampPreset(ctx, tdPreset{
			ID:          cmdID,
			Kind:        "command",
			Description: "外部命令示例",
			Tags:        []string{"cmd"},
			Command:     cmdBin,
			Args:        []string{"version"},
		}))
	}
	items = append(items,
		stampPreset(ctx, tdPreset{
			ID:          "leaf-rules" + suffix,
			Kind:        "text",
			Description: "底层开发守则",
			Tags:        []string{"rules"},
			Content:     "守则正文：保持原子化，字面示例 \\{{not-a-placeholder}}",
		}),
		stampPreset(ctx, tdPreset{
			ID:          "leaf-checklist" + suffix,
			Kind:        "text",
			Description: "底层验收清单",
			Tags:        []string{"checklist"},
			Content:     "验收清单：静态检查 + 单元测试 + 端到端",
		}),
		stampPreset(ctx, tdPreset{
			ID:          "mid-dev" + suffix,
			Kind:        "text",
			Description: "中层开发预设（复用命令）",
			Tags:        []string{"mid"},
			Content:     "[DEV]\n{{leaf-rules" + suffix + "}}\n{{cmd-version" + suffix + "}}",
		}),
		stampPreset(ctx, tdPreset{
			ID:          "mid-qa" + suffix,
			Kind:        "text",
			Description: "中层测试预设（菱形复用同一命令）",
			Tags:        []string{"mid"},
			Content:     "[QA]\n{{leaf-checklist" + suffix + "}}\n{{cmd-version" + suffix + "}}",
		}),
		stampPreset(ctx, tdPreset{
			ID:          "root-context" + suffix,
			Kind:        "text",
			Description: "顶层综合入口预设",
			Tags:        []string{"top"},
			Content:     "# 顶层聚合\n{{mid-dev" + suffix + "}}\n---\n{{mid-qa" + suffix + "}}",
		}),
	)
	return persistPresetsAndIndex(ctx, items)
}

func runTopicBulkRandom(ctx *testdatagen.AtomContext) error {
	suffix := batchSuffix(ctx)
	count := ctx.Scale
	if count <= 0 {
		count = defaultCount
	}
	items := make([]tdPreset, 0, count)
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("rand-%03d%s", i, suffix)
		var refs []string
		for j := i + 1; j < count && len(refs) < 3; j++ {
			if ctx.RNG.IntN(5) == 0 {
				refs = append(refs, fmt.Sprintf("{{rand-%03d%s}}", j, suffix))
			}
		}
		body := fmt.Sprintf("随机节点 %03d（seed=%d）", i, ctx.Seed)
		if len(refs) > 0 {
			body += "\n" + strings.Join(refs, "\n")
		}
		items = append(items, stampPreset(ctx, tdPreset{
			ID:          id,
			Kind:        "text",
			Description: fmt.Sprintf("随机 DAG 节点 %03d", i),
			Tags:        []string{"stress", fmt.Sprintf("bucket-%d", i%4)},
			Content:     body,
		}))
	}
	return persistPresetsAndIndex(ctx, items)
}

func runTopicEdgeCycle(ctx *testdatagen.AtomContext) error {
	ts := ctx.Clock.UTC().Format(time.RFC3339)
	if err := writeUnescapedJSON(ctx, "cycle-data-dir/config.json", defaultConfig()); err != nil {
		return err
	}
	if err := writeUnescapedJSON(ctx, "cycle-data-dir/presets/cyc-a.json", tdPreset{
		SchemaVersion: ctxSchemaVersion, ID: "cyc-a", Kind: "text", Version: 1,
		CreatedAt: ts, UpdatedAt: ts, Content: "{{cyc-b}}",
	}); err != nil {
		return err
	}
	return writeUnescapedJSON(ctx, "cycle-data-dir/presets/cyc-b.json", tdPreset{
		SchemaVersion: ctxSchemaVersion, ID: "cyc-b", Kind: "text", Version: 1,
		CreatedAt: ts, UpdatedAt: ts, Content: "{{cyc-a}}",
	})
}

func runTopicCorruptState(ctx *testdatagen.AtomContext) error {
	return ctx.WriteFile("corrupt-data-dir/presets/broken.json", []byte("{not-valid-json"))
}

func persistPresetsAndIndex(ctx *testdatagen.AtomContext, items []tdPreset) error {
	for _, p := range items {
		if err := writeUnescapedJSON(ctx, "data-dir/presets/"+p.ID+".json", p); err != nil {
			return err
		}
	}
	allPresets, sortedIDs, err := loadAllPresets(filepath.Join(ctx.OutDir, "data-dir", "presets"))
	if err != nil {
		return err
	}
	idx := buildIndex(allPresets, sortedIDs, ctx.Clock.UTC().Format(time.RFC3339))
	return writeUnescapedJSON(ctx, "data-dir/index.json", idx)
}

func loadAllPresets(presetsDir string) (map[string]tdPreset, []string, error) {
	entries, err := os.ReadDir(presetsDir)
	if err != nil {
		return nil, nil, err
	}
	all := make(map[string]tdPreset, len(entries))
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(presetsDir, e.Name()))
		if rerr != nil {
			return nil, nil, rerr
		}
		var p tdPreset
		if uerr := json.Unmarshal(raw, &p); uerr != nil {
			return nil, nil, uerr
		}
		if p.ID != "" {
			all[p.ID] = p
			ids = append(ids, p.ID)
		}
	}
	sort.Strings(ids)
	return all, ids, nil
}

func countPresets(presetsDir string) int {
	entries, err := os.ReadDir(presetsDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			count++
		}
	}
	return count
}

func defaultConfig() tdConfig {
	return tdConfig{
		SchemaVersion:    ctxSchemaVersion,
		DefaultTimeoutMs: 30000,
		MaxOutputBytes:   10 * 1024 * 1024,
		MaxTotalChars:    0,
		MaxNestingDepth:  0,
	}
}

func buildIndex(presets map[string]tdPreset, sortedIDs []string, generatedAt string) tdIndex {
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
		SchemaVersion: ctxSchemaVersion,
		GeneratedAt:   generatedAt,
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

func writeUnescapedJSON(ctx *testdatagen.AtomContext, relPath string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return ctx.WriteFile(relPath, buf.Bytes())
}
