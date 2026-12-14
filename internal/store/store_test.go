package store

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-ctx/internal/datadir"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := datadir.Resolved{Path: t.TempDir(), Source: datadir.SourceFlag, IsOverride: true}
	return New(dir)
}

func TestConfigOptimisticLockDryRunAndCorruptJSON(t *testing.T) {
	st := newTestStore(t)

	cfg, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("load default config failed: %v", err)
	}
	if cfg.Version != 0 || cfg.FetchTimeoutMs != model.DefaultFetchTimeoutMs {
		t.Fatalf("unexpected default config: %+v", cfg)
	}

	// Dry-run does not touch disk.
	cfg.FetchTimeoutMs = 12000
	preview, err := st.SaveConfig(cfg, nil, true)
	if err != nil {
		t.Fatalf("dry-run save failed: %v", err)
	}
	if preview.Version != 1 {
		t.Fatalf("expected preview version 1, got %d", preview.Version)
	}
	if _, statErr := os.Stat(filepath.Join(st.Dir.Path, configFileName)); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run should not create config.json")
	}

	// Real save with matching expected version 0 succeeds.
	v0 := int64(0)
	saved, err := st.SaveConfig(cfg, &v0, false)
	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if saved.Version != 1 {
		t.Fatalf("expected version 1, got %d", saved.Version)
	}

	// Stale expected version 0 returns Conflict (exit 6).
	_, err = st.SaveConfig(cfg, &v0, false)
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.Conflict || appErr.Code != "VERSION_CONFLICT" {
		t.Fatalf("expected VERSION_CONFLICT, got %v", err)
	}

	// Corrupt config.json fails loudly with ConfigInvalid (exit 3).
	if err := os.WriteFile(filepath.Join(st.Dir.Path, configFileName), []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = st.LoadConfig()
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid on corrupt json, got %v", err)
	}
}

func TestReferentialIntegrityAndRedaction(t *testing.T) {
	st := newTestStore(t)

	u := model.Upstream{
		ID:       "kb",
		Kind:     model.UpstreamKindHTTP,
		Endpoint: "http://127.0.0.1:18420",
		Headers: map[string]string{
			"Authorization": "Bearer super-secret-value",
			"X-Client":      "ectx",
		},
	}
	savedU, created, err := st.SetUpstream(u, nil, false)
	if err != nil || !created || savedU.Version != 1 {
		t.Fatalf("set upstream failed: created=%v ver=%d err=%v", created, savedU.Version, err)
	}

	safe := savedU.RedactedCopy()
	if safe.Headers["Authorization"] != model.RedactedPlaceholder {
		t.Fatalf("expected Authorization redacted, got %q", safe.Headers["Authorization"])
	}
	if safe.Headers["X-Client"] != "ectx" {
		t.Fatalf("non-sensitive header should remain intact, got %q", safe.Headers["X-Client"])
	}

	basePreset := model.Preset{
		Name: "base-spec",
		Sources: []model.SourceSpec{
			{ID: "s1", Upstream: "kb", Params: map[string]any{"repo": "r1"}},
		},
	}
	if _, _, err := st.SetPreset(basePreset, nil, false); err != nil {
		t.Fatalf("set base preset failed: %v", err)
	}

	parentPreset := model.Preset{
		Name:     "dev-pack",
		Includes: []string{"base-spec"},
	}
	if _, _, err := st.SetPreset(parentPreset, nil, false); err != nil {
		t.Fatalf("set parent preset failed: %v", err)
	}

	// Removing upstream referenced by base-spec is blocked without --force.
	_, err = st.RemoveUpstream("kb", nil, false, false)
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.Conflict || appErr.Code != "PRESET_IN_USE" {
		t.Fatalf("expected PRESET_IN_USE removing upstream, got %v", err)
	}

	// Removing base-spec included by dev-pack is blocked without --force.
	_, err = st.RemovePreset("base-spec", nil, false, false)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.Conflict || appErr.Code != "PRESET_IN_USE" {
		t.Fatalf("expected PRESET_IN_USE removing preset, got %v", err)
	}

	// Forced removal succeeds.
	if _, err := st.RemovePreset("base-spec", nil, true, false); err != nil {
		t.Fatalf("forced remove preset failed: %v", err)
	}
	if _, err := st.RemoveUpstream("kb", nil, true, false); err != nil {
		t.Fatalf("forced remove upstream failed: %v", err)
	}
}
