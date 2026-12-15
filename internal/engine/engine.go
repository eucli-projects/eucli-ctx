package engine

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/graph"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/placeholder"
	"eucli-ctx/internal/runner"
	"eucli-ctx/internal/store"
)

// Engine orchestrates strict pre-flight validation and DAG resolution for `ectx get`.
type Engine struct {
	Store    *store.Store
	Executor runner.Executor
}

// GetOptions overrides runtime boundaries for a single `get` invocation.
type GetOptions struct {
	DryRun        bool
	MaxTotalChars int
	MaxDepth      int
}

// CommandExecSummary records one external command preset execution during `get`.
type CommandExecSummary struct {
	PresetID   string `json:"presetId"`
	Command    string `json:"command"`
	DurationMs int64  `json:"durationMs"`
	Bytes      int    `json:"bytes"`
}

// GetResult is the structured output of resolving a root preset.
type GetResult struct {
	Preset           string               `json:"preset"`
	DryRun           bool                 `json:"dryRun"`
	Content          string               `json:"content,omitempty"`
	TotalChars       int                  `json:"totalChars"`
	ResolvedPresets  []string             `json:"resolvedPresets"`
	ExecutedCommands []CommandExecSummary `json:"executedCommands,omitempty"`
	Plan             *graph.PreFlightPlan `json:"plan,omitempty"`
	DurationMs       int64                `json:"durationMs"`
}

// New constructs a resolution Engine.
func New(st *store.Store, exec runner.Executor) *Engine {
	if exec == nil {
		exec = runner.NewOSExecutor()
	}
	return &Engine{Store: st, Executor: exec}
}

// Get validates the ENTIRE reachable subgraph BEFORE running a single command (Gate 2),
// then evaluates the validated DAG with per-run memoization.
// Command outputs are strictly literal and NEVER re-parsed for placeholders.
func (e *Engine) Get(ctx context.Context, rootID string, opts GetOptions) (*GetResult, error) {
	if err := model.ValidateID(rootID); err != nil {
		return nil, exitcode.InvalidArg(err.Error())
	}
	if opts.MaxTotalChars < 0 {
		return nil, exitcode.InvalidArg("--max-chars 不能为负数")
	}
	if opts.MaxDepth < 0 {
		return nil, exitcode.InvalidArg("--max-depth 不能为负数")
	}

	start := time.Now()
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	presets, err := e.Store.LoadAllPresets()
	if err != nil {
		return nil, err
	}

	// Gate 2: build graph from authoritative disk state and validate reachable DAG before execution.
	g, err := graph.Build(presets)
	if err != nil {
		return nil, err
	}
	maxDepth := cfg.MaxNestingDepth
	if opts.MaxDepth > 0 {
		maxDepth = opts.MaxDepth
	}
	plan, err := g.PreFlight(rootID, maxDepth)
	if err != nil {
		return nil, err
	}

	if opts.DryRun {
		return &GetResult{
			Preset:          rootID,
			DryRun:          true,
			ResolvedPresets: append([]string(nil), plan.Order...),
			Plan:            plan,
			DurationMs:      time.Since(start).Milliseconds(),
		}, nil
	}

	maxTotalChars := cfg.MaxTotalChars
	if opts.MaxTotalChars > 0 {
		maxTotalChars = opts.MaxTotalChars
	}

	memo := make(map[string]string, len(plan.Order))
	var executed []CommandExecSummary

	var eval func(id string) (string, error)
	eval = func(id string) (string, error) {
		if cached, ok := memo[id]; ok {
			return cached, nil
		}
		p := presets[id]
		switch p.Kind {
		case model.KindCommand:
			res, err := e.Executor.Run(ctx, p, runner.Options{
				TimeoutMs:      cfg.DefaultTimeoutMs,
				MaxOutputBytes: cfg.MaxOutputBytes,
			})
			if err != nil {
				return "", err
			}
			executed = append(executed, CommandExecSummary{
				PresetID:   p.ID,
				Command:    p.Command,
				DurationMs: res.DurationMs,
				Bytes:      len(res.Stdout),
			})
			// Security invariant: command output is literal text, NEVER re-parsed for placeholders.
			memo[id] = res.Stdout
			return res.Stdout, nil

		case model.KindText:
			parsed, err := placeholder.Parse(p.Content)
			if err != nil {
				return "", err
			}
			var sb strings.Builder
			for _, tok := range parsed.Tokens {
				if tok.Kind == placeholder.TokenLiteral {
					sb.WriteString(tok.Value)
					continue
				}
				childOut, err := eval(tok.Value)
				if err != nil {
					return "", err
				}
				sb.WriteString(childOut)
			}
			assembled := sb.String()
			memo[id] = assembled
			return assembled, nil

		default:
			return "", exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("未知预设类型 %q", p.Kind), nil)
		}
	}

	content, err := eval(rootID)
	if err != nil {
		return nil, err
	}

	totalChars := utf8.RuneCountInString(content)
	if maxTotalChars > 0 && totalChars > maxTotalChars {
		return nil, exitcode.CommandErr(
			"OUTPUT_TOO_LARGE",
			fmt.Sprintf("最终聚合输出 %d 字符超过上限 %d 字符", totalChars, maxTotalChars),
			nil,
		).WithDetail("totalChars", totalChars).WithDetail("maxTotalChars", maxTotalChars)
	}

	return &GetResult{
		Preset:           rootID,
		DryRun:           false,
		Content:          content,
		TotalChars:       totalChars,
		ResolvedPresets:  append([]string(nil), plan.Order...),
		ExecutedCommands: executed,
		Plan:             plan,
		DurationMs:       time.Since(start).Milliseconds(),
	}, nil
}
