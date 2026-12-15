package guide

import (
	"fmt"
	"strings"

	euclictx "eucli-ctx"
	"eucli-ctx/internal/exitcode"
)

// Topic describes one embedded documentation guide entry.
type Topic struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
	Path    string `json:"-"`
}

var catalog = []Topic{
	{
		Name:    "overview",
		Title:   "体系概览与核心理念",
		Summary: "唯一“预设”核心实体、平级命名空间、零上游改造成本与自定义顶层导读机制",
		When:    "首次接触 ectx 或需要快速建立极简心智模型时",
		Path:    "docs/overview.md",
	},
	{
		Name:    "presets",
		Title:   "预设形态与标准写入规范",
		Summary: "本地文本型与外部程序型预设、命令行全权写入、文档/JSON 通道与乐观锁保护",
		When:    "登记外部命令、撰写文本预设或通过 JSON/文档批量更新时",
		Path:    "docs/presets.md",
	},
	{
		Name:    "nesting",
		Title:   "占位符无限嵌套、防回环与双向引用图",
		Summary: "占位符语法与转义、双关口防回环、菱形 DAG 缓存、正向依赖树与反向被引用追溯",
		When:    "编排多层嵌套预设、排查循环引用或修改底层预设前评估影响面时",
		Path:    "docs/nesting.md",
	},
	{
		Name:    "usage",
		Title:   "检索、索引维护、退出码与自动化钩子",
		Summary: "跨类型全文与命令检索、派生 JSON 索引校验与重建、语义退出码及 AI 钩子用法",
		When:    "日常运维检索或把 ectx 接入自动化流程与 AI 上下文钩子时",
		Path:    "docs/usage.md",
	},
}

func List() []Topic {
	out := make([]Topic, len(catalog))
	copy(out, catalog)
	return out
}

func Read(name string) (Topic, string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, t := range catalog {
		if t.Name == key {
			raw, err := euclictx.DocsFS.ReadFile(t.Path)
			if err != nil {
				return Topic{}, "", exitcode.InternalErr(fmt.Sprintf("读取内嵌指南 %q 失败", key), err)
			}
			return t, cleanDocForCLI(string(raw)), nil
		}
	}
	names := make([]string, 0, len(catalog))
	for _, t := range catalog {
		names = append(names, t.Name)
	}
	return Topic{}, "", exitcode.NotFoundErr(
		"GUIDE_NOT_FOUND",
		fmt.Sprintf("指南主题 %q 不存在；可用主题：%s（或 all）", name, strings.Join(names, ", ")),
	)
}

func ReadAll() (string, error) {
	var b strings.Builder
	for i, t := range catalog {
		raw, err := euclictx.DocsFS.ReadFile(t.Path)
		if err != nil {
			return "", exitcode.InternalErr(fmt.Sprintf("读取内嵌指南 %q 失败", t.Name), err)
		}
		if i > 0 {
			b.WriteString("\n\n---\n\n")
		}
		b.WriteString(strings.TrimSpace(cleanDocForCLI(string(raw))))
	}
	b.WriteByte('\n')
	return b.String(), nil
}

// cleanDocForCLI strips the repo-relative breadcrumb line meant for Markdown tree navigation.
func cleanDocForCLI(raw string) string {
	trimmed := strings.TrimLeft(raw, "\r\n")
	if strings.HasPrefix(trimmed, "> 归属：") {
		if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
			return strings.TrimLeft(trimmed[idx+1:], "\r\n")
		}
	}
	return raw
}
