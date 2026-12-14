package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/protocol"
)

type getOptions struct {
	vars           map[string]string
	varsFile       string
	varsFileSet    bool
	maxChars       *int
	fetchTimeoutMs int
	dryRun         bool
	rawOutput      bool
}

func parseGetFlags(args []string) (string, getOptions, error) {
	opts := getOptions{vars: make(map[string]string)}
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--var":              true,
			"--vars-file":        true,
			"--max-chars":        true,
			"--fetch-timeout-ms": true,
		},
		map[string]bool{
			"--dry-run": true,
			"--raw":     true,
		},
	)
	if err != nil {
		return "", opts, err
	}
	if len(pos) != 1 {
		return "", opts, exitcode.InvalidArg("get 需要唯一位置参数：<预设名>（运行 `ectx help get` 查看用法）")
	}
	for _, f := range flags {
		if err := applyGetParsedFlag(f, &opts); err != nil {
			return "", opts, err
		}
	}
	return pos[0], opts, nil
}

func applyGetParsedFlag(f parsedFlag, opts *getOptions) error {
	switch f.Name {
	case "--dry-run":
		opts.dryRun = true
	case "--raw":
		opts.rawOutput = true
	case "--var":
		k, v, err := parseKeyValue(f.Name, f.Value)
		if err != nil {
			return err
		}
		opts.vars[k] = v
	case "--vars-file":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.varsFile = f.Value
		opts.varsFileSet = true
	case "--max-chars":
		v, err := parseIntFlag(f.Name, f.Value)
		if err != nil {
			return err
		}
		if v < 0 {
			return exitcode.InvalidArg("--max-chars 不能为负数")
		}
		opts.maxChars = &v
	case "--fetch-timeout-ms":
		v, err := parseIntFlag(f.Name, f.Value)
		if err != nil {
			return err
		}
		if v <= 0 {
			return exitcode.InvalidArg("--fetch-timeout-ms 必须大于 0")
		}
		opts.fetchTimeoutMs = v
	}
	return nil
}

func (e *runtimeEnv) runGet(ctx context.Context, args []string) error {
	presetName, opts, err := parseGetFlags(args)
	if err != nil {
		return err
	}
	if opts.rawOutput && e.globals.jsonOutput {
		return exitcode.InvalidArg("--raw 与 --json 互斥，请二选一")
	}

	vars, err := e.mergeVars(opts.varsFileSet, opts.varsFile, opts.vars)
	if err != nil {
		return err
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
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

	plan, err := engine.ResolvePlan(presets, upstreams, presetName, engine.ResolveOptions{
		ValidateOnly: false,
		ProvidedVars: vars,
	})
	if err != nil {
		return err
	}

	if opts.dryRun {
		if e.globals.jsonOutput {
			return e.emitJSON("get", map[string]any{"dryRun": true, "plan": plan})
		}
		printPlan(e, plan, true)
		return nil
	}

	client := protocol.NewClient(cfg)
	result, err := engine.Execute(ctx, plan, client, engine.RunOptions{
		MaxChars:       opts.maxChars,
		FetchTimeoutMs: opts.fetchTimeoutMs,
	})
	if err != nil {
		return err
	}

	if e.globals.jsonOutput {
		return e.emitJSON("get", result)
	}
	if opts.rawOutput {
		printRawResult(e, result)
		return nil
	}
	printTextResult(e, result)
	return nil
}

func (e *runtimeEnv) mergeVars(varsFileSet bool, varsFile string, cliVars map[string]string) (map[string]string, error) {
	if !varsFileSet {
		return cliVars, nil
	}
	loaded, err := e.loadVarsFile(varsFile)
	if err != nil {
		return nil, err
	}
	merged := make(map[string]string, len(loaded)+len(cliVars))
	for k, v := range loaded {
		merged[k] = v
	}
	for k, v := range cliVars {
		merged[k] = v
	}
	return merged, nil
}

func (e *runtimeEnv) loadVarsFile(pathOrDash string) (map[string]string, error) {
	raw, err := e.readInputSource(pathOrDash)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := model.DecodeStrictJSON(raw, &obj); err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("解析 --vars-file JSON 对象失败：%v", err))
	}
	out := make(map[string]string, len(obj))
	for k, v := range obj {
		if err := model.ValidateVarName(k); err != nil {
			return nil, err
		}
		switch tv := v.(type) {
		case string:
			out[k] = tv
		case float64, bool:
			out[k] = fmt.Sprint(tv)
		default:
			return nil, exitcode.InvalidArg(fmt.Sprintf("--vars-file 中变量 %q 的值必须为字符串、数字或布尔标量，禁止 null/对象/数组", k))
		}
	}
	return out, nil
}

