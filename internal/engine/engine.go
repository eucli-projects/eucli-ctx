package engine

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/protocol"
)

var placeholderPattern = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

// PlannedStep represents a single resolved upstream fetch step in execution order.
type PlannedStep struct {
	Index      int            `json:"index"`
	FromPreset string         `json:"fromPreset"`
	SourceID   string         `json:"sourceId"`
	Title      string         `json:"title,omitempty"`
	Upstream   string         `json:"upstream"`
	Kind       string         `json:"kind"`
	Params     map[string]any `json:"params"`
	Optional   bool           `json:"optional"`
	TimeoutMs  int            `json:"timeoutMs,omitempty"`
}

// ExecutionPlan is the deterministic, fully-expanded plan produced from a preset.
type ExecutionPlan struct {
	Preset          string                   `json:"preset"`
	Description     string                   `json:"description,omitempty"`
	ResolvedPresets []string                 `json:"resolvedPresets"`
	Vars            map[string]string        `json:"vars,omitempty"`
	MissingVars     []string                 `json:"missingVars,omitempty"`
	DeclaredVars    map[string]model.VarSpec `json:"declaredVars,omitempty"`
	Steps           []PlannedStep            `json:"steps"`
	upstreams       map[string]model.Upstream
}

// DeliveredItem is a fetched context fragment enriched with provenance metadata.
type DeliveredItem struct {
	Preset    string         `json:"preset"`
	SourceID  string         `json:"sourceId"`
	Upstream  string         `json:"upstream"`
	ID        string         `json:"id,omitempty"`
	Title     string         `json:"title,omitempty"`
	Source    string         `json:"source,omitempty"`
	Format    string         `json:"format"`
	Version   string         `json:"version,omitempty"`
	Content   string         `json:"content"`
	Truncated bool           `json:"truncated,omitempty"`
	Meta      map[string]any `json:"meta,omitempty"`
}

