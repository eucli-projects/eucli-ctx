package cli

import (
	"fmt"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/guide"
)

func (a *appContext) cmdGuide(args []string) error {
	if len(args) > 1 {
		return exitcode.InvalidArg("用法：ectx guide [list | <主题名> | all] [--json]")
	}
	target := "list"
	if len(args) == 1 {
		target = strings.ToLower(strings.TrimSpace(args[0]))
	}

	switch target {
	case "", "list":
		topics := guide.List()
		if a.jsonMode {
			return a.writeJSON(map[string]any{"topics": topics})
		}
		_, _ = fmt.Fprintln(a.stdout, "# ectx 可用指南目录")
		_, _ = fmt.Fprintln(a.stdout)
		for _, t := range topics {
			_, _ = fmt.Fprintf(a.stdout, "- **`%s`**（%s）：%s\n", t.Name, t.Title, t.Summary)
		}
		_, _ = fmt.Fprintln(a.stdout, "\n运行 `ectx guide <主题名>` 精读单篇，或运行 `ectx guide all` 一次读全。")
		return nil

	case "all":
		body, err := guide.ReadAll()
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(map[string]any{"topic": "all", "content": body})
		}
		_, err = fmt.Fprint(a.stdout, body)
		return err

	default:
		topic, body, err := guide.Read(target)
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(map[string]any{"topic": topic, "content": body})
		}
		_, err = fmt.Fprint(a.stdout, body)
		return err
	}
}
