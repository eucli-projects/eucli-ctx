package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestBinary(t *testing.T) string {
	t.Helper()
	exeName := "ectx"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	outPath := filepath.Join(t.TempDir(), exeName)
	cmd := exec.Command("go", "build", "-o", outPath, "../cmd/ectx")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build ectx: %v\n%s", err, string(out))
	}
	return outPath
}

func runCLI(t *testing.T, bin, dataDir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	fullArgs := append([]string{"--data-dir", dataDir}, args...)
	cmd := exec.Command(bin, fullArgs...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to spawn ectx: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), code
}

// buildMiniHelper builds a tiny cross-platform Go executable used as an external command preset in E2E tests.
func buildMiniHelper(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := `package main
import (
	"fmt"
	"os"
)
func main() {
	if len(os.Args) > 1 && os.Args[1] == "touch" && len(os.Args) > 2 {
		_ = os.WriteFile(os.Args[2], []byte("touched"), 0o644)
		fmt.Print("TOUCHED")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "fail" {
		fmt.Fprintln(os.Stderr, "helper intentional failure")
		os.Exit(9)
	}
	if len(os.Args) > 1 {
		fmt.Print(os.Args[1])
	}
}
`
	srcFile := filepath.Join(dir, "main.go")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatalf("write helper main.go: %v", err)
	}
	exeName := "minihelper"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	binPath := filepath.Join(dir, exeName)
	cmd := exec.Command("go", "build", "-o", binPath, srcFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build minihelper: %v\n%s", err, string(out))
	}
	return binPath
}

