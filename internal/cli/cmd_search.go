package cli

import (
	"fmt"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/search"
)

func (a *appContext) cmdSearch(args []string) error {
	var (
		opts       search.Options
		positional []string
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--kind":
			if i+1 >= len(args) {
				return exitcode.InvalidArg("--kind 缺少参数（text|command）")
			}
			opts.Kind = model.PresetKind(strings.ToLower(strings.TrimSpace(args[i+1])))
			i++
		case strings.HasPrefix(arg, "--kind="):
			opts.Kind = model.PresetKind(strings.ToLower(strings.TrimPrefix(arg, "--kind=")))
		case arg == "--tag":
			if i+1 >= len(args) {
				return exitcode.InvalidArg("--tag 缺少标签参数")
			}
			opts.Tag = args[i+1]
			i++
		case strings.HasPrefix(arg, "--tag="):
			opts.Tag = strings.TrimPrefix(arg, "--tag=")
		case arg == "--case-sensitive":
			opts.CaseSensitive = true
		case arg == "--limit":
			if i+1 >= len(args) {
				return exitcode.InvalidArg("--limit 缺少数量参数")
			}
			v, err := parseIntFlag(args[i+1], "--limit")
			if err != nil {
				return err
			}
			opts.Limit = v
			i++
		case strings.HasPrefix(arg, "--limit="):
			v, err := parseIntFlag(strings.TrimPrefix(arg, "--limit="), "--limit")
			if err != nil {
				return err
			}
			opts.Limit = v
		case strings.HasPrefix(arg, "-"):
			return exitcode.InvalidArg(fmt.Sprintf("search 不支持参数 %q", arg))
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) == 0 {
		return exitcode.InvalidArg("用法：ectx search <关键词> [--kind text|command] [--tag <TAG>] [--case-sensitive] [--limit N] [--json]")
	}
	opts.Query = strings.Join(positional, " ")

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	all, err := st.LoadAllPresets()
	if err != nil {
		return err
	}
	matches, err := search.Query(all, opts)
	if err != nil {
		return err
	}

	if a.jsonMode {
		return a.writeJSON(map[string]any{
			"query":   opts.Query,
			"count":   len(matches),
			"matches": matches,
		})
	}
	if len(matches) == 0 {
		_, _ = fmt.Fprintf(a.stdout, "未找到匹配 %q 的预设\n", opts.Query)
		return nil
	}
	for _, m := range matches {
		loc := strings.Join(m.MatchedIn, ",")
		if m.Line > 0 {
			_, _ = fmt.Fprintf(a.stdout, "%-24s [%-7s] (%s:%d)  %s\n", m.ID, m.Kind, loc, m.Line, m.Snippet)
		} else {
			_, _ = fmt.Fprintf(a.stdout, "%-24s [%-7s] (%s)  %s\n", m.ID, m.Kind, loc, m.Snippet)
		}
	}
	return nil
}
