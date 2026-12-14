package cli

import (
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/guide"
)

func (e *runtimeEnv) runGuide(args []string) int {
	if len(args) > 1 {
		return e.fail(exitcode.InvalidArg("guide 最多接受一个主题名参数（留空或 list 列目录，all 读全文）"))
	}
	if len(args) == 0 || strings.EqualFold(args[0], "list") {
		topics := guide.List()
		if e.globals.jsonOutput {
			_ = e.emitJSON("guide list", map[string]any{"topics": topics})
			return exitcode.OK
		}
		e.outln("# ectx 可用指南目录")
		e.outln()
		for _, t := range topics {
			e.outf("- **`%s`**（%s）：%s\n", t.Name, t.Title, t.Summary)
			e.outf("  - 建议时机：%s\n", t.When)
			e.outf("  - 获取全文：`ectx guide %s`\n", t.Name)
		}
		e.outln("- **`all`**：一次输出全部指南全文（`ectx guide all`）")
		return exitcode.OK
	}

	target := strings.TrimSpace(args[0])
	if strings.EqualFold(target, "all") {
		content, err := guide.ReadAll()
		if err != nil {
			return e.fail(err)
		}
		if e.globals.jsonOutput {
			_ = e.emitJSON("guide", map[string]any{"topic": "all", "content": content})
			return exitcode.OK
		}
		e.out(content)
		return exitcode.OK
	}

	topic, content, err := guide.Read(target)
	if err != nil {
		return e.fail(err)
	}
	if e.globals.jsonOutput {
		_ = e.emitJSON("guide", map[string]any{"topic": topic, "content": content})
		return exitcode.OK
	}
	e.out(content)
	return exitcode.OK
}
