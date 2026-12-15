package cli

import (
	"fmt"
	"sort"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/graph"
)

func (a *appContext) cmdPresetDeps(args []string) error {
	return a.runGraphInspect("deps", args, false, false)
}

func (a *appContext) cmdPresetTree(args []string) error {
	return a.runGraphInspect("tree", args, true, false)
}

func (a *appContext) cmdPresetCallers(args []string) error {
	return a.runGraphInspect("callers", args, false, true)
}

func (a *appContext) runGraphInspect(cmdName string, args []string, defaultTree, reverse bool) error {
	id, depth, treeMode, err := parseGraphInspectArgs(cmdName, args, defaultTree)
	if err != nil {
		return err
	}
	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	all, err := st.LoadAllPresets()
	if err != nil {
		return err
	}
	g, err := graph.Build(all)
	if err != nil {
		return err
	}

	if reverse {
		return a.renderReverseGraph(g, id, depth, treeMode)
	}
	return a.renderForwardGraph(g, id, depth, treeMode)
}

func parseGraphInspectArgs(cmdName string, args []string, defaultTree bool) (string, int, bool, error) {
	var (
		positional []string
		depth      = 0
		treeMode   = defaultTree
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--tree":
			treeMode = true
		case "--depth":
			raw, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return "", 0, false, err
			}
			v, err := parseIntFlag(raw, name)
			if err != nil {
				return "", 0, false, err
			}
			depth = v
			treeMode = true
		default:
			return "", 0, false, exitcode.InvalidArg(fmt.Sprintf("preset %s 不支持参数 %q", cmdName, arg))
		}
	}
	if len(positional) != 1 {
		return "", 0, false, exitcode.InvalidArg(fmt.Sprintf("用法：ectx preset %s <ID> [--depth N] [--tree] [--json]", cmdName))
	}
	return positional[0], depth, treeMode, nil
}

func (a *appContext) renderReverseGraph(g *graph.Graph, id string, depth int, treeMode bool) error {
	direct, err := g.DirectCallers(id)
	if err != nil {
		return err
	}
	if !treeMode {
		return a.renderFlatRelations(g, id, "callers", direct, "当前未被任何其他预设引用")
	}
	tree, err := g.ReverseTree(id, depth)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"preset": id, "direction": "reverse", "depth": depth, "callers": direct, "tree": tree})
	}
	_, _ = fmt.Fprint(a.stdout, formatTree(tree))
	return nil
}

func (a *appContext) renderForwardGraph(g *graph.Graph, id string, depth int, treeMode bool) error {
	direct, err := g.DirectDeps(id)
	if err != nil {
		return err
	}
	if !treeMode {
		return a.renderFlatRelations(g, id, "deps", direct, "没有嵌套引用其他预设")
	}
	tree, err := g.ForwardTree(id, depth)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"preset": id, "direction": "forward", "depth": depth, "deps": direct, "tree": tree})
	}
	_, _ = fmt.Fprint(a.stdout, formatTree(tree))
	return nil
}

func (a *appContext) renderFlatRelations(g *graph.Graph, id, field string, items []string, emptyMsg string) error {
	if a.jsonMode {
		return a.writeJSON(map[string]any{"preset": id, field: items, "count": len(items)})
	}
	if len(items) == 0 {
		_, _ = fmt.Fprintf(a.stdout, "预设 %s %s\n", id, emptyMsg)
		return nil
	}
	for _, target := range items {
		meta, ok := g.Nodes[target]
		if !ok {
			_, _ = fmt.Fprintf(a.stdout, "%-24s [MISSING]\n", target)
			continue
		}
		_, _ = fmt.Fprintf(a.stdout, "%-24s [%-7s]  %s\n", target, meta.Kind, meta.Description)
	}
	return nil
}

func (a *appContext) cmdPresetValidate(args []string) error {
	var (
		allMode    bool
		positional []string
	)
	for _, arg := range args {
		switch {
		case arg == "--all":
			allMode = true
		case strings.HasPrefix(arg, "-"):
			return exitcode.InvalidArg(fmt.Sprintf("preset validate 不支持参数 %q", arg))
		default:
			positional = append(positional, arg)
		}
	}
	if allMode && len(positional) > 0 {
		return exitcode.InvalidArg("--all 与具体预设 ID 互斥")
	}
	if !allMode && len(positional) == 0 {
		allMode = true
	}
	if len(positional) > 1 {
		return exitcode.InvalidArg("用法：ectx preset validate [<ID> | --all] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	all, err := st.LoadAllPresets()
	if err != nil {
		return err
	}
	g, err := graph.Build(all)
	if err != nil {
		return err
	}

	var targets []string
	if allMode {
		for id := range all {
			targets = append(targets, id)
		}
		sort.Strings(targets)
	} else {
		targets = []string{positional[0]}
	}

	validated := make([]string, 0, len(targets))
	for _, id := range targets {
		if _, err := g.PreFlight(id, cfg.MaxNestingDepth); err != nil {
			return err
		}
		validated = append(validated, id)
	}

	if a.jsonMode {
		return a.writeJSON(map[string]any{
			"valid":     true,
			"count":     len(validated),
			"validated": validated,
		})
	}
	_, _ = fmt.Fprintf(a.stdout, "静态预检通过：共校验 %d 个预设，无语法错误、无断链、无循环引用\n", len(validated))
	return nil
}