func printPlan(e *runtimeEnv, plan *engine.ExecutionPlan, isDryRun bool) {
	prefix := ""
	if isDryRun {
		prefix = "[预演] "
	}
	e.outf("%s预设执行计划：%s\n", prefix, plan.Preset)
	if plan.Description != "" {
		e.outf("说明：%s\n", plan.Description)
	}
	e.outf("展开链路：%s\n", strings.Join(plan.ResolvedPresets, " -> "))
	if len(plan.Vars) > 0 {
		keys := sortedMapKeys(plan.Vars)
		pairs := make([]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, fmt.Sprintf("%s=%s", k, plan.Vars[k]))
		}
		e.outf("生效变量：%s\n", strings.Join(pairs, ", "))
	}
	if len(plan.MissingVars) > 0 {
		e.outf("未传必填变量（预览保留占位符）：%s\n", strings.Join(plan.MissingVars, ", "))
	}
	e.outf("拉取步骤（共 %d 步）：\n", len(plan.Steps))
	for _, s := range plan.Steps {
		opt := "必选"
		if s.Optional {
			opt = "可选"
		}
		paramsJSON, _ := json.Marshal(s.Params)
		e.outf("  %d. [%s] %s -> 上游 %s (%s, %s) params=%s\n",
			s.Index, s.FromPreset, s.SourceID, s.Upstream, s.Kind, opt, string(paramsJSON))
	}
}

func printRawResult(e *runtimeEnv, res *engine.GetResult) {
	for i, it := range res.Items {
		if i > 0 {
			e.outln()
		}
		e.out(it.Content)
		if !strings.HasSuffix(it.Content, "\n") {
			e.outln()
		}
	}
}

func printTextResult(e *runtimeEnv, res *engine.GetResult) {
	e.outf("# 上下文预设：%s\n", res.Preset)
	e.outf("> requestId=%s | presets=%s | items=%d | chars=%d | duration=%dms\n",
		res.RequestID,
		strings.Join(res.ResolvedPresets, ","),
		res.Stats.ItemCount,
		res.Stats.TotalChars,
		res.Stats.DurationMs,
	)

	if len(res.Warnings) > 0 {
		e.outln()
		e.outln("## 告警")
		for _, w := range res.Warnings {
			loc := ""
			if w.Upstream != "" {
				loc = fmt.Sprintf("（preset=%s, source=%s, upstream=%s）", w.Preset, w.SourceID, w.Upstream)
			}
			e.outf("- [%s]%s %s\n", w.Code, loc, w.Message)
		}
	}

	if len(res.Items) == 0 {
		e.outln()
		e.outln("（上游未返回任何上下文片段）")
		return
	}

	for i, it := range res.Items {
		printDeliveredItem(e, i+1, it)
	}
}

func printDeliveredItem(e *runtimeEnv, num int, it engine.DeliveredItem) {
	e.outln()
	heading := it.Title
	if heading == "" {
		heading = it.ID
	}
	if heading == "" {
		heading = it.SourceID
	}
	e.outf("## [%d] %s\n", num, heading)

	metaParts := []string{
		"preset=" + it.Preset,
		"upstream=" + it.Upstream,
		"sourceId=" + it.SourceID,
	}
	if it.ID != "" {
		metaParts = append(metaParts, "id="+it.ID)
	}
	if it.Source != "" {
		metaParts = append(metaParts, "source="+it.Source)
	}
	if it.Version != "" {
		metaParts = append(metaParts, "version="+it.Version)
	}
	if it.Truncated {
		metaParts = append(metaParts, "TRUNCATED=true")
	}
	e.outf("> %s\n\n", strings.Join(metaParts, " | "))
	e.out(it.Content)
	if !strings.HasSuffix(it.Content, "\n") {
		e.outln()
	}
	if it.Truncated {
		e.outln("\n[ECTX: 已触及字符预算上限，后续内容已截断]")
	}
}
