package store_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/store"
)

func TestStoreCRUDCycleGateAndIndexSync(t *testing.T) {
	dir := t.TempDir()
	st := store.New(dir)

	// Save command preset leaf.
	cmdP, err := st.SavePreset(model.Preset{
		ID:          "git-status",
		Kind:        model.KindCommand,
		Description: "git status output",
		Tags:        []string{"git", "dev"},
		Command:     "git",
		Args:        []string{"status", "--short"},
	}, store.WriteOptions{})
	if err != nil {
		t.Fatalf("SavePreset cmd failed: %v", err)
	}
	if cmdP.Version != 1 {
		t.Fatalf("expected version 1, got %d", cmdP.Version)
	}

	// Save text preset referencing git-status.
	txtP, err := st.SavePreset(model.Preset{
		ID:          "dev-brief",
		Kind:        model.KindText,
		Description: "dev brief",
		Content:     "# Status\n{{git-status}}",
	}, store.WriteOptions{})
	if err != nil {
		t.Fatalf("SavePreset text failed: %v", err)
	}
	if txtP.Version != 1 {
		t.Fatalf("expected version 1, got %d", txtP.Version)
	}

	// Derived index.json must exist and contain both entries + reverse caller edge.
	idx, err := st.LoadIndex()
	if err != nil {
		t.Fatalf("LoadIndex failed: %v", err)
	}
	if len(idx.Entries) != 2 {
		t.Fatalf("expected 2 index entries, got %d", len(idx.Entries))
	}
	if !reflect.DeepEqual(idx.Callers["git-status"], []string{"dev-brief"}) {
		t.Fatalf("callers[git-status] = %v, want [dev-brief]", idx.Callers["git-status"])
	}
	vr, err := st.VerifyIndex()
	if err != nil || !vr.InSync {
		t.Fatalf("expected index in sync, got vr=%+v err=%v", vr, err)
	}

	// Gate 1: self-loop rejected at write time.
	_, err = st.SavePreset(model.Preset{
		ID:      "self-loop",
		Kind:    model.KindText,
		Content: "{{self-loop}}",
	}, store.WriteOptions{})
	if err == nil || exitcode.FromError(err).Code != "CYCLE_DETECTED" {
		t.Fatalf("expected CYCLE_DETECTED on self-loop, got %v", err)
	}

	// Gate 1: 2-cycle rejected without altering existing preset.
	_, err = st.SavePreset(model.Preset{
		ID:      "loop-b",
		Kind:    model.KindText,
		Content: "{{dev-brief}}",
	}, store.WriteOptions{})
	if err != nil {
		t.Fatalf("SavePreset loop-b failed: %v", err)
	}
	_, err = st.SavePreset(model.Preset{
		ID:      "dev-brief",
		Kind:    model.KindText,
		Content: "{{loop-b}}",
	}, store.WriteOptions{})
	if err == nil || exitcode.FromError(err).Code != "CYCLE_DETECTED" {
		t.Fatalf("expected CYCLE_DETECTED on 2-cycle, got %v", err)
	}
	still, err := st.GetPreset("dev-brief")
	if err != nil || still.Version != 1 || still.Content != "# Status\n{{git-status}}" {
		t.Fatalf("rejected cycle mutated disk state: %+v err=%v", still, err)
	}

	// Dangling reference rejected at write time.
	_, err = st.SavePreset(model.Preset{
		ID:      "dangling",
		Kind:    model.KindText,
		Content: "{{does-not-exist}}",
	}, store.WriteOptions{})
	if err == nil || exitcode.FromError(err).ExitCode != exitcode.NotFound {
		t.Fatalf("expected NotFound/DANGLING_REFERENCE, got %v", err)
	}

	// Referential integrity: cannot remove git-status without Force because dev-brief references it.
	_, err = st.RemovePreset("git-status", store.WriteOptions{})
	if err == nil || exitcode.FromError(err).Code != "PRESET_IN_USE" {
		t.Fatalf("expected PRESET_IN_USE, got %v", err)
	}
	if _, err := st.RemovePreset("git-status", store.WriteOptions{Force: true}); err != nil {
		t.Fatalf("forced remove failed: %v", err)
	}

	// Tamper index.json -> VerifyIndex detects drift -> RebuildIndex repairs it.
	if err := os.Remove(filepath.Join(dir, "index.json")); err != nil {
		t.Fatalf("remove index.json failed: %v", err)
	}
	vr2, err := st.VerifyIndex()
	if err != nil || vr2.InSync {
		t.Fatalf("expected index drift after deleting index.json, got %+v err=%v", vr2, err)
	}
	rebuilt, err := st.RebuildIndex()
	if err != nil || len(rebuilt.Entries) != 2 {
		t.Fatalf("RebuildIndex failed: %+v err=%v", rebuilt, err)
	}
}

func TestStoreOptimisticVersionDryRunAndPortal(t *testing.T) {
	dir := t.TempDir()
	st := store.New(dir)

	// Portal default empty.
	p0, err := st.LoadPortal()
	if err != nil || p0.Version != 0 || p0.Content != "" {
		t.Fatalf("unexpected default portal: %+v err=%v", p0, err)
	}

	// DryRun must not write portal.
	pDry, err := st.SavePortal("# Top Portal", store.WriteOptions{DryRun: true})
	if err != nil || pDry.Version != 1 {
		t.Fatalf("dry-run portal failed: %+v err=%v", pDry, err)
	}
	pCheck, _ := st.LoadPortal()
	if pCheck.Version != 0 {
		t.Fatalf("dry-run mutated portal on disk")
	}

	// Real write + optimistic conflict check.
	p1, err := st.SavePortal("# Top Portal\n- dev-brief", store.WriteOptions{})
	if err != nil || p1.Version != 1 {
		t.Fatalf("SavePortal failed: %+v err=%v", p1, err)
	}
	stale := uint64(0)
	if _, err := st.SavePortal("stale", store.WriteOptions{ExpectedVersion: &stale}); err == nil || exitcode.FromError(err).Code != "VERSION_CONFLICT" {
		t.Fatalf("expected VERSION_CONFLICT, got %v", err)
	}
	okVer := uint64(1)
	p2, err := st.ClearPortal(store.WriteOptions{ExpectedVersion: &okVer})
	if err != nil || p2.Version != 2 || p2.Content != "" {
		t.Fatalf("ClearPortal failed: %+v err=%v", p2, err)
	}
}
