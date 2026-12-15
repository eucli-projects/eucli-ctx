package cli

import (
	"context"
	"fmt"
	"strings"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/runner"
)

func (a *appContext) cmdGet(args []string) error {
	var (
		opts       engine.GetOptions
		positional []string
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			opts.DryRun = true
		case arg == "--max-chars":
			if i+1 >= len(args) {
				return exitcode.InvalidArg("--max-chars 缺少数值参数")
			}
			v, err := parseIntFlag(args[i+1], "--max-chars")
			if err != nil {
				return err
			}
			opts.MaxTotalChars = v
			i++
		case strings.HasPrefix(arg, "--max-chars="):
			v, err := parseIntFlag(strings.TrimPrefix(arg, "--max-chars="), "--max-chars")
			if err != nil {
				return err
			}
			opts.MaxTotalChars = v
		case arg == "--max-depth":
			if i+1 >= len(args) {
				return exitcode.InvalidArg("--max-depth 缺少数值参数")
			}
			v, err := parseIntFlag(args[i+1], "--max-depth")
			if err != nil {
				return err
			}
			opts.MaxDepth = v
			i++
		case strings.HasPrefix(arg, "--max-depth="):
			v, err := parseIntFlag(strings.TrimPrefix(arg, "--max-depth="), "--max-depth")
			if err != nil {
				return err
			}
			opts.MaxDepth = v
		case strings.HasPrefix(arg, "-"):
			return exitcode.InvalidArg(fmt.Sprintf("get 不支持参数 %q", arg))
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：ectx get <预设ID> [--dry-run] [--max-chars N] [--max-depth N] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	eng := engine.New(st, runner.NewOSExecutor())
	res, err := eng.Get(context.Background(), positional[0], opts)
	if err != nil {
		return err
	}

	if a.jsonMode {
		return a.writeJSON(res)
	}
	if res.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 预设：%s（共 %d 个预设：文本 %d，外部命令 %d，最大深度 %d）\n",
			res.Preset, len(res.ResolvedPresets), res.Plan.TextCount, res.Plan.CmdCount, res.Plan.MaxDepth)
		_, _ = fmt.Fprint(a.stdout, formatTree(res.Plan.Tree))
		return nil
	}
	_, err = fmt.Fprint(a.stdout, res.Content)
	return err
}
