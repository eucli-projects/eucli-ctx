package cli

import (
	"fmt"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func (e *runtimeEnv) runConfig(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("config 需要子命令：show / set / reset（运行 `ectx help config` 查看用法）")
	}
	switch args[0] {
	case "show":
		return e.runConfigShow(args[1:])
	case "set":
		return e.runConfigSet(args[1:])
	case "reset":
		return e.runConfigReset(args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 config 子命令 %q（可用：show / set / reset）", args[0]))
	}
}

func (e *runtimeEnv) runConfigShow(args []string) error {
	if len(args) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("config show 不接受多余参数：%v", args))
	}
	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("config show", map[string]any{"config": cfg, "dataDir": st.Dir})
	}
	e.outf("数据目录：%s（来源：%s）\n", st.Dir.Path, st.Dir.Source)
	if st.Dir.IsOverride {
		e.outln("提示：当前使用显式覆盖的数据目录，而非默认便携目录。")
	}
	e.outf("版本：%d\n", cfg.Version)
	e.outf("connectTimeoutMs：%d\n", cfg.ConnectTimeoutMs)
	e.outf("probeTimeoutMs：%d\n", cfg.ProbeTimeoutMs)
	e.outf("fetchTimeoutMs：%d\n", cfg.FetchTimeoutMs)
	e.outf("maxResponseBytes：%d\n", cfg.MaxResponseBytes)
	e.outf("defaultMaxChars：%d\n", cfg.DefaultMaxChars)
	return nil
}

type configSetOpts struct {
	changed         bool
	expectedVersion *int64
	dryRun          bool
}

func parseConfigSetFlags(args []string, cfg *model.Config) (configSetOpts, error) {
	var opts configSetOpts
	for i := 0; i < len(args); i++ {
		if err := applyConfigSetFlag(args, &i, cfg, &opts); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func applyConfigSetFlag(args []string, idx *int, cfg *model.Config, opts *configSetOpts) error {
	name, inline, hasInline := splitFlagToken(args[*idx])
	if name == "--dry-run" {
		opts.dryRun = true
		return nil
	}
	getVal := func() (string, error) {
		if hasInline {
			return inline, nil
		}
		return nextFlagValue(args, idx, name)
	}

	switch name {
	case "--connect-timeout-ms", "--probe-timeout-ms", "--fetch-timeout-ms", "--default-max-chars":
		raw, err := getVal()
		if err != nil {
			return err
		}
		v, err := parseIntFlag(name, raw)
		if err != nil {
			return err
		}
		assignConfigInt(name, v, cfg)
		opts.changed = true
	case "--max-response-bytes":
		raw, err := getVal()
		if err != nil {
			return err
		}
		v, err := parseInt64Flag(name, raw)
		if err != nil {
			return err
		}
		cfg.MaxResponseBytes = v
		opts.changed = true
	case "--expected-version":
		raw, err := getVal()
		if err != nil {
			return err
		}
		v, err := parseInt64Flag(name, raw)
		if err != nil {
			return err
		}
		opts.expectedVersion = &v
	default:
		return exitcode.InvalidArg(fmt.Sprintf("config set 未知选项或参数：%s", args[*idx]))
	}
	return nil
}

func assignConfigInt(flagName string, v int, cfg *model.Config) {
	switch flagName {
	case "--connect-timeout-ms":
		cfg.ConnectTimeoutMs = v
	case "--probe-timeout-ms":
		cfg.ProbeTimeoutMs = v
	case "--fetch-timeout-ms":
		cfg.FetchTimeoutMs = v
	case "--default-max-chars":
		cfg.DefaultMaxChars = v
	}
}

func (e *runtimeEnv) runConfigSet(args []string) error {
	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	opts, err := parseConfigSetFlags(args, &cfg)
	if err != nil {
		return err
	}
	if !opts.changed {
		return exitcode.InvalidArg("config set 至少需要指定一个待修改的配置项")
	}

	saved, err := st.SaveConfig(cfg, opts.expectedVersion, opts.dryRun)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("config set", map[string]any{"dryRun": opts.dryRun, "config": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 配置校验通过（目标版本：%d），未写入磁盘。\n", saved.Version)
		return nil
	}
	e.outf("配置已更新（版本：%d，目录：%s）。\n", saved.Version, st.Dir.Path)
	return nil
}

func (e *runtimeEnv) runConfigReset(args []string) error {
	var (
		yes             bool
		dryRun          bool
		expectedVersion *int64
	)
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlagToken(args[i])
		switch name {
		case "--yes":
			yes = true
		case "--dry-run":
			dryRun = true
		case "--expected-version":
			raw, err := resolveFlagVal(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseInt64Flag(name, raw)
			if err != nil {
				return err
			}
			expectedVersion = &v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("config reset 未知选项或参数：%s", args[i]))
		}
	}
	if !yes && !dryRun {
		return exitcode.InvalidArg("重置全局配置具有破坏性，请显式传入 --yes 确认（或先使用 --dry-run 预演）")
	}
	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, err := st.ResetConfig(expectedVersion, dryRun)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("config reset", map[string]any{"dryRun": dryRun, "config": saved})
	}
	if dryRun {
		e.outf("[预演] 将重置为默认配置（目标版本：%d），未写入磁盘。\n", saved.Version)
		return nil
	}
	e.outf("配置已重置为默认值（版本：%d）。\n", saved.Version)
	return nil
}

func resolveFlagVal(args []string, idx *int, name, inline string, hasInline bool) (string, error) {
	if hasInline {
		return inline, nil
	}
	return nextFlagValue(args, idx, name)
}
