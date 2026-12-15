package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratorDeterminismAppendResetAndOutGuard(t *testing.T) {
	// 1. OutDir guard rejects repo dir, empty path, and ECTX_DATA_DIR overlap.
	repoDir := t.TempDir()
	if _, err := generateData(generateOpts{outDir: "", preset: "minimal"}); err == nil {
		t.Fatal("expected empty --out rejected")
	}
	if _, err := generateData(generateOpts{outDir: filepath.Join(repoDir, "sub"), repoRoot: repoDir, preset: "minimal"}); err == nil {
		t.Fatal("expected inside-repo --out rejected")
	}
	protected := t.TempDir()
	t.Setenv("ECTX_DATA_DIR", protected)
	if _, err := generateData(generateOpts{outDir: protected, preset: "minimal"}); err == nil {
		t.Fatal("expected ECTX_DATA_DIR overlap rejected")
	}
	t.Setenv("ECTX_DATA_DIR", "")

	// 2. Determinism: same seed produces byte-for-byte identical index.json.
	outA := filepath.Join(t.TempDir(), "run-a")
	outB := filepath.Join(t.TempDir(), "run-b")
	if _, err := generateData(generateOpts{outDir: outA, preset: "stress", seed: 4242, count: 10}); err != nil {
		t.Fatalf("generate A failed: %v", err)
	}
	if _, err := generateData(generateOpts{outDir: outB, preset: "stress", seed: 4242, count: 10}); err != nil {
		t.Fatalf("generate B failed: %v", err)
	}
	rawA, err := os.ReadFile(filepath.Join(outA, "data-dir", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	rawB, err := os.ReadFile(filepath.Join(outB, "data-dir", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawA, rawB) {
		t.Fatalf("non-deterministic index.json output for identical seed")
	}

	// 3. Append adds non-colliding suffix batch.
	summary, err := generateData(generateOpts{outDir: outA, topics: []string{"nested-tree"}, seed: 4242, append: true})
	if err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if summary["presetCount"].(int) <= 12 {
		t.Fatalf("expected appended preset count > 12, got %v", summary["presetCount"])
	}

	// 4. Reset refuses unmarked directory, succeeds on marked directory.
	unmarked := t.TempDir()
	if _, err := generateData(generateOpts{outDir: unmarked, preset: "minimal", reset: true}); err == nil {
		t.Fatal("expected reset refusal on unmarked dir")
	}
	if _, err := generateData(generateOpts{outDir: outA, preset: "minimal", reset: true}); err != nil {
		t.Fatalf("reset on marked dir failed: %v", err)
	}
}
