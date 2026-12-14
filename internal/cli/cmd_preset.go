package cli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func (e *runtimeEnv) runPreset(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("preset 需要子命令：list / show / set / remove / validate（运行 `ectx help preset` 查看用法）")
	}
	switch args[0] {
	case "list":
		return e.runPresetList(args[1:])
	case "show":
		return e.runPresetShow(args[1:])
	case "set":
		return e.runPresetSet(args[1:])
	case "remove":
		return e.runPresetRemove(args[1:])
	case "validate":
		return e.runPresetValidate(args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 preset 子命令 %q（可用：list / show / set / remove / validate）", args[0]))
	}
}

func (e *runtimeEnv) runPresetList(args []string) error {
	var filterTags []string
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlagToken(args[i])
		if name != "--tag" {
			return exitcode.InvalidArg(fmt.Sprintf("preset list 未知选项或参数：%s", args[i]))
		}
		val, err := resolveFlagVal(args, &i, name, inline, hasInline)
		if err != nil {
			return err
		}
		filterTags = append(filterTags, strings.TrimSpace(val))
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	items, storeVer, err := st.LoadPresets()
	if err != nil {
		return err
	}

	names := make([]string, 0, len(items))
	for name, p := range items {
		if matchesAllTags(p.Tags, filterTags) {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	out := make([]model.Preset, 0, len(names))
	for _, name := range names {
		out = append(out, items[name])
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset list", map[string]any{
			"storeVersion": storeVer,
			"count":        len(out),
			"presets":      out,
		})
	}
	if len(out) == 0 {
		e.outln("未找到匹配的预设（使用 `ectx preset set` 创建）。")
		return nil
	}
	for _, p := range out {
		line := fmt.Sprintf("- %s (v%d, sources=%d, includes=%d)", p.Name, p.Version, len(p.Sources), len(p.Includes))
		if len(p.Tags) > 0 {
			line += " [" + strings.Join(p.Tags, ", ") + "]"
		}
		if p.Description != "" {
			line += " ｜ " + p.Description
		}
		e.outln(line)
	}
	return nil
}

func matchesAllTags(presetTags, required []string) bool {
	if len(required) == 0 {
		return true
	}
	set := make(map[string]struct{}, len(presetTags))
	for _, t := range presetTags {
		set[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, req := range required {
		if _, ok := set[strings.ToLower(strings.TrimSpace(req))]; !ok {
			return false
		}
	}
	return true
}

type presetShowOpts struct {
	resolved bool
	vars     map[string]string
	varsFile string
}

func parsePresetShowFlags(args []string) (presetShowOpts, error) {
	opts := presetShowOpts{vars: make(map[string]string)}
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlagToken(args[i])
		switch name {
		case "--resolved":
			opts.resolved = true
		case "--var":
			raw, err := resolveFlagVal(args, &i, name, inline, hasInline)
			if err != nil {
				return opts, err
			}
			k, v, err := parseKeyValue(name, raw)
			if err != nil {
				return opts, err
			}
			opts.vars[k] = v
		case "--vars-file":
			raw, err := resolveFlagVal(args, &i, name, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.varsFile = raw
		default:
			return opts, exitcode.InvalidArg(fmt.Sprintf("preset show 未知选项或参数：%s", args[i]))
		}
	}
	return opts, nil
}

func (e *runtimeEnv) runPresetShow(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("preset show 需要位置参数：<预设名>")
	}
	presetName := args[0]
	opts, err := parsePresetShowFlags(args[1:])
	if err != nil {
		return err
	}
	vars, err := e.mergeVars(opts.varsFile, opts.vars)
	if err != nil {
		return err
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}

	if !opts.resolved {
		p, err := st.GetPreset(presetName)
		if err != nil {
			return err
		}
		if e.globals.jsonOutput {
			return e.emitJSON("preset show", map[string]any{"preset": p})
		}
		e.printPresetDetail(p)
		return nil
	}

	presets, _, err := st.LoadPresets()
	if err != nil {
		return err
	}
	upstreams, _, err := st.LoadUpstreams()
	if err != nil {
		return err
	}
	plan, err := engine.ResolvePlan(presets, upstreams, presetName, engine.ResolveOptions{
		ValidateOnly: len(vars) == 0,
		ProvidedVars: vars,
	})
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("preset show", map[string]any{"resolved": true, "plan": plan})
	}
	printPlan(e, plan, false)
	return nil
}

func (e *runtimeEnv) printPresetDetail(p model.Preset) {
	e.outf("预设：%s（版本：%d）\n", p.Name, p.Version)
	if p.Description != "" {
		e.outf("说明：%s\n", p.Description)
	}
	if len(p.Tags) > 0 {
		e.outf("标签：%s\n", strings.Join(p.Tags, ", "))
	}
	if len(p.Includes) > 0 {
		e.outf("引用子预设：%s\n", strings.Join(p.Includes, ", "))
	}
	if len(p.Vars) > 0 {
		e.outln("声明变量：")
		vNames := make([]string, 0, len(p.Vars))
		for k := range p.Vars {
			vNames = append(vNames, k)
		}
		sort.Strings(vNames)
		for _, k := range vNames {
			spec := p.Vars[k]
			def := ""
			if spec.Default != nil {
				def = fmt.Sprintf(" 默认=%q", *spec.Default)
			}
			e.outf("  - %s (required=%v%s) %s\n", k, spec.Required, def, spec.Description)
		}
	}
	if len(p.Sources) > 0 {
		e.outln("来源清单：")
		for i, src := range p.Sources {
			id := src.ID
			if id == "" {
				id = fmt.Sprintf("#%d", i+1)
			}
			opt := "必选"
			if src.Optional {
				opt = "可选"
			}
			e.outf("  %d. %s -> 上游 %s（%s）\n", i+1, id, src.Upstream, opt)
		}
	}
}

