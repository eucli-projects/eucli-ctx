package cli

import (
	"fmt"
	"sort"
	"strings"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func (e *runtimeEnv) runPreset(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("preset 需要子命令：list / show / set / patch / remove / validate（运行 `ectx help preset` 查看用法）")
	}
	switch args[0] {
	case "list":
		return e.runPresetList(args[1:])
	case "show":
		return e.runPresetShow(args[1:])
	case "set":
		return e.runPresetSet(args[1:])
	case "patch":
		return e.runPresetPatch(args[1:])
	case "remove":
		return e.runPresetRemove(args[1:])
	case "validate":
		return e.runPresetValidate(args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 preset 子命令 %q（可用：list / show / set / patch / remove / validate）", args[0]))
	}
}

func (e *runtimeEnv) runPresetList(args []string) error {
	pos, flags, err := parseCommandArgs(args, map[string]bool{"--tag": true}, nil)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("preset list 不接受位置参数：%v", pos))
	}
	var filterTags []string
	for _, f := range flags {
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		filterTags = append(filterTags, strings.TrimSpace(f.Value))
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
		return e.emitJSON("preset list", map[string]any{"storeVersion": storeVer, "count": len(out), "presets": out})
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

func (e *runtimeEnv) runPresetShow(args []string) error {
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{"--var": true, "--vars-file": true},
		map[string]bool{"--resolved": true},
	)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return exitcode.InvalidArg("preset show 需要唯一位置参数：<预设名>")
	}
	presetName := pos[0]

	var (
		resolved    bool
		vars        = make(map[string]string)
		varsFile    string
		varsFileSet bool
	)
	for _, f := range flags {
		switch f.Name {
		case "--resolved":
			resolved = true
		case "--var":
			k, v, err := parseKeyValue(f.Name, f.Value)
			if err != nil {
				return err
			}
			vars[k] = v
		case "--vars-file":
			if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
				return err
			}
			varsFile = f.Value
			varsFileSet = true
		}
	}

	mergedVars, err := e.mergeVars(varsFileSet, varsFile, vars)
	if err != nil {
		return err
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	if !resolved {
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
		ValidateOnly: len(mergedVars) == 0,
		ProvidedVars: mergedVars,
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
	specFileSet     bool
	usedShortcut    bool
	expectedVersion *int64
	dryRun          bool

	desc          string
	tags          []string
	includes      []string
	upstreamID    string
	sourceID      string
	title         string
	optional      bool
	timeoutMs     int
	paramsJSON    string
	paramsJSONSet bool
	paramsFile    string
	paramsFileSet bool
}

func parsePresetSetFlags(args []string) (string, presetSetOpts, error) {
	var opts presetSetOpts
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--file":             true,
			"--desc":             true,
			"--tag":              true,
			"--include":          true,
			"--upstream":         true,
			"--source-id":        true,
			"--title":            true,
			"--timeout-ms":       true,
			"--params":           true,
			"--params-file":      true,
			"--expected-version": true,
		},
		map[string]bool{
			"--dry-run":  true,
			"--optional": true,
		},
	)
	if err != nil {
		return "", opts, err
	}
	if len(pos) != 1 {
		return "", opts, exitcode.InvalidArg("preset set 需要唯一位置参数：<预设名>")
	}
	for _, f := range flags {
		if err := applyPresetSetParsedFlag(f, &opts); err != nil {
			return "", opts, err
		}
	}
	return pos[0], opts, nil
}

func applyPresetSetParsedFlag(f parsedFlag, opts *presetSetOpts) error {
	switch f.Name {
	case "--dry-run":
		opts.dryRun = true
	case "--optional":
		opts.optional = true
		opts.usedShortcut = true
	case "--file":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.specFile = f.Value
		opts.specFileSet = true
	case "--expected-version":
		v, err := parseExpectedVersion(f.Value)
		if err != nil {
			return err
		}
		opts.expectedVersion = v
	case "--timeout-ms":
		v, err := parseIntFlag(f.Name, f.Value)
		if err != nil {
			return err
		}
		opts.timeoutMs = v
		opts.usedShortcut = true
	case "--params":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.paramsJSON = f.Value
		opts.paramsJSONSet = true
		opts.usedShortcut = true
	case "--params-file":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.paramsFile = f.Value
		opts.paramsFileSet = true
		opts.usedShortcut = true
	default:
		return applyPresetShortcutStringFlag(f.Name, f.Value, opts)
	}
	return nil
}

