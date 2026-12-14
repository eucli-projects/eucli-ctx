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
		Title:   "体系概览与职责边界",
		Summary: "讲清 ectx 是什么、上游/预设/拉取三概念与双向解耦红线",
		When:    "首次接触 ectx 或需要快速建立心智模型时",
		Path:    "docs/overview.md",
	},
	{
		Name:    "protocol",
		Title:   "ECP v1 上游接入协议",
		Summary: "probe 与 fetch 双动作、http/exec 双传输绑定、JSON 信封、错误码与超时透传契约",
		When:    "为知识库、常驻服务或本地 CLI 编写上游适配时必读",
		Path:    "docs/protocol.md",
	},
	{
		Name:    "presets",
		Title:   "预设编排与安全写入",
		Summary: "预设 JSON 结构、includes 组合与去重、变量插值、可选降级与乐观锁保护",
		When:    "设计复杂预设组合或排查校验报错时",
		Path:    "docs/presets.md",
	},
	{
		Name:    "usage",
		Title:   "日常使用与钩子接入",
		Summary: "便携数据目录、三种输出模式、语义退出码、文件/stdin 通道与上下文钩子用法",
		When:    "日常配置运维、对接自动化脚本或接入 AI 启动钩子时",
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
