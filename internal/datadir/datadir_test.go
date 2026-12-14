package datadir

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func TestResolvePrecedenceAndRejection(t *testing.T) {
	tmp := t.TempDir()
	envDir := filepath.Join(tmp, "from-env")
	flagDir := filepath.Join(tmp, "from-flag")
	regularFile := filepath.Join(tmp, "not-a-dir.txt")
	if err := os.WriteFile(regularFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(model.DataDirEnvVar, envDir)

	// Flag overrides env.
	res, err := Resolve(true, flagDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Source != SourceFlag || !res.IsOverride || res.Path != flagDir {
		t.Fatalf("unexpected resolved flag dir: %+v", res)
	}

	// Env overrides portable when flag not provided.
	res, err = Resolve(false, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Source != SourceEnv || !res.IsOverride || res.Path != envDir {
		t.Fatalf("unexpected resolved env dir: %+v", res)
	}

	// Empty explicit --data-dir fails with exit code 3 (never falls back).
	_, err = Resolve(true, "   ")
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for empty --data-dir, got: %v", err)
	}

	// Explicit --data-dir pointing to an existing regular file fails with exit code 3.
	_, err = Resolve(true, regularFile)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for file --data-dir, got: %v", err)
	}

	// Explicit ECTX_DATA_DIR pointing to an existing regular file fails with exit code 3.
	t.Setenv(model.DataDirEnvVar, regularFile)
	_, err = Resolve(false, "")
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for file env dir, got: %v", err)
	}
}

func TestWriteFileAtomicLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")

	if err := WriteFileAtomic(target, []byte(`{"v":1}`)); err != nil {
		t.Fatalf("first write failed: %v", err)
	}
	if err := WriteFileAtomic(target, []byte(`{"v":2}`)); err != nil {
		t.Fatalf("overwrite failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if string(got) != `{"v":2}` {
		t.Fatalf("unexpected content: %q", string(got))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("unexpected leftover files: %v", entries)
	}
}