func applyPresetShortcutStringFlag(name, raw string, opts *presetSetOpts) error {
	switch name {
	case "--desc":
		opts.desc = raw
	case "--tag":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		opts.tags = append(opts.tags, raw)
	case "--include":
		opts.includes = append(opts.includes, raw)
	case "--upstream":
		opts.upstreamID = raw
	case "--source-id":
		opts.sourceID = raw
	case "--title":
		opts.title = raw
	}
	opts.usedShortcut = true
	return nil
}

func (e *runtimeEnv) buildPresetFromSetOpts(presetName string, opts presetSetOpts) (model.Preset, error) {
	if opts.specFileSet && opts.usedShortcut {
		return model.Preset{}, exitcode.InvalidArg("preset set 中 --file 与快捷参数互斥，请二选一")
	}
	if opts.paramsJSONSet && opts.paramsFileSet {
		return model.Preset{}, exitcode.InvalidArg("preset set 中 --params 与 --params-file 互斥")
	}
	if opts.specFileSet {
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
	if err := model.DecodeStrictJSON(raw, &p); err != nil {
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
		if opts.paramsJSONSet || opts.paramsFileSet || opts.sourceID != "" || opts.title != "" || opts.optional || opts.timeoutMs > 0 {
			return model.Preset{}, exitcode.InvalidArg("指定来源参数（--params/--source-id/--title/--optional/--timeout-ms）时必须同时指定 --upstream")
		}
		return p, nil
	}
	params, err := e.parseSourceParams(opts)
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

func (e *runtimeEnv) parseSourceParams(opts presetSetOpts) (map[string]any, error) {
	var raw []byte
	switch {
	case opts.paramsJSONSet:
		raw = []byte(opts.paramsJSON)
	case opts.paramsFileSet:
		var err error
		raw, err = e.readInputSource(opts.paramsFile)
		if err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	var params map[string]any
	if err := model.DecodeStrictJSON(raw, &params); err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("解析来源参数 JSON 对象失败：%v", err))
	}
	return params, nil
}

func (e *runtimeEnv) runPresetSet(args []string) error {
	presetName, opts, err := parsePresetSetFlags(args)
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

type presetPatchOpts struct {
	desc            *string
	addTags         []string
	removeTags      map[string]bool
	addIncludes     []string
	removeIncludes  map[string]bool
	addSourceFile   string
	addSourceSet    bool
	removeSources   map[string]bool
	expectedVersion *int64
	dryRun          bool
	changed         bool
}

func parsePresetPatchFlags(args []string) (string, presetPatchOpts, error) {
	opts := presetPatchOpts{
		removeTags:     make(map[string]bool),
		removeIncludes: make(map[string]bool),
		removeSources:  make(map[string]bool),
	}
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--desc":             true,
			"--add-tag":          true,
			"--remove-tag":       true,
			"--add-include":      true,
			"--remove-include":   true,
			"--add-source-file":  true,
			"--remove-source":    true,
			"--expected-version": true,
		},
		map[string]bool{"--dry-run": true},
	)
	if err != nil {
		return "", opts, err
	}
	if len(pos) != 1 {
		return "", opts, exitcode.InvalidArg("preset patch 需要唯一位置参数：<预设名>")
	}
	for _, f := range flags {
		if err := applyPresetPatchFlag(f, &opts); err != nil {
			return "", opts, err
		}
	}
	return pos[0], opts, nil
}

func applyPresetPatchFlag(f parsedFlag, opts *presetPatchOpts) error {
	switch f.Name {
	case "--dry-run":
		opts.dryRun = true
		return nil
	case "--expected-version":
		v, err := parseExpectedVersion(f.Value)
		if err != nil {
			return err
		}
		opts.expectedVersion = v
		return nil
	case "--desc":
		v := f.Value
		opts.desc = &v
	case "--add-tag":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.addTags = append(opts.addTags, f.Value)
	case "--remove-tag":
		opts.removeTags[f.Value] = true
	case "--add-include":
		opts.addIncludes = append(opts.addIncludes, f.Value)
	case "--remove-include":
		opts.removeIncludes[f.Value] = true
	case "--add-source-file":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.addSourceFile = f.Value
		opts.addSourceSet = true
	case "--remove-source":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.removeSources[f.Value] = true
	}
	opts.changed = true
	return nil
}

