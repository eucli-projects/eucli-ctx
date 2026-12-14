package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/protocol"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestResolvePlanDiamondDedupCycleAndVars(t *testing.T) {
	upstreams := map[string]model.Upstream{
		"kb": {ID: "kb", Kind: model.UpstreamKindHTTP, Endpoint: "http://127.0.0.1:9999"},
	}
	presets := map[string]model.Preset{
		"base": {
			Name: "base",
			Vars: map[string]model.VarSpec{
				"repo": {Required: false, Default: strPtr("default-repo")},
			},
			Sources: []model.SourceSpec{
				{ID: "b1", Upstream: "kb", Params: map[string]any{"repo": "{{repo}}"}},
			},
		},
		"left": {
			Name:     "left",
			Includes: []string{"base"},
			Sources: []model.SourceSpec{
				{ID: "l1", Upstream: "kb", Params: map[string]any{"tag": "left"}},
			},
		},
		"right": {
			Name:     "right",
			Includes: []string{"base"},
			Vars: map[string]model.VarSpec{
				"topic": {Required: true},
			},
			Sources: []model.SourceSpec{
				{ID: "r1", Upstream: "kb", Params: map[string]any{"topic": "{{topic}}"}},
			},
		},
		"top": {
			Name:     "top",
			Includes: []string{"left", "right"},
			Sources: []model.SourceSpec{
				{ID: "t1", Upstream: "kb", Params: map[string]any{"final": true}},
			},
		},
		"cycA": {Name: "cycA", Includes: []string{"cycB"}},
		"cycB": {Name: "cycB", Includes: []string{"cycA"}},
		"typo": {
			Name: "typo",
			Sources: []model.SourceSpec{
				{ID: "x1", Upstream: "kb", Params: map[string]any{"k": "{{unknown_var}}"}},
			},
		},
	}

	// Missing required var fails on run resolution.
	_, err := ResolvePlan(presets, upstreams, "top", ResolveOptions{})
	if exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected missing required var error, got %v", err)
	}

	// Providing required var produces deduplicated deterministic order: base -> left -> right -> top.
	plan, err := ResolvePlan(presets, upstreams, "top", ResolveOptions{
		ProvidedVars: map[string]string{"topic": "testing", "repo": "custom-repo"},
	})
	if err != nil {
		t.Fatalf("resolve top failed: %v", err)
	}
	wantPresets := "base,left,right,top"
	if got := strings.Join(plan.ResolvedPresets, ","); got != wantPresets {
		t.Fatalf("unexpected resolved order: got %q want %q", got, wantPresets)
	}
	if len(plan.Steps) != 4 {
		t.Fatalf("expected 4 steps after diamond dedup, got %d", len(plan.Steps))
	}
	if plan.Steps[0].Params["repo"] != "custom-repo" {
		t.Fatalf("expected interpolated repo=custom-repo, got %v", plan.Steps[0].Params["repo"])
	}
	if plan.Steps[2].Params["topic"] != "testing" {
		t.Fatalf("expected interpolated topic=testing, got %v", plan.Steps[2].Params["topic"])
	}

	// Cycle detection fails cleanly.
	_, err = ResolvePlan(presets, upstreams, "cycA", ResolveOptions{ValidateOnly: true})
	if err == nil || !strings.Contains(err.Error(), "循环引用") {
		t.Fatalf("expected cycle error, got %v", err)
	}

	// Undeclared placeholder caught offline in ValidateOnly mode.
	_, err = ResolvePlan(presets, upstreams, "typo", ResolveOptions{ValidateOnly: true})
	if err == nil || !strings.Contains(err.Error(), "unknown_var") {
		t.Fatalf("expected undeclared variable error, got %v", err)
	}
}

func TestExecuteOptionalDegradeRequiredAbortAndUnicodeBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req model.FetchRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		key, _ := req.Params["key"].(string)
		switch key {
		case "fail":
			_ = json.NewEncoder(w).Encode(model.FetchResponse{
				ProtocolVersion: 1,
				OK:              false,
				Error:           &model.ProtocolError{Code: "DOWN", Message: "service unavailable"},
			})
		case "cn1":
			_ = json.NewEncoder(w).Encode(model.FetchResponse{
				ProtocolVersion: 1,
				OK:              true,
				Items:           []model.ContextItem{{ID: "i1", Title: "第一篇", Content: "甲乙丙丁戊"}},
			})
		case "cn2":
			_ = json.NewEncoder(w).Encode(model.FetchResponse{
				ProtocolVersion: 1,
				OK:              true,
				Items:           []model.ContextItem{{ID: "i2", Title: "第二篇", Content: "己庚辛壬癸"}},
			})
		}
	}))
	defer srv.Close()

	upstreams := map[string]model.Upstream{
		"kb": {ID: "kb", Kind: model.UpstreamKindHTTP, Endpoint: srv.URL},
	}
	presets := map[string]model.Preset{
		"opt-ok": {
			Name: "opt-ok",
			Sources: []model.SourceSpec{
				{ID: "s1", Upstream: "kb", Params: map[string]any{"key": "cn1"}},
				{ID: "s2", Upstream: "kb", Params: map[string]any{"key": "fail"}, Optional: true},
				{ID: "s3", Upstream: "kb", Params: map[string]any{"key": "cn2"}},
			},
		},
		"req-fail": {
			Name: "req-fail",
			Sources: []model.SourceSpec{
				{ID: "s1", Upstream: "kb", Params: map[string]any{"key": "cn1"}},
				{ID: "s2", Upstream: "kb", Params: map[string]any{"key": "fail"}, Optional: false},
			},
		},
	}

	client := protocol.NewClient(model.DefaultConfig())

	// Required source failure aborts whole execution.
	planFail, err := ResolvePlan(presets, upstreams, "req-fail", ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(context.Background(), planFail, client, RunOptions{}); exitcode.FromError(err).ExitCode != exitcode.UpstreamFailed {
		t.Fatalf("expected required source failure exit 4, got %v", err)
	}

	// Optional source degrades with warning + rune-safe maxChars truncation (7 runes -> 5 from cn1 + 2 from cn2).
	planOpt, err := ResolvePlan(presets, upstreams, "opt-ok", ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Execute(context.Background(), planOpt, client, RunOptions{MaxChars: intPtr(7)})
	if err != nil {
		t.Fatalf("optional degrade execution failed: %v", err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(res.Items))
	}
	if res.Items[0].Content != "甲乙丙丁戊" || res.Items[1].Content != "己庚" || !res.Items[1].Truncated {
		t.Fatalf("unexpected rune truncation result: %+v", res.Items)
	}
	if !res.Stats.Truncated || res.Stats.TotalChars != 7 {
		t.Fatalf("unexpected stats: %+v", res.Stats)
	}
	if len(res.Warnings) != 2 {
		t.Fatalf("expected 2 warnings (optional degrade + truncation), got %+v", res.Warnings)
	}
}
