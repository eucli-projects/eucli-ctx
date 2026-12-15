package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2EHardeningOptimisticLockMaskingInUseAndBadDataDir(t *testing.T) {
	bin := buildTestBinary(t)
	helper := buildMiniHelper(t)
	dataDir := filepath.Join(t.TempDir(), "ectx-data")

	// 1. Invalid --data-dir pointing to regular file fails fast with exit 3 (zero fallback).
	fileAsDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, code := runCLI(t, bin, fileAsDir, "", "preset", "list")
	if code != 3 {
		t.Fatalf("expected exit 3 when --data-dir is a file, got %d", code)
	}

	// 2. Command preset with sensitive env var: masked in show & never leaked in search.
	_, stderr, code := runCLI(t, bin, dataDir, "",
		"preset", "set", "secret-cmd", "--kind", "command",
		"--command", helper, "--arg", "ok",
		"--env", "API_TOKEN=top-secret-token-777",
		"--env", "APP_ENV=prod",
	)
	if code != 0 {
		t.Fatalf("set secret-cmd failed: %s", stderr)
	}
	out, _, code := runCLI(t, bin, dataDir, "", "preset", "show", "secret-cmd", "--json")
	if code != 0 || strings.Contains(out, "top-secret-token-777") || !strings.Contains(out, "***REDACTED***") {
		t.Fatalf("sensitive env not properly masked in show: %s", out)
	}
	out, _, code = runCLI(t, bin, dataDir, "", "search", "top-secret-token-777", "--json")
	if code != 0 || !strings.Contains(out, `"count": 0`) {
		t.Fatalf("sensitive env leaked in search: %s", out)
	}

	// 3. Patch preset + optimistic version conflict (exit 6).
	_, stderr, code = runCLI(t, bin, dataDir, "",
		"preset", "patch", "secret-cmd", "--desc", "updated desc", "--add-tag", "ops", "--expected-version", "1",
	)
	if code != 0 {
		t.Fatalf("patch with matching version failed: %s", stderr)
	}
	_, _, code = runCLI(t, bin, dataDir, "",
		"preset", "patch", "secret-cmd", "--desc", "stale", "--expected-version", "1",
	)
	if code != 6 {
		t.Fatalf("expected exit 6 VERSION_CONFLICT on stale version, got %d", code)
	}

	// 4. Referential integrity: remove blocked with PRESET_IN_USE (exit 6) unless --force.
	_, stderr, code = runCLI(t, bin, dataDir, "",
		"preset", "set", "wrapper", "--kind", "text", "--content", "wrap {{secret-cmd}}",
	)
	if code != 0 {
		t.Fatalf("set wrapper failed: %s", stderr)
	}
	out, _, code = runCLI(t, bin, dataDir, "", "preset", "remove", "secret-cmd", "--json")
	if code != 6 || !strings.Contains(out, "PRESET_IN_USE") || !strings.Contains(out, "wrapper") {
		t.Fatalf("expected exit 6 PRESET_IN_USE listing wrapper, got code=%d out=%s", code, out)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "remove", "secret-cmd", "--force")
	if code != 0 {
		t.Fatalf("forced remove failed: %s", stderr)
	}

	// 5. After forced remove, running wrapper fails fast on DANGLING_REFERENCE (exit 5).
	out, _, code = runCLI(t, bin, dataDir, "", "get", "wrapper", "--json")
	if code != 5 || !strings.Contains(out, "DANGLING_REFERENCE") {
		t.Fatalf("expected exit 5 DANGLING_REFERENCE, got code=%d out=%s", code, out)
	}

	// 6. Unknown JSON field in --spec-file rejected (exit 2).
	_, _, code = runCLI(t, bin, dataDir, `{"kind":"text","content":"hi","unknownField":123}`, "preset", "set", "bad-json", "--spec-file", "-")
	if code != 2 {
		t.Fatalf("expected exit 2 on unknown JSON field, got %d", code)
	}

	// 7. Non-zero external command fails fast with exit 4 (COMMAND_FAILED).
	_, _, code = runCLI(t, bin, dataDir, "", "preset", "set", "fail-cmd", "--kind", "command", "--command", helper, "--arg", "fail")
	if code != 0 {
		t.Fatalf("set fail-cmd failed")
	}
	out, _, code = runCLI(t, bin, dataDir, "", "get", "fail-cmd", "--json")
	if code != 4 || !strings.Contains(out, "COMMAND_FAILED") {
		t.Fatalf("expected exit 4 COMMAND_FAILED, got code=%d out=%s", code, out)
	}
}
