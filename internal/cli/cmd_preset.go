package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/store"
)

type presetSpecInput struct {
	ID                  string            `json:"id,omitempty"`
	Kind                model.PresetKind  `json:"kind"`
	Description         string            `json:"description,omitempty"`
	Tags                []string          `json:"tags,omitempty"`
	Content             string            `json:"content,omitempty"`
	Command             string            `json:"command,omitempty"`
	Args                []string          `json:"args,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
	WorkDir             string            `json:"workDir,omitempty"`
	TimeoutMs           int               `json:"timeoutMs,omitempty"`
	TrimTrailingNewline bool              `json:"trimTrailingNewline,omitempty"`
}

type presetPatchSpecInput struct {
	Description         *string           `json:"description,omitempty"`
	Content             *string           `json:"content,omitempty"`
	Command             *string           `json:"command,omitempty"`
	Args                *[]string         `json:"args,omitempty"`
	AddEnv              map[string]string `json:"addEnv,omitempty"`
	RemoveEnv           []string          `json:"removeEnv,omitempty"`
	AddTags             []string          `json:"addTags,omitempty"`
	RemoveTags          []string          `json:"removeTags,omitempty"`
	WorkDir             *string           `json:"workDir,omitempty"`
	TimeoutMs           *int              `json:"timeoutMs,omitempty"`
	TrimTrailingNewline *bool             `json:"trimTrailingNewline,omitempty"`
}

type presetSetFlags struct {
	id          string
	specFile    string
	kindStr     string
	desc        string
	tags        []string
	contentSet  bool
	contentVal  string
	contentFile string
	cmdStr      string
	cmdArgs     []string
	envMap      map[string]string
	workDir     string
	timeoutMs   int
	trimOut     bool
	inlineFlags bool
	writeOpts   store.WriteOptions
}

type presetPatchFlags struct {
	id          string
	specFile    string
	patch       store.PresetPatch
	argsChanged bool
	newArgs     []string
	contentFile string
	inlineFlags bool
	writeOpts   store.WriteOptions
}

func (a *appContext) cmdPreset(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("缺少 preset 子命令（list / show / set / patch / remove / deps / tree / callers / validate）")
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]
	switch sub {
	case "list":
		return a.cmdPresetList(rest)
	case "show":
		return a.cmdPresetShow(rest)
	case "set":
		return a.cmdPresetSet(rest)
	case "patch":
		return a.cmdPresetPatch(rest)
	case "remove", "rm", "delete":
		return a.cmdPresetRemove(rest)
	case "deps":
		return a.cmdPresetDeps(rest)
	case "tree":
		return a.cmdPresetTree(rest)
	case "callers", "rdeps", "used-by":
		return a.cmdPresetCallers(rest)
	case "validate":
		return a.cmdPresetValidate(rest)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("preset 未知子命令 %q；运行 ectx help preset 查看用法", sub))
	}
}

func (a *appContext) cmdPresetList(args []string) error {
	var (
		kindFilter model.PresetKind
		tagFilter  string
	)
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlag(args[i])
		switch name {
		case "--kind":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			kindFilter = model.PresetKind(strings.ToLower(strings.TrimSpace(v)))
		case "--tag":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			tagFilter = v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset list 不支持参数 %q", args[i]))
		}
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	items, err := st.ListPresets(kindFilter, tagFilter)
	if err != nil {
		return err
	}

	masked := make([]model.Preset, len(items))
	for i, p := range items {
		masked[i] = p.MaskedCopy()
	}

	if a.jsonMode {
		return a.writeJSON(map[string]any{"count": len(masked), "presets": masked})
	}
	if len(masked) == 0 {
		_, _ = fmt.Fprintln(a.stdout, "（当前无符合条件的预设）")
		return nil
	}
	for _, p := range masked {
		tagStr := ""
		if len(p.Tags) > 0 {
			tagStr = " #" + strings.Join(p.Tags, " #")
		}
		_, _ = fmt.Fprintf(a.stdout, "%-24s [%-7s] v%-3d  %s%s\n", p.ID, p.Kind, p.Version, p.Description, tagStr)
	}
	return nil
}

func (a *appContext) cmdPresetShow(args []string) error {
	var (
		rawMode    bool
		positional []string
	)
	for _, arg := range args {
		switch {
		case arg == "--raw":
			rawMode = true
		case strings.HasPrefix(arg, "-"):
			return exitcode.InvalidArg(fmt.Sprintf("preset show 不支持参数 %q", arg))
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：ectx preset show <ID> [--raw] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	p, err := st.GetPreset(positional[0])
	if err != nil {
		return err
	}
	masked := p.MaskedCopy()

	if a.jsonMode {
		return a.writeJSON(masked)
	}
	if rawMode {
		if masked.Kind == model.KindText {
			_, err = fmt.Fprint(a.stdout, masked.Content)
			return err
		}
		_, err = fmt.Fprintln(a.stdout, strings.TrimSpace(strings.Join(append([]string{masked.Command}, masked.Args...), " ")))
		return err
	}
	a.printPresetHuman(masked)
	return nil
}

func (a *appContext) printPresetHuman(masked model.Preset) {
	_, _ = fmt.Fprintf(a.stdout, "ID:          %s\n", masked.ID)
	_, _ = fmt.Fprintf(a.stdout, "类型:        %s\n", masked.Kind)
	_, _ = fmt.Fprintf(a.stdout, "版本:        v%d\n", masked.Version)
	if masked.Description != "" {
		_, _ = fmt.Fprintf(a.stdout, "简介:        %s\n", masked.Description)
	}
	if len(masked.Tags) > 0 {
		_, _ = fmt.Fprintf(a.stdout, "标签:        %s\n", strings.Join(masked.Tags, ", "))
	}
	_, _ = fmt.Fprintf(a.stdout, "更新时间:    %s\n", masked.UpdatedAt)
	if masked.Kind == model.KindText {
		_, _ = fmt.Fprintf(a.stdout, "\n--- 正文 ---\n%s", masked.Content)
		if !strings.HasSuffix(masked.Content, "\n") {
			_, _ = fmt.Fprintln(a.stdout)
		}
		return
	}
	_, _ = fmt.Fprintf(a.stdout, "命令:        %s\n", masked.Command)
	if len(masked.Args) > 0 {
		_, _ = fmt.Fprintf(a.stdout, "参数:        %q\n", masked.Args)
	}
	if masked.WorkDir != "" {
		_, _ = fmt.Fprintf(a.stdout, "工作目录:    %s\n", masked.WorkDir)
	}
	if masked.TimeoutMs > 0 {
		_, _ = fmt.Fprintf(a.stdout, "超时(ms):    %d\n", masked.TimeoutMs)
	}
	if masked.TrimTrailingNewline {
		_, _ = fmt.Fprintf(a.stdout, "裁剪尾换行:  true\n")
	}
	if len(masked.Env) > 0 {
		_, _ = fmt.Fprintf(a.stdout, "环境变量:    %v\n", masked.Env)
	}
}

func (a *appContext) cmdPresetSet(args []string) error {
	f, err := parsePresetSetFlags(args)
	if err != nil {
		return err
	}
	preset, err := a.buildPresetFromSetFlags(f)
	if err != nil {
		return err
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.SavePreset(preset, f.writeOpts)
	if err != nil {
		return err
	}

	masked := saved.MaskedCopy()
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": f.writeOpts.DryRun, "preset": masked})
	}
	if f.writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将写入预设 %s [%s]（版本 v%d）\n", masked.ID, masked.Kind, masked.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已写入预设 %s [%s]（版本 v%d）\n", masked.ID, masked.Kind, masked.Version)
	return nil
}

func parsePresetSetFlags(args []string) (presetSetFlags, error) {
	var (
		f          presetSetFlags
		positional []string
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		if err := applyPresetSetFlag(&f, args, &i); err != nil {
			return f, err
		}
	}
	if len(positional) != 1 {
		return f, exitcode.InvalidArg("用法：ectx preset set <ID> (--spec-file <PATH|-> | --kind text|command ...)")
	}
	f.id = positional[0]
	return f, nil
}

func applyPresetSetFlag(f *presetSetFlags, args []string, i *int) error {
	name, inline, hasInline := splitFlag(args[*i])
	switch name {
	case "--spec-file":
		v, err := consumeFlagValue(args, i, name, inline, hasInline)
		f.specFile = v
		return err
	case "--expected-version":
		raw, err := consumeFlagValue(args, i, name, inline, hasInline)
		if err != nil {
			return err
		}
		v, err := parseUint64Flag(raw, name)
		f.writeOpts.ExpectedVersion = v
		return err
	case "--dry-run":
		f.writeOpts.DryRun = true
		return nil
	case "--trim":
		f.trimOut = true
		f.inlineFlags = true
		return nil
	case "--kind", "--desc", "--tag", "--content", "--content-file", "--command", "--arg", "--env", "--work-dir", "--timeout-ms":
		raw, err := consumeFlagValue(args, i, name, inline, hasInline)
		if err != nil {
			return err
		}
		f.inlineFlags = true
		return assignPresetSetValue(f, name, raw)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("preset set 不支持参数 %q", args[*i]))
	}
}

func assignPresetSetValue(f *presetSetFlags, name, raw string) error {
	switch name {
	case "--kind":
		f.kindStr = strings.ToLower(strings.TrimSpace(raw))
	case "--desc":
		f.desc = raw
	case "--tag":
		f.tags = append(f.tags, raw)
	case "--content":
		f.contentSet = true
		f.contentVal = raw
	case "--content-file":
		f.contentFile = raw
	case "--command":
		f.cmdStr = raw
	case "--arg":
		f.cmdArgs = append(f.cmdArgs, raw)
	case "--env":
		k, v, err := parseKeyValue(raw, name)
		if err != nil {
			return err
		}
		if f.envMap == nil {
			f.envMap = make(map[string]string)
		}
		f.envMap[k] = v
	case "--work-dir":
		f.workDir = raw
	case "--timeout-ms":
		v, err := parseIntFlag(raw, name)
		if err != nil {
			return err
		}
		f.timeoutMs = v
	}
	return nil
}

func (a *appContext) buildPresetFromSetFlags(f presetSetFlags) (model.Preset, error) {
	if f.specFile != "" && f.inlineFlags {
		return model.Preset{}, exitcode.InvalidArg("--spec-file 与命令行字段参数互斥，请仅选其一")
	}
	if f.specFile != "" {
		return a.decodePresetSpecFile(f.id, f.specFile)
	}
	if f.contentSet && f.contentFile != "" {
		return model.Preset{}, exitcode.InvalidArg("--content 与 --content-file 互斥")
	}
	contentVal := f.contentVal
	if f.contentFile != "" {
		raw, err := a.readFileOrStdin(f.contentFile)
		if err != nil {
			return model.Preset{}, err
		}
		contentVal = string(raw)
	}
	return model.Preset{
		ID:                  f.id,
		Kind:                model.PresetKind(f.kindStr),
		Description:         f.desc,
		Tags:                f.tags,
		Content:             contentVal,
		Command:             f.cmdStr,
		Args:                f.cmdArgs,
		Env:                 f.envMap,
		WorkDir:             f.workDir,
		TimeoutMs:           f.timeoutMs,
		TrimTrailingNewline: f.trimOut,
	}, nil
}

func (a *appContext) decodePresetSpecFile(id, specFile string) (model.Preset, error) {
	raw, err := a.readFileOrStdin(specFile)
	if err != nil {
		return model.Preset{}, err
	}
	var spec presetSpecInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spec); err != nil {
		return model.Preset{}, exitcode.Validation(fmt.Sprintf("解析预设 JSON 失败：%v", err))
	}
	if spec.ID != "" && spec.ID != id {
		return model.Preset{}, exitcode.Validation(fmt.Sprintf("JSON 内 id=%q 与命令行指定的预设 ID=%q 不一致", spec.ID, id))
	}
	return model.Preset{
		ID:                  id,
		Kind:                spec.Kind,
		Description:         spec.Description,
		Tags:                spec.Tags,
		Content:             spec.Content,
		Command:             spec.Command,
		Args:                spec.Args,
		Env:                 spec.Env,
		WorkDir:             spec.WorkDir,
		TimeoutMs:           spec.TimeoutMs,
		TrimTrailingNewline: spec.TrimTrailingNewline,
	}, nil
}

func (a *appContext) cmdPresetPatch(args []string) error {
	f, err := parsePresetPatchFlags(args)
	if err != nil {
		return err
	}
	patch, err := a.buildPatchFromFlags(f)
	if err != nil {
		return err
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.PatchPreset(f.id, patch, f.writeOpts)
	if err != nil {
		return err
	}
	masked := saved.MaskedCopy()
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": f.writeOpts.DryRun, "preset": masked})
	}
	if f.writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将增量更新预设 %s（版本 v%d）\n", masked.ID, masked.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已增量更新预设 %s（版本 v%d）\n", masked.ID, masked.Version)
	return nil
}

func parsePresetPatchFlags(args []string) (presetPatchFlags, error) {
	var (
		f          presetPatchFlags
		positional []string
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		if err := applyPresetPatchFlag(&f, args, &i); err != nil {
			return f, err
		}
	}
	if len(positional) != 1 {
		return f, exitcode.InvalidArg("用法：ectx preset patch <ID> [增量参数... | --spec-file <PATH|->]")
	}
	f.id = positional[0]
	return f, nil
}

func applyPresetPatchFlag(f *presetPatchFlags, args []string, i *int) error {
	name, inline, hasInline := splitFlag(args[*i])
	switch name {
	case "--spec-file":
		v, err := consumeFlagValue(args, i, name, inline, hasInline)
		f.specFile = v
		return err
	case "--expected-version":
		raw, err := consumeFlagValue(args, i, name, inline, hasInline)
		if err != nil {
			return err
		}
		v, err := parseUint64Flag(raw, name)
		f.writeOpts.ExpectedVersion = v
		return err
	case "--dry-run":
		f.writeOpts.DryRun = true
		return nil
	case "--clear-args":
		f.argsChanged = true
		f.newArgs = []string{}
		f.inlineFlags = true
		return nil
	case "--trim", "--no-trim":
		v := name == "--trim"
		f.patch.TrimTrailingNewline = &v
		f.inlineFlags = true
		return nil
	case "--desc", "--content", "--content-file", "--command", "--arg", "--add-env", "--remove-env", "--add-tag", "--remove-tag", "--work-dir", "--timeout-ms":
		raw, err := consumeFlagValue(args, i, name, inline, hasInline)
		if err != nil {
			return err
		}
		f.inlineFlags = true
		return assignPresetPatchValue(f, name, raw)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("preset patch 不支持参数 %q", args[*i]))
	}
}

func assignPresetPatchValue(f *presetPatchFlags, name, raw string) error {
	switch name {
	case "--desc":
		f.patch.Description = &raw
	case "--content":
		f.patch.Content = &raw
	case "--content-file":
		f.contentFile = raw
	case "--command":
		f.patch.Command = &raw
	case "--arg":
		f.argsChanged = true
		f.newArgs = append(f.newArgs, raw)
	case "--add-env":
		k, v, err := parseKeyValue(raw, name)
		if err != nil {
			return err
		}
		if f.patch.AddEnv == nil {
			f.patch.AddEnv = make(map[string]string)
		}
		f.patch.AddEnv[k] = v
	case "--remove-env":
		f.patch.RemoveEnv = append(f.patch.RemoveEnv, raw)
	case "--add-tag":
		f.patch.AddTags = append(f.patch.AddTags, raw)
	case "--remove-tag":
		f.patch.RemoveTags = append(f.patch.RemoveTags, raw)
	case "--work-dir":
		f.patch.WorkDir = &raw
	case "--timeout-ms":
		v, err := parseIntFlag(raw, name)
		if err != nil {
			return err
		}
		f.patch.TimeoutMs = &v
	}
	return nil
}

func (a *appContext) buildPatchFromFlags(f presetPatchFlags) (store.PresetPatch, error) {
	if f.specFile != "" && f.inlineFlags {
		return store.PresetPatch{}, exitcode.InvalidArg("--spec-file 与命令行补丁参数互斥")
	}
	if f.specFile != "" {
		return a.decodePatchSpecFile(f.specFile)
	}
	if !f.inlineFlags {
		return store.PresetPatch{}, exitcode.InvalidArg("preset patch 未指定任何要修改的字段")
	}
	if f.patch.Content != nil && f.contentFile != "" {
		return store.PresetPatch{}, exitcode.InvalidArg("--content 与 --content-file 互斥")
	}
	patch := f.patch
	if f.contentFile != "" {
		raw, err := a.readFileOrStdin(f.contentFile)
		if err != nil {
			return store.PresetPatch{}, err
		}
		v := string(raw)
		patch.Content = &v
	}
	if f.argsChanged {
		patch.Args = &f.newArgs
	}
	return patch, nil
}

func (a *appContext) decodePatchSpecFile(specFile string) (store.PresetPatch, error) {
	raw, err := a.readFileOrStdin(specFile)
	if err != nil {
		return store.PresetPatch{}, err
	}
	var spec presetPatchSpecInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spec); err != nil {
		return store.PresetPatch{}, exitcode.Validation(fmt.Sprintf("解析补丁 JSON 失败：%v", err))
	}
	return store.PresetPatch{
		Description:         spec.Description,
		Content:             spec.Content,
		Command:             spec.Command,
		Args:                spec.Args,
		AddEnv:              spec.AddEnv,
		RemoveEnv:           spec.RemoveEnv,
		AddTags:             spec.AddTags,
		RemoveTags:          spec.RemoveTags,
		WorkDir:             spec.WorkDir,
		TimeoutMs:           spec.TimeoutMs,
		TrimTrailingNewline: spec.TrimTrailingNewline,
	}, nil
}

func (a *appContext) cmdPresetRemove(args []string) error {
	var (
		positional []string
		writeOpts  store.WriteOptions
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--expected-version":
			raw, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseUint64Flag(raw, name)
			if err != nil {
				return err
			}
			writeOpts.ExpectedVersion = v
		case "--force":
			writeOpts.Force = true
		case "--dry-run":
			writeOpts.DryRun = true
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset remove 不支持参数 %q", arg))
		}
	}
	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：ectx preset remove <ID> [--expected-version N] [--force] [--dry-run] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	removed, err := st.RemovePreset(positional[0], writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": writeOpts.DryRun, "removed": removed.MaskedCopy()})
	}
	if writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将删除预设 %s（版本 v%d）\n", removed.ID, removed.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已删除预设 %s\n", removed.ID)
	return nil
}