// Warning captures a non-fatal warning (explicit optional source failure, budget short-circuit, or upstream warning).
type Warning struct {
	Code     string `json:"code"`
	Preset   string `json:"preset,omitempty"`
	SourceID string `json:"sourceId,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Message  string `json:"message"`
}

// RunStats summarizes an execution.
type RunStats struct {
	StepCount     int   `json:"stepCount"`
	ExecutedSteps int   `json:"executedSteps"`
	SkippedSteps  int   `json:"skippedSteps,omitempty"`
	ItemCount     int   `json:"itemCount"`
	WarningCount  int   `json:"warningCount"`
	TotalChars    int   `json:"totalChars"`
	DurationMs    int64 `json:"durationMs"`
	MaxChars      int   `json:"maxChars,omitempty"`
	Truncated     bool  `json:"truncated"`
	DroppedItems  int   `json:"droppedItems,omitempty"`
}

// GetResult is the full structured result of `ectx get`.
type GetResult struct {
	ProtocolVersion int             `json:"protocolVersion"`
	RequestID       string          `json:"requestId"`
	Preset          string          `json:"preset"`
	ResolvedPresets []string        `json:"resolvedPresets"`
	Items           []DeliveredItem `json:"items"`
	Warnings        []Warning       `json:"warnings"`
	Stats           RunStats        `json:"stats"`
}

// ResolveOptions configures plan resolution.
type ResolveOptions struct {
	ValidateOnly bool
	ProvidedVars map[string]string
}

// ResolvePlan expands includes (DFS with cycle detection & diamond dedup),
// validates upstream references and variables, and interpolates parameters.
func ResolvePlan(
	presets map[string]model.Preset,
	upstreams map[string]model.Upstream,
	rootName string,
	opts ResolveOptions,
) (*ExecutionPlan, error) {
	root, ok := presets[rootName]
	if !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", rootName))
	}

	ordered, err := expandPresetsDFS(presets, rootName)
	if err != nil {
		return nil, err
	}

	resolvedPresetNames, declared := mergeDeclaredVars(ordered)
	effectiveVars, missingVars, err := resolveEffectiveVars(rootName, declared, opts)
	if err != nil {
		return nil, err
	}

	steps, usedUpstreams, err := buildPlannedSteps(ordered, upstreams, declared, effectiveVars, opts)
	if err != nil {
		return nil, err
	}
	if len(steps) == 0 {
		return nil, exitcode.Validation(fmt.Sprintf("预设 %q 展开后没有任何可执行的来源", rootName))
	}

	return &ExecutionPlan{
		Preset:          root.Name,
		Description:     root.Description,
		ResolvedPresets: resolvedPresetNames,
		Vars:            effectiveVars,
		MissingVars:     missingVars,
		DeclaredVars:    declared,
		Steps:           steps,
		upstreams:       usedUpstreams,
	}, nil
}

func expandPresetsDFS(presets map[string]model.Preset, rootName string) ([]model.Preset, error) {
	var ordered []model.Preset
	visited := make(map[string]bool)
	inStack := make(map[string]bool)
	var stack []string

	var walk func(name string) error
	walk = func(name string) error {
		if inStack[name] {
			cycle := append(append([]string(nil), stack...), name)
			return exitcode.Validation(fmt.Sprintf("检测到预设循环引用：%s", strings.Join(cycle, " -> "))).
				WithDetail("cycle", cycle)
		}
		if visited[name] {
			return nil
		}
		p, exists := presets[name]
		if !exists {
			return exitcode.Validation(fmt.Sprintf("被引用的子预设 %q 不存在", name)).
				WithDetail("missingPreset", name)
		}
		inStack[name] = true
		stack = append(stack, name)
		for _, inc := range p.Includes {
			if err := walk(inc); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		delete(inStack, name)
		visited[name] = true
		ordered = append(ordered, p)
		return nil
	}

	if err := walk(rootName); err != nil {
		return nil, err
	}
	return ordered, nil
}

func mergeDeclaredVars(ordered []model.Preset) ([]string, map[string]model.VarSpec) {
	declared := make(map[string]model.VarSpec)
	resolvedPresetNames := make([]string, 0, len(ordered))
	for _, p := range ordered {
		resolvedPresetNames = append(resolvedPresetNames, p.Name)
		for k, spec := range p.Vars {
			prev, hasPrev := declared[k]
			merged := spec
			if hasPrev {
				merged.Required = prev.Required || spec.Required
				if merged.Default == nil && prev.Default != nil {
					merged.Default = prev.Default
				}
				if merged.Description == "" {
					merged.Description = prev.Description
				}
			}
			declared[k] = merged
		}
	}
	return resolvedPresetNames, declared
}

func resolveEffectiveVars(rootName string, declared map[string]model.VarSpec, opts ResolveOptions) (map[string]string, []string, error) {
	effectiveVars := make(map[string]string)
	var missing []string

	keys := make([]string, 0, len(declared))
	for k := range declared {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		spec := declared[k]
		if val, provided := opts.ProvidedVars[k]; provided {
			effectiveVars[k] = val
			continue
		}
		if spec.Default != nil {
			effectiveVars[k] = *spec.Default
			continue
		}
		if spec.Required {
			if !opts.ValidateOnly {
				return nil, nil, exitcode.Validation(fmt.Sprintf("预设 %q 缺少必填变量 %q", rootName, k)).
					WithDetail("missingVar", k)
			}
			missing = append(missing, k)
		}
	}
	for k, v := range opts.ProvidedVars {
		if err := model.ValidateVarName(k); err != nil {
			return nil, nil, err
		}
		effectiveVars[k] = v
	}
	return effectiveVars, missing, nil
}

func buildPlannedSteps(
	ordered []model.Preset,
	upstreams map[string]model.Upstream,
	declared map[string]model.VarSpec,
	effectiveVars map[string]string,
	opts ResolveOptions,
) ([]PlannedStep, map[string]model.Upstream, error) {
	steps := make([]PlannedStep, 0)
	usedUpstreams := make(map[string]model.Upstream)

	for _, p := range ordered {
		for i, src := range p.Sources {
			step, u, err := resolveSourceStep(p, i, src, upstreams, declared, effectiveVars, opts, len(steps)+1)
			if err != nil {
				return nil, nil, err
			}
			usedUpstreams[u.ID] = u
			steps = append(steps, step)
		}
	}
	return steps, usedUpstreams, nil
}

func resolveSourceStep(
	p model.Preset,
	idx int,
	src model.SourceSpec,
	upstreams map[string]model.Upstream,
	declared map[string]model.VarSpec,
	effectiveVars map[string]string,
	opts ResolveOptions,
	stepIndex int,
) (PlannedStep, model.Upstream, error) {
	u, exists := upstreams[src.Upstream]
	if !exists {
		return PlannedStep{}, model.Upstream{}, exitcode.Validation(fmt.Sprintf("预设 %q 引用的上游 %q 未注册", p.Name, src.Upstream)).
			WithDetail("preset", p.Name).
			WithDetail("missingUpstream", src.Upstream)
	}

	sourceID := src.ID
	if sourceID == "" {
		sourceID = fmt.Sprintf("%s#%d", p.Name, idx+1)
	}

	var renderedParams map[string]any
	var renderedTitle string
	if opts.ValidateOnly {
		if err := checkPlaceholdersMap(src.Params, declared, opts.ProvidedVars, p.Name, sourceID); err != nil {
			return PlannedStep{}, model.Upstream{}, err
		}
		if err := checkPlaceholdersString(src.Title, declared, opts.ProvidedVars, p.Name, sourceID); err != nil {
			return PlannedStep{}, model.Upstream{}, err
		}
		renderedParams = interpolateMapBestEffort(src.Params, effectiveVars)
		renderedTitle = interpolateStringBestEffort(src.Title, effectiveVars)
	} else {
		var err error
		renderedParams, err = interpolateMap(src.Params, effectiveVars, p.Name, sourceID)
		if err != nil {
			return PlannedStep{}, model.Upstream{}, err
		}
		renderedTitle, err = interpolateString(src.Title, effectiveVars, p.Name, sourceID)
		if err != nil {
			return PlannedStep{}, model.Upstream{}, err
		}
	}

	return PlannedStep{
		Index:      stepIndex,
		FromPreset: p.Name,
		SourceID:   sourceID,
		Title:      renderedTitle,
		Upstream:   u.ID,
		Kind:       u.Kind,
		Params:     renderedParams,
		Optional:   src.Optional,
		TimeoutMs:  src.TimeoutMs,
	}, u, nil
}

// RunOptions holds runtime overrides for Execute.
type RunOptions struct {
	MaxChars       *int
	FetchTimeoutMs int
}

// Execute runs an ExecutionPlan sequentially against upstreams and enforces budget & error boundaries.
func Execute(ctx context.Context, plan *ExecutionPlan, client *protocol.Client, opts RunOptions) (*GetResult, error) {
	started := time.Now()
	reqID := protocol.NewRequestID()

	maxChars := client.Config.DefaultMaxChars
	if opts.MaxChars != nil {
		maxChars = *opts.MaxChars
	}

	items := make([]DeliveredItem, 0)
	warnings := make([]Warning, 0)
	usedChars := 0
	executedSteps := 0
	skippedSteps := 0

	for idx, step := range plan.Steps {
		if maxChars > 0 && usedChars >= maxChars {
			skippedSteps = len(plan.Steps) - idx
			warnings = append(warnings, Warning{
				Code:     "BUDGET_SHORT_CIRCUIT",
				Preset:   plan.Preset,
				SourceID: step.SourceID,
				Upstream: step.Upstream,
				Message:  fmt.Sprintf("字符预算 %d 已耗尽，已短路跳过后续 %d 个来源拉取", maxChars, skippedSteps),
			})
			break
		}

		executedSteps++
		u := plan.upstreams[step.Upstream]
		timeoutOverride := step.TimeoutMs
		if opts.FetchTimeoutMs > 0 {
			timeoutOverride = opts.FetchTimeoutMs
		}

		remainingBudget := 0
		if maxChars > 0 {
			remainingBudget = maxChars - usedChars
		}

		resp, err := client.Fetch(ctx, reqID, u, model.FetchRequest{
			Preset:   step.FromPreset,
			SourceID: step.SourceID,
			Params:   step.Params,
			Budget:   model.FetchBudget{MaxChars: remainingBudget},
		}, timeoutOverride)
		if err != nil {
			appErr := exitcode.FromError(err)
			if !step.Optional {
				_ = appErr.WithDetail("requestId", reqID).
					WithDetail("preset", step.FromPreset).
					WithDetail("sourceId", step.SourceID).
					WithDetail("upstream", step.Upstream)
				return nil, appErr
			}
			warnings = append(warnings, Warning{
				Code:     appErr.Code,
				Preset:   step.FromPreset,
				SourceID: step.SourceID,
				Upstream: step.Upstream,
				Message:  fmt.Sprintf("可选来源已降级跳过：%s", collapseWhitespace(appErr.Message)),
			})
			continue
		}

		for _, w := range resp.Warnings {
			w = strings.TrimSpace(w)
			if w == "" {
				continue
			}
			warnings = append(warnings, Warning{
				Code:     "UPSTREAM_WARNING",
				Preset:   step.FromPreset,
				SourceID: step.SourceID,
				Upstream: step.Upstream,
				Message:  collapseWhitespace(w),
			})
		}

		for _, rawItem := range resp.Items {
			title := strings.TrimSpace(rawItem.Title)
			if title == "" {
				title = step.Title
			}
			format := strings.TrimSpace(rawItem.Format)
			if format == "" {
				format = "text"
			}
			items = append(items, DeliveredItem{
				Preset:   step.FromPreset,
				SourceID: step.SourceID,
				Upstream: step.Upstream,
				ID:       rawItem.ID,
				Title:    title,
				Source:   rawItem.Source,
				Format:   format,
				Version:  rawItem.Version,
				Content:  rawItem.Content,
				Meta:     rawItem.Meta,
			})
			usedChars += utf8.RuneCountInString(rawItem.Content)
		}
	}

	finalItems, totalChars, truncated, dropped := applyCharBudget(items, maxChars)
	if truncated {
		warnings = append(warnings, Warning{
			Code:    "OUTPUT_TRUNCATED",
			Preset:  plan.Preset,
			Message: fmt.Sprintf("上下文正文达到字符上限 %d，已截断输出（丢弃后续片段数：%d）", maxChars, dropped),
		})
	}

	return &GetResult{
		ProtocolVersion: model.ProtocolVersion,
		RequestID:       reqID,
		Preset:          plan.Preset,
		ResolvedPresets: plan.ResolvedPresets,
		Items:           finalItems,
		Warnings:        warnings,
		Stats: RunStats{
			StepCount:     len(plan.Steps),
			ExecutedSteps: executedSteps,
			SkippedSteps:  skippedSteps,
			ItemCount:     len(finalItems),
			WarningCount:  len(warnings),
			TotalChars:    totalChars,
			DurationMs:    time.Since(started).Milliseconds(),
			MaxChars:      maxChars,
			Truncated:     truncated || skippedSteps > 0,
			DroppedItems:  dropped,
		},
	}, nil
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func applyCharBudget(items []DeliveredItem, maxChars int) ([]DeliveredItem, int, bool, int) {
	if maxChars <= 0 {
		total := 0
		for _, it := range items {
			total += utf8.RuneCountInString(it.Content)
		}
		return items, total, false, 0
	}

	out := make([]DeliveredItem, 0, len(items))
	remaining := maxChars
	total := 0
	truncated := false
	dropped := 0

	for i, it := range items {
		runes := []rune(it.Content)
		if len(runes) <= remaining {
			out = append(out, it)
			remaining -= len(runes)
			total += len(runes)
			continue
		}
		truncated = true
		if remaining > 0 {
			it.Content = string(runes[:remaining])
			it.Truncated = true
			out = append(out, it)
			total += remaining
			dropped = len(items) - i - 1
		} else {
			dropped = len(items) - i
		}
		break
	}
	return out, total, truncated, dropped
}

// ValidationReport summarizes offline validation for one or all presets.
type ValidationIssue struct {
	Preset  string `json:"preset"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func ValidatePresets(presets map[string]model.Preset, upstreams map[string]model.Upstream, names []string) []ValidationIssue {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	var issues []ValidationIssue
	for _, name := range sorted {
		_, err := ResolvePlan(presets, upstreams, name, ResolveOptions{ValidateOnly: true})
		if err != nil {
			appErr := exitcode.FromError(err)
			issues = append(issues, ValidationIssue{
				Preset:  name,
				Code:    appErr.Code,
				Message: appErr.Message,
			})
		}
	}
	return issues
}

func checkPlaceholdersMap(m map[string]any, declared map[string]model.VarSpec, provided map[string]string, preset, sourceID string) error {
	for _, v := range m {
		if err := checkPlaceholdersValue(v, declared, provided, preset, sourceID); err != nil {
			return err
		}
	}
	return nil
}

func checkPlaceholdersValue(v any, declared map[string]model.VarSpec, provided map[string]string, preset, sourceID string) error {
	switch tv := v.(type) {
	case string:
		return checkPlaceholdersString(tv, declared, provided, preset, sourceID)
	case map[string]any:
		return checkPlaceholdersMap(tv, declared, provided, preset, sourceID)
	case []any:
		for _, elem := range tv {
			if err := checkPlaceholdersValue(elem, declared, provided, preset, sourceID); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkPlaceholdersString(s string, declared map[string]model.VarSpec, provided map[string]string, preset, sourceID string) error {
	matches := placeholderPattern.FindAllStringSubmatch(s, -1)
	for _, m := range matches {
		name := strings.TrimSpace(m[1])
		if err := model.ValidateVarName(name); err != nil {
			return exitcode.Validation(fmt.Sprintf("预设 %q 来源 %q 含非法变量占位符 {{%s}}", preset, sourceID, m[1]))
		}
		_, inDeclared := declared[name]
		_, inProvided := provided[name]
		if !inDeclared && !inProvided {
			return exitcode.Validation(fmt.Sprintf("预设 %q 来源 %q 引用了未声明的变量 {{%s}}", preset, sourceID, name)).
				WithDetail("preset", preset).
				WithDetail("sourceId", sourceID).
				WithDetail("variable", name)
		}
	}
	return nil
}

func interpolateMapBestEffort(m map[string]any, vars map[string]string) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = interpolateValueBestEffort(v, vars)
	}
	return out
}

func interpolateValueBestEffort(v any, vars map[string]string) any {
	switch tv := v.(type) {
	case string:
		return interpolateStringBestEffort(tv, vars)
	case map[string]any:
		return interpolateMapBestEffort(tv, vars)
	case []any:
		out := make([]any, len(tv))
		for i, elem := range tv {
			out[i] = interpolateValueBestEffort(elem, vars)
		}
		return out
	default:
		return v
	}
}

func interpolateStringBestEffort(s string, vars map[string]string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	return placeholderPattern.ReplaceAllStringFunc(s, func(token string) string {
		sub := placeholderPattern.FindStringSubmatch(token)
		if len(sub) < 2 {
			return token
		}
		name := strings.TrimSpace(sub[1])
		if val, ok := vars[name]; ok {
			return val
		}
		return token
	})
}

func interpolateMap(m map[string]any, vars map[string]string, preset, sourceID string) (map[string]any, error) {
	if m == nil {
		return map[string]any{}, nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		rendered, err := interpolateValue(v, vars, preset, sourceID)
		if err != nil {
			return nil, err
		}
		out[k] = rendered
	}
	return out, nil
}

func interpolateValue(v any, vars map[string]string, preset, sourceID string) (any, error) {
	switch tv := v.(type) {
	case string:
		return interpolateString(tv, vars, preset, sourceID)
	case map[string]any:
		return interpolateMap(tv, vars, preset, sourceID)
	case []any:
		out := make([]any, len(tv))
		for i, elem := range tv {
			rendered, err := interpolateValue(elem, vars, preset, sourceID)
			if err != nil {
				return nil, err
			}
			out[i] = rendered
		}
		return out, nil
	default:
		return v, nil
	}
}

func interpolateString(s string, vars map[string]string, preset, sourceID string) (string, error) {
	if !strings.Contains(s, "{{") {
		return s, nil
	}
	var firstErr error
	result := placeholderPattern.ReplaceAllStringFunc(s, func(token string) string {
		if firstErr != nil {
			return token
		}
		sub := placeholderPattern.FindStringSubmatch(token)
		if len(sub) < 2 {
			return token
		}
		name := strings.TrimSpace(sub[1])
		if err := model.ValidateVarName(name); err != nil {
			firstErr = exitcode.Validation(fmt.Sprintf("预设 %q 来源 %q 含非法变量占位符 %s", preset, sourceID, token))
			return token
		}
		val, ok := vars[name]
		if !ok {
			firstErr = exitcode.Validation(fmt.Sprintf("预设 %q 来源 %q 的变量 %q 未赋值", preset, sourceID, name)).
				WithDetail("preset", preset).
				WithDetail("sourceId", sourceID).
				WithDetail("missingVar", name)
			return token
		}
		return val
	})
	if firstErr != nil {
		return "", firstErr
	}
	return result, nil
}
