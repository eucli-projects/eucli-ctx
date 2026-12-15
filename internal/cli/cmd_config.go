package cli

import (
	"fmt"
	"strings"

	"eucli-ctx/internal/datadir"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/store"
)

func (a *appContext) cmdConfig(args []string) error {
	sub := "show"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}

	st, resolved, err := a.openStore()
	if err != nil {
		return err
	}

	switch sub {
	case "show":
		return a.cmdConfigShow(st, resolved, rest)
	case "set":
		return a.cmdConfigSet(st, rest)
	case "reset":
		return a.cmdConfigReset(st, rest)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("config 未知子命令 %q（支持 show / set / reset）", sub))
	}
}

func (a *appContext) cmdConfigShow(st *store.Store, resolved datadir.Resolved, rest []string) error {
	if len(rest) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("config show 不支持参数 %q", rest[0]))
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dataDir": resolved, "config": cfg})
	}
	_, _ = fmt.Fprintf(a.stdout, "数据目录:          %s（来源：%s）\n", resolved.Path, resolved.Source)
	_, _ = fmt.Fprintf(a.stdout, "默认超时(ms):      %d\n", cfg.DefaultTimeoutMs)
	_, _ = fmt.Fprintf(a.stdout, "单命令输出上限(B): %d\n", cfg.MaxOutputBytes)
	_, _ = fmt.Fprintf(a.stdout, "聚合总字符上限:    %d（0=不限）\n", cfg.MaxTotalChars)
	_, _ = fmt.Fprintf(a.stdout, "最大嵌套深度:      %d（0=不限，循环始终禁止）\n", cfg.MaxNestingDepth)
	return nil
}

func (a *appContext) cmdConfigSet(st *store.Store, rest []string) error {
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	changed, dryRun, err := parseConfigSetArgs(rest, &cfg)
	if err != nil {
		return err
	}
	if !changed {
		return exitcode.InvalidArg("config set 未指定任何配置项")
	}
	saved, err := st.SaveConfig(cfg, dryRun)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": dryRun, "config": saved})
	}
	if dryRun {
		_, _ = fmt.Fprintln(a.stdout, "[预演] 全局配置校验通过")
		return nil
	}
	_, _ = fmt.Fprintln(a.stdout, "已更新全局便携配置")
	return nil
}

func parseConfigSetArgs(rest []string, cfg *model.Config) (bool, bool, error) {
	changed := false
	dryRun := false
	for i := 0; i < len(rest); i++ {
		name, inline, hasInline := splitFlag(rest[i])
		switch name {
		case "--default-timeout-ms", "--max-output-bytes", "--max-total-chars", "--max-nesting-depth":
			raw, err := consumeFlagValue(rest, &i, name, inline, hasInline)
			if err != nil {
				return false, false, err
			}
			v, err := parseIntFlag(raw, name)
			if err != nil {
				return false, false, err
			}
			applyConfigIntField(cfg, name, v)
			changed = true
		case "--dry-run":
			dryRun = true
		default:
			return false, false, exitcode.InvalidArg(fmt.Sprintf("config set 不支持参数 %q", rest[i]))
		}
	}
	return changed, dryRun, nil
}

func applyConfigIntField(cfg *model.Config, flagName string, v int) {
	switch flagName {
	case "--default-timeout-ms":
		cfg.DefaultTimeoutMs = v
	case "--max-output-bytes":
		cfg.MaxOutputBytes = v
	case "--max-total-chars":
		cfg.MaxTotalChars = v
	case "--max-nesting-depth":
		cfg.MaxNestingDepth = v
	}
}

func (a *appContext) cmdConfigReset(st *store.Store, rest []string) error {
	dryRun := false
	for _, arg := range rest {
		if arg == "--dry-run" {
			dryRun = true
			continue
		}
		return exitcode.InvalidArg(fmt.Sprintf("config reset 不支持参数 %q", arg))
	}
	saved, err := st.ResetConfig(dryRun)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": dryRun, "config": saved})
	}
	if dryRun {
		_, _ = fmt.Fprintln(a.stdout, "[预演] 将恢复默认配置")
		return nil
	}
	_, _ = fmt.Fprintln(a.stdout, "已恢复默认便携配置")
	return nil
}
