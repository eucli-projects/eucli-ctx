package engine_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/runner"
	"eucli-ctx/internal/store"
)

type mockExecutor struct {
	calls   atomic.Int32
	outputs map[string]string
}

func (m *mockExecutor) Run(_ context.Context, preset model.Preset, _ runner.Options) (runner.Result, error) {
	m.calls.Add(1)
	out := m.outputs[preset.ID]
	return runner.Result{Stdout: out, ExitCode: 0, DurationMs: 1}, nil
}

func TestEngineNestedDiamondMemoizationAndLiteralCmdOutput(t *testing.T) {
	dir := t.TempDir()
	st := store.New(dir)

	// Command stdout deliberately contains {{nonexistent}} and {{root}} to verify zero re-parsing!
	mock := &mockExecutor{
		outputs: map[string]string{
			"cmd-shared": "RAW_OUT {{nonexistent}} {{root}}",
		},
	}

	mustSave := func(p model.Preset) {
		t.Helper()
		if _, err := st.SavePreset(p, store.WriteOptions{}); err != nil {
			t.Fatalf("SavePreset(%s) failed: %v", p.ID, err)
		}
	}

	mustSave(model.Preset{ID: "cmd-shared", Kind: model.KindCommand, Command: "mock"})
	mustSave(model.Preset{ID: "mid-b", Kind: model.KindText, Content: "[B:{{cmd-shared}}]"})
	mustSave(model.Preset{ID: "mid-c", Kind: model.KindText, Content: "[C:{{cmd-shared}}]"})
	mustSave(model.Preset{ID: "root", Kind: model.KindText, Content: `Escaped:\{{root}} | {{mid-b}} + {{mid-c}}`})

	eng := engine.New(st, mock)
	res, err := eng.Get(context.Background(), "root", engine.GetOptions{})
	if err != nil {
		t.Fatalf("engine.Get failed: %v", err)
	}
	want := "Escaped:{{root}} | [B:RAW_OUT {{nonexistent}} {{root}}] + [C:RAW_OUT {{nonexistent}} {{root}}]"
	if res.Content != want {
		t.Fatalf("content = %q, want %q", res.Content, want)
	}
	if mock.calls.Load() != 1 {
		t.Fatalf("diamond command executed %d times, want 1 (per-run memoization)", mock.calls.Load())
	}
}

func TestEngineCorruptedDiskCycleFailsFastBeforeAnyCommandRuns(t *testing.T) {
	dir := t.TempDir()
	st := store.New(dir)
	mock := &mockExecutor{outputs: map[string]string{"side-effect-cmd": "RAN"}}

	_, _ = st.SavePreset(model.Preset{ID: "side-effect-cmd", Kind: model.KindCommand, Command: "mock"}, store.WriteOptions{})
	_, _ = st.SavePreset(model.Preset{ID: "node-b", Kind: model.KindText, Content: "safe"}, store.WriteOptions{})
	_, _ = st.SavePreset(model.Preset{ID: "node-a", Kind: model.KindText, Content: "{{side-effect-cmd}}\n{{node-b}}"}, store.WriteOptions{})

	// Simulate manual on-disk tampering introducing a cycle: node-b -> node-a.
	corruptPath := filepath.Join(dir, "presets", "node-b.json")
	raw, err := os.ReadFile(corruptPath)
	if err != nil {
		t.Fatalf("read node-b.json failed: %v", err)
	}
	var p model.Preset
	_ = json.Unmarshal(raw, &p)
	p.Content = "{{node-a}}"
	tampered, _ := json.MarshalIndent(p, "", "  ")
	if err := os.WriteFile(corruptPath, tampered, 0o644); err != nil {
		t.Fatalf("tamper node-b.json failed: %v", err)
	}

	eng := engine.New(st, mock)
	_, err = eng.Get(context.Background(), "node-a", engine.GetOptions{})
	if err == nil {
		t.Fatalf("expected CYCLE_DETECTED on corrupted disk cycle")
	}
	if appErr := exitcode.FromError(err); appErr.Code != "CYCLE_DETECTED" || appErr.ExitCode != exitcode.Conflict {
		t.Fatalf("got code=%s exit=%d, want CYCLE_DETECTED exit=%d", appErr.Code, appErr.ExitCode, exitcode.Conflict)
	}
	if mock.calls.Load() != 0 {
		t.Fatalf("pre-flight MUST refuse to run any command on cycle, but executed %d commands", mock.calls.Load())
	}
}

func TestEngineDryRunAndMaxTotalChars(t *testing.T) {
	dir := t.TempDir()
	st := store.New(dir)
	mock := &mockExecutor{outputs: map[string]string{"cmd1": strings.Repeat("X", 200)}}

	_, _ = st.SavePreset(model.Preset{ID: "cmd1", Kind: model.KindCommand, Command: "mock"}, store.WriteOptions{})
	_, _ = st.SavePreset(model.Preset{ID: "top", Kind: model.KindText, Content: "Head {{cmd1}}"}, store.WriteOptions{})

	eng := engine.New(st, mock)
	planRes, err := eng.Get(context.Background(), "top", engine.GetOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	if !planRes.DryRun || mock.calls.Load() != 0 {
		t.Fatalf("DryRun executed commands or did not mark dryRun: %+v calls=%d", planRes, mock.calls.Load())
	}

	_, err = eng.Get(context.Background(), "top", engine.GetOptions{MaxTotalChars: 50})
	if err == nil || exitcode.FromError(err).Code != "OUTPUT_TOO_LARGE" {
		t.Fatalf("expected OUTPUT_TOO_LARGE, got %v", err)
	}
}