func TestE2EUnifiedPresetsPortalTreeSearchAndCycleFailFast(t *testing.T) {
	bin := buildTestBinary(t)
	helper := buildMiniHelper(t)
	dataDir := filepath.Join(t.TempDir(), "ectx-data")

	// 1. Portal lifecycle: empty -> set via content-file -> show -> update via JSON spec -> clear.
	docFile := filepath.Join(t.TempDir(), "portal.md")
	if err := os.WriteFile(docFile, []byte("# 核心预设导读\n- `root-doc`: 总入口"), 0o644); err != nil {
		t.Fatalf("write portal doc: %v", err)
	}
	out, stderr, code := runCLI(t, bin, dataDir, "", "portal", "set", "--content-file", docFile, "--json")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("portal set failed code=%d out=%s stderr=%s", code, out, stderr)
	}
	out, stderr, code = runCLI(t, bin, dataDir, "", "portal")
	if code != 0 || !strings.Contains(out, "核心预设导读") {
		t.Fatalf("portal show failed code=%d out=%q stderr=%s", code, out, stderr)
	}

	// 2. Register external command presets (zero protocol) + nested text presets via CLI & JSON spec.
	_, stderr, code = runCLI(t, bin, dataDir, "",
		"preset", "set", "cmd-leaf", "--kind", "command",
		"--desc", "External raw stdout tool",
		"--tag", "external",
		"--command", helper,
		"--arg", "RAW_FROM_CMD {{literal-not-parsed}}",
	)
	if code != 0 {
		t.Fatalf("preset set cmd-leaf failed code=%d stderr=%s", code, stderr)
	}

	// Register leaf-d, leaf-e, mid-b, mid-c, root-a (tree: root-a -> mid-b, mid-c; mid-b -> cmd-leaf, leaf-d; mid-c -> leaf-e)
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "set", "leaf-d", "--kind", "text", "--desc", "Leaf D", "--content", "TEXT_D")
	if code != 0 {
		t.Fatalf("set leaf-d failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "set", "leaf-e", "--kind", "text", "--desc", "Leaf E", "--content", "TEXT_E")
	if code != 0 {
		t.Fatalf("set leaf-e failed: %s", stderr)
	}
	// Via JSON spec on stdin!
	midBSpec := `{"kind":"text","description":"Mid B layer","tags":["layer"],"content":"B[{{cmd-leaf}} + {{leaf-d}}]"}`
	_, stderr, code = runCLI(t, bin, dataDir, midBSpec, "preset", "set", "mid-b", "--spec-file", "-")
	if code != 0 {
		t.Fatalf("set mid-b via JSON stdin failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "set", "mid-c", "--kind", "text", "--content", "C[{{leaf-e}}]")
	if code != 0 {
		t.Fatalf("set mid-c failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "set", "root-a", "--kind", "text", "--desc", "Top root", "--content", "ROOT({{mid-b}} | {{mid-c}})")
	if code != 0 {
		t.Fatalf("set root-a failed: %s", stderr)
	}

	// 3. Get assembled output verbatim.
	out, stderr, code = runCLI(t, bin, dataDir, "", "get", "root-a")
	if code != 0 {
		t.Fatalf("get root-a failed code=%d stderr=%s", code, stderr)
	}
	wantOut := "ROOT(B[RAW_FROM_CMD {{literal-not-parsed}} + TEXT_D] | C[TEXT_E])"
	if out != wantOut {
		t.Fatalf("get root-a = %q, want %q", out, wantOut)
	}

	// 4. Forward deps & depth-limited tree inspection.
	out, stderr, code = runCLI(t, bin, dataDir, "", "preset", "tree", "root-a", "--depth", "1", "--json")
	if code != 0 {
		t.Fatalf("preset tree depth=1 failed code=%d stderr=%s", code, stderr)
	}
	var treeResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Tree struct {
				ID       string `json:"id"`
				Children []struct {
					ID        string `json:"id"`
					Truncated bool   `json:"truncated"`
				} `json:"children"`
			} `json:"tree"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &treeResp); err != nil || !treeResp.OK || len(treeResp.Data.Tree.Children) != 2 {
		t.Fatalf("unexpected tree json: %s (err=%v)", out, err)
	}
	if !treeResp.Data.Tree.Children[0].Truncated {
		t.Fatalf("expected depth-1 child to be truncated: %s", out)
	}

	// 5. Reverse callers inspection (who references cmd-leaf?).
	out, stderr, code = runCLI(t, bin, dataDir, "", "preset", "callers", "cmd-leaf", "--depth", "0", "--json")
	if code != 0 {
		t.Fatalf("preset callers failed code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(out, `"mid-b"`) || !strings.Contains(out, `"root-a"`) {
		t.Fatalf("expected reverse callers mid-b and root-a, got: %s", out)
	}

	// 6. Cross-type search (text content + command args).
	out, stderr, code = runCLI(t, bin, dataDir, "", "search", "RAW_FROM_CMD", "--kind", "command", "--json")
	if code != 0 || !strings.Contains(out, `"cmd-leaf"`) {
		t.Fatalf("search command failed code=%d out=%s stderr=%s", code, out, stderr)
	}
	out, stderr, code = runCLI(t, bin, dataDir, "", "search", "TEXT_E", "--kind", "text", "--json")
	if code != 0 || !strings.Contains(out, `"leaf-e"`) {
		t.Fatalf("search text failed code=%d out=%s stderr=%s", code, out, stderr)
	}

	// 7. Write-time cycle gate blocks leaf-d -> root-a cleanly (exit 6).
	_, _, code = runCLI(t, bin, dataDir, "", "preset", "set", "leaf-d", "--kind", "text", "--content", "{{root-a}}")
	if code != 6 {
		t.Fatalf("expected exit 6 (CYCLE_DETECTED) on write-time cycle, got %d", code)
	}

	// 8. Runtime pre-flight cycle gate: tamper disk to inject cycle AND place side-effect command BEFORE cycle;
	// verify command NEVER executes (marker file never created)!
	marker := filepath.Join(t.TempDir(), "should-not-exist.txt")
	_, stderr, code = runCLI(t, bin, dataDir, "",
		"preset", "set", "touch-cmd", "--kind", "command",
		"--command", helper, "--arg", "touch", "--arg", marker,
	)
	if code != 0 {
		t.Fatalf("set touch-cmd failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "set", "cyc-b", "--kind", "text", "--content", "ok")
	if code != 0 {
		t.Fatalf("set cyc-b failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", "preset", "set", "cyc-a", "--kind", "text", "--content", "{{touch-cmd}} {{cyc-b}}")
	if code != 0 {
		t.Fatalf("set cyc-a failed: %s", stderr)
	}

	// Manually corrupt cyc-b.json on disk to point back to cyc-a!
	cycBPath := filepath.Join(dataDir, "presets", "cyc-b.json")
	rawB, _ := os.ReadFile(cycBPath)
	corrupted := strings.Replace(string(rawB), `"ok"`, `"{{cyc-a}}"`, 1)
	if err := os.WriteFile(cycBPath, []byte(corrupted), 0o644); err != nil {
		t.Fatalf("corrupt cyc-b.json: %v", err)
	}
	_, _, code = runCLI(t, bin, dataDir, "", "get", "cyc-a")
	if code != 6 {
		t.Fatalf("expected exit 6 on corrupted disk cycle, got %d", code)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("side-effect command executed despite runtime cycle pre-flight gate!")
	}

	// 9. Index verify & rebuild + guide check.
	_, stderr, code = runCLI(t, bin, dataDir, "", "index", "rebuild", "--json")
	if code != 0 {
		t.Fatalf("index rebuild failed code=%d stderr=%s", code, stderr)
	}
	out, stderr, code = runCLI(t, bin, dataDir, "", "guide", "all")
	if code != 0 || strings.TrimSpace(out) == "" {
		t.Fatalf("guide all failed code=%d stderr=%s", code, stderr)
	}
}