type presetSetOpts struct {
	specFile        string
	usedShortcut    bool
	expectedVersion *int64
	dryRun          bool

	desc       string
	tags       []string
	includes   []string
	upstreamID string
	sourceID   string
	title      string
	optional   bool
	timeoutMs  int
	paramsJSON string
	paramsFile string
}

func parsePresetSetFlags(args []string) (presetSetOpts, error) {
	var opts presetSetOpts
	for i := 0; i < len(args); i++ {
		if err := applyPresetSetFlag(args, &i, &opts); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func applyPresetSetFlag(args []string, idx *int, opts *presetSetOpts) error {
	name, inline, hasInline := splitFlagToken(args[*idx])
	switch name {
	case "--dry-run":
		opts.dryRun = true
		return nil
	case "--optional":
		opts.optional = true
		opts.usedShortcut = true
		return nil
	}

	raw, err := resolveFlagVal(args, idx, name, inline, hasInline)
	if err != nil {
		return err
	}

	switch name {
	case "--file":
		opts.specFile = raw
	case "--expected-version":
		v, err := parseInt64Flag(name, raw)
		if err != nil {
			return err
		}
		opts.expectedVersion = &v
	case "--timeout-ms":
		v, err := parseIntFlag(name, raw)
		if err != nil {
			return err
		}
		opts.timeoutMs = v
		opts.usedShortcut = true
	default:
		return applyPresetShortcutStringFlag(name, raw, opts)
	}
	return nil
}

func applyPresetShortcutStringFlag(name, raw string, opts *presetSetOpts) error {
	switch name {
	case "--desc":
		opts.desc = raw
	case "--tag":
		opts.tags = append(opts.tags, raw)
	case "--include":
		opts.includes = append(opts.includes, raw)
	case "--upstream":
		opts.upstreamID = raw
	case "--source-id":
		opts.sourceID = raw
	case "--title":
		opts.title = raw
	case "--params":
		opts.paramsJSON = raw
	case "--params-file":
		opts.paramsFile = raw
	default:
		return exitcode.InvalidArg(fmt.Sprintf("preset set 未知选项或参数：%s", name))
	}
	opts.usedShortcut = true
	return nil
}

func (e *runtimeEnv) buildPresetFromSetOpts(presetName string, opts presetSetOpts) (model.Preset, error) {
	if opts.specFile != "" && opts.usedShortcut {
		return model.Preset{}, exitcode.InvalidArg("preset set 中 --file 与快捷参数互斥，请二选一")
	}
	if opts.paramsJSON != "" && opts.paramsFile != "" {
		return model.Preset{}, exitcode.InvalidArg("preset set 中 --params 与 --params-file 互斥")
	}
	if opts.specFile != "" {
		return e.loadPresetFromFile(presetName, opts.specFile)
	}
	return e.buildShortcutPreset(presetName, opts)
}

func (e *runtimeEnv) loadPresetFromFile(presetName, specFile string) (model.Preset, error) {
	raw, err := e.readInputSource(specFile)
	if err != nil {
		return model.Preset{}, err
	}
	var p model.Preset
	if err := json.Unmarshal(raw, &p); err != nil {
		return model.Preset{}, exitcode.InvalidArg(fmt.Sprintf("解析预设文件 JSON 失败：%v", err))
	}
	if p.Name != "" && p.Name != presetName {
		return model.Preset{}, exitcode.Validation(fmt.Sprintf("命令行预设名 %q 与文件中的 name %q 不一致", presetName, p.Name))
	}
	p.Name = presetName
	return p, nil
}

func (e *runtimeEnv) buildShortcutPreset(presetName string, opts presetSetOpts) (model.Preset, error) {
	p := model.Preset{
		Name:        presetName,
		Description: opts.desc,
		Tags:        opts.tags,
		Includes:    opts.includes,
	}
	if opts.upstreamID == "" {
		if opts.paramsJSON != "" || opts.paramsFile != "" || opts.sourceID != "" || opts.title != "" || opts.optional || opts.timeoutMs > 0 {
			return model.Preset{}, exitcode.InvalidArg("指定来源参数（--params/--source-id/--title/--optional/--timeout-ms）时必须同时指定 --upstream")
		}
		return p, nil
	}
	params, err := e.parseSourceParams(opts.paramsJSON, opts.paramsFile)
	if err != nil {
		return model.Preset{}, err
	}
	p.Sources = []model.SourceSpec{{
		ID:        opts.sourceID,
		Title:     opts.title,
		Upstream:  opts.upstreamID,
		Params:    params,
		Optional:  opts.optional,
		TimeoutMs: opts.timeoutMs,
	}}
	return p, nil
}

func (e *runtimeEnv) parseSourceParams(paramsJSON, paramsFile string) (map[string]any, error) {
	var raw []byte
	switch {
	case paramsJSON != "":
		raw = []byte(paramsJSON)
	case paramsFile != "":
		var err error
		raw, err = e.readInputSource(paramsFile)
		if err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	var params map[string]any
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("解析来源参数 JSON 对象失败：%v", err))
	}
	return params, nil
}

func (e *runtimeEnv) runPresetSet(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("preset set 需要位置参数：<预设名>")
	}
	presetName := args[0]
	opts, err := parsePresetSetFlags(args[1:])
	if err != nil {
		return err
	}
	p, err := e.buildPresetFromSetOpts(presetName, opts)
	if err != nil {
		return err
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, created, err := st.SetPreset(p, opts.expectedVersion, opts.dryRun)
	if err != nil {
		return err
	}

	action, actionCN := "updated", "更新"
	if created {
		action, actionCN = "created", "新增"
	}
	if e.globals.jsonOutput {
		return e.emitJSON("preset set", map[string]any{"dryRun": opts.dryRun, "action": action, "preset": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 将%s预设 %s（目标版本：%d，sources=%d，includes=%d），未写入磁盘。\n",
			actionCN, saved.Name, saved.Version, len(saved.Sources), len(saved.Includes))
		return nil
	}
	e.outf("已%s预设 %s（版本：%d，sources=%d，includes=%d）。\n",
		actionCN, saved.Name, saved.Version, len(saved.Sources), len(saved.Includes))
	return nil
}

func (e *runtimeEnv) runPresetRemove(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("preset remove 需要位置参数：<预设名>")
	}
	presetName := args[0]
	rest := args[1:]

	var (
		expectedVersion *int64
		force           bool
		dryRun          bool
	)
	for i := 0; i < len(rest); i++ {
		name, inline, hasInline := splitFlagToken(rest[i])
		switch name {
		case "--force":
			force = true
		case "--dry-run":
			dryRun = true
		case "--expected-version":
			raw, err := resolveFlagVal(rest, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseInt64Flag(name, raw)
			if err != nil {
				return err
			}
			expectedVersion = &v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset remove 未知选项或参数：%s", rest[i]))
		}
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	removed, err := st.RemovePreset(presetName, expectedVersion, force, dryRun)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("preset remove", map[string]any{"dryRun": dryRun, "removed": removed, "forced": force})
	}
	if dryRun {
		e.outf("[预演] 将删除预设 %s（当前版本：%d），未写入磁盘。\n", removed.Name, removed.Version)
		return nil
	}
	e.outf("已删除预设 %s（原版本：%d）。\n", removed.Name, removed.Version)
	return nil
}

func (e *runtimeEnv) runPresetValidate(args []string) error {
	validateAll, targetName, err := parseTargetOrAll(args, "preset validate", "预设名")
	if err != nil {
		return err
	}
	if !validateAll && targetName == "" {
		validateAll = true
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	presets, _, err := st.LoadPresets()
	if err != nil {
		return err
	}
	upstreams, _, err := st.LoadUpstreams()
	if err != nil {
		return err
	}

	var names []string
	if validateAll {
		for k := range presets {
			names = append(names, k)
		}
		sort.Strings(names)
	} else {
		if _, ok := presets[targetName]; !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", targetName))
		}
		names = []string{targetName}
	}

	issues := engine.ValidatePresets(presets, upstreams, names)
	if len(issues) > 0 {
		if !e.globals.jsonOutput {
			for _, iss := range issues {
				e.outf("[FAIL] %s: [%s] %s\n", iss.Preset, iss.Code, iss.Message)
			}
		}
		return exitcode.Validation(fmt.Sprintf("共校验 %d 个预设，发现 %d 处问题", len(names), len(issues))).
			WithDetail("checked", len(names)).
			WithDetail("issues", issues)
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset validate", map[string]any{
			"checked": len(names),
			"valid":   true,
			"issues":  []engine.ValidationIssue{},
		})
	}
	e.outf("校验通过：共检查 %d 个预设，零错误。\n", len(names))
	return nil
}

func parseTargetOrAll(args []string, cmdName, targetLabel string) (bool, string, error) {
	var all bool
	var target string
	for _, a := range args {
		switch {
		case a == "--all":
			all = true
		case strings.HasPrefix(a, "--"):
			return false, "", exitcode.InvalidArg(fmt.Sprintf("%s 未知选项：%s", cmdName, a))
		default:
			if target != "" {
				return false, "", exitcode.InvalidArg(fmt.Sprintf("%s 最多指定一个%s（或使用 --all）", cmdName, targetLabel))
			}
			target = a
		}
	}
	if all && target != "" {
		return false, "", exitcode.InvalidArg(fmt.Sprintf("%s 中 <%s> 与 --all 互斥", cmdName, targetLabel))
	}
	return all, target, nil
}