func (e *runtimeEnv) runPresetPatch(args []string) error {
	presetName, opts, err := parsePresetPatchFlags(args)
	if err != nil {
		return err
	}
	if !opts.changed {
		return exitcode.InvalidArg("preset patch 至少需要指定一个增量改动选项")
	}

	var addedSource *model.SourceSpec
	if opts.addSourceSet {
		raw, err := e.readInputSource(opts.addSourceFile)
		if err != nil {
			return err
		}
		var spec model.SourceSpec
		if err := model.DecodeStrictJSON(raw, &spec); err != nil {
			return exitcode.InvalidArg(fmt.Sprintf("解析 --add-source-file JSON 失败：%v", err))
		}
		addedSource = &spec
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, err := st.PatchPreset(presetName, opts.expectedVersion, opts.dryRun, func(cur *model.Preset) error {
		applyPresetPatchMutation(cur, opts, addedSource)
		return nil
	})
	if err != nil {
		return err
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset patch", map[string]any{"dryRun": opts.dryRun, "preset": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 将增量更新预设 %s（目标版本：%d，sources=%d，includes=%d），未写入磁盘。\n",
			saved.Name, saved.Version, len(saved.Sources), len(saved.Includes))
		return nil
	}
	e.outf("已增量更新预设 %s（版本：%d，sources=%d，includes=%d）。\n",
		saved.Name, saved.Version, len(saved.Sources), len(saved.Includes))
	return nil
}

func applyPresetPatchMutation(cur *model.Preset, opts presetPatchOpts, addedSource *model.SourceSpec) {
	if opts.desc != nil {
		cur.Description = *opts.desc
	}
	if len(opts.removeTags) > 0 || len(opts.addTags) > 0 {
		var tags []string
		for _, t := range cur.Tags {
			if !opts.removeTags[t] {
				tags = append(tags, t)
			}
		}
		cur.Tags = append(tags, opts.addTags...)
	}
	if len(opts.removeIncludes) > 0 || len(opts.addIncludes) > 0 {
		var incs []string
		for _, inc := range cur.Includes {
			if !opts.removeIncludes[inc] {
				incs = append(incs, inc)
			}
		}
		cur.Includes = model.DeduplicateStrings(append(incs, opts.addIncludes...))
	}
	if len(opts.removeSources) > 0 {
		var srcs []model.SourceSpec
		for _, s := range cur.Sources {
			if s.ID == "" || !opts.removeSources[s.ID] {
				srcs = append(srcs, s)
			}
		}
		cur.Sources = srcs
	}
	if addedSource != nil {
		replaced := false
		if addedSource.ID != "" {
			for i := range cur.Sources {
				if cur.Sources[i].ID == addedSource.ID {
					cur.Sources[i] = *addedSource
					replaced = true
					break
				}
			}
		}
		if !replaced {
			cur.Sources = append(cur.Sources, *addedSource)
		}
	}
}

func (e *runtimeEnv) runPresetRemove(args []string) error {
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{"--expected-version": true},
		map[string]bool{"--force": true, "--dry-run": true},
	)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return exitcode.InvalidArg("preset remove 需要唯一位置参数：<预设名>")
	}
	presetName := pos[0]

	var (
		expectedVersion *int64
		force           bool
		dryRun          bool
	)
	for _, f := range flags {
		switch f.Name {
		case "--force":
			force = true
		case "--dry-run":
			dryRun = true
		case "--expected-version":
			v, err := parseExpectedVersion(f.Value)
			if err != nil {
				return err
			}
			expectedVersion = v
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
	pos, flags, err := parseCommandArgs(args, nil, map[string]bool{"--all": true})
	if err != nil {
		return err
	}
	validateAll := len(flags) > 0
	if len(pos) > 1 {
		return exitcode.InvalidArg("preset validate 最多指定一个预设名（或使用 --all）")
	}
	var targetName string
	if len(pos) == 1 {
		targetName = pos[0]
	}
	if validateAll && targetName != "" {
		return exitcode.InvalidArg("preset validate 中 <预设名> 与 --all 互斥")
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
