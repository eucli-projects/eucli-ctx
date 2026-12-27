package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eucli-ctx-devtools/common/testdatagen"
	"eucli-ctx-devtools/common/toolutil"
)

func TestCLIListGenerateAppendResetCleanAndGuards(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit=%d stderr=%s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"list", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("list --json exit=%d stderr=%s", code, errBuf.String())
	}
	for _, topic := range []string{"base-minimal", "nested-tree", "bulk-random", "edge-cycle", "corrupt-state"} {
		if !strings.Contains(out.String(), topic) {
			t.Fatalf("list --json missing business topic %q:\n%s", topic, out.String())
		}
	}

	// 1. OutDir guard rejects empty path, inside-repo path, and ECTX_DATA_DIR overlap.
	repoDir := t.TempDir()
	for _, badArgs := range [][]string{
		{"generate", "--preset", "minimal", "--repo-root", repoDir},
		{"generate", "--out", filepath.Join(repoDir, "sub"), "--repo-root", repoDir, "--preset", "minimal"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(badArgs, &out, &errBuf); code == 0 {
			t.Fatalf("expected guard failure for %v, got exit 0", badArgs)
		}
	}
	protected := t.TempDir()
	t.Setenv("ECTX_DATA_DIR", protected)
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"generate", "--out", protected, "--repo-root", repoDir, "--preset", "minimal"}, &out, &errBuf); code == 0 {
		t.Fatal("expected ECTX_DATA_DIR overlap rejected")
	}
	t.Setenv("ECTX_DATA_DIR", "")

	// 2. Determinism: same seed produces byte-for-byte identical directory fingerprints.
	outA := filepath.Join(t.TempDir(), "run-a")
	outB := filepath.Join(t.TempDir(), "run-b")
	for _, dir := range []string{outA, outB} {
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"generate", "--out", dir, "--repo-root", repoDir, "--preset", "stress", "--seed", "4242", "--count", "10"}, &out, &errBuf); code != 0 {
			t.Fatalf("generate %s failed: code=%d stderr=%s", dir, code, errBuf.String())
		}
	}
	fpA, err := toolutil.DirFingerprint(outA)
	if err != nil {
		t.Fatal(err)
	}
	fpB, err := toolutil.DirFingerprint(outB)
	if err != nil {
		t.Fatal(err)
	}
	if diffs := toolutil.DiffFingerprints(fpA, fpB); len(diffs) > 0 {
		t.Fatalf("non-deterministic output for identical seed: %v", diffs)
	}

	// 3. Append adds non-colliding suffix batch while leaving prior preset files intact.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"generate", "--out", outA, "--repo-root", repoDir, "--topic", "nested-tree", "--seed", "4242", "--append", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("append failed: code=%d stderr=%s", code, errBuf.String())
	}
	var summary generateSummary
	if err := json.Unmarshal(out.Bytes(), &summary); err != nil {
		t.Fatalf("invalid summary JSON: %v\n%s", err, out.String())
	}
	if summary.PresetCount <= 12 {
		t.Fatalf("expected appended presetCount > 12, got %d", summary.PresetCount)
	}
	fpAfter, err := toolutil.DirFingerprint(outA)
	if err != nil {
		t.Fatal(err)
	}
	for rel, oldHash := range fpA {
		if rel == testdatagen.ManifestFileName || rel == "data-dir/index.json" {
			continue
		}
		if fpAfter[rel] != oldHash {
			t.Fatalf("--append mutated prior file %q", rel)
		}
	}

	// 4. Reset & clean refuse unmarked non-empty directory, succeed on marked directory.
	unmarked := t.TempDir()
	sentinel := filepath.Join(unmarked, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"generate", "--out", unmarked, "--repo-root", repoDir, "--preset", "minimal", "--reset"}, &out, &errBuf); code == 0 {
		t.Fatal("expected reset refusal on unmarked dir")
	}
	if code := run([]string{"clean", "--out", unmarked, "--repo-root", repoDir}, &out, &errBuf); code == 0 {
		t.Fatal("expected clean refusal on unmarked dir")
	}
	if raw, err := os.ReadFile(sentinel); err != nil || string(raw) != "untouched" {
		t.Fatal("unmarked dir sentinel modified")
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"generate", "--out", outA, "--repo-root", repoDir, "--preset", "minimal", "--reset"}, &out, &errBuf); code != 0 {
		t.Fatalf("reset on marked dir failed: code=%d stderr=%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"clean", "--out", outA, "--repo-root", repoDir}, &out, &errBuf); code != 0 {
		t.Fatalf("clean on marked dir failed: code=%d stderr=%s", code, errBuf.String())
	}
	if _, err := os.Stat(outA); !os.IsNotExist(err) {
		t.Fatalf("expected cleaned dir %s removed", outA)
	}
}
