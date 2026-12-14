package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eucli-ctx-devtools/internal/toolutil"
)

// TestNegativeCounterProofWithRepoConfig verifies using real gitleaks and the repository's
// actual .gitleaks.toml that a runtime-synthesized high-confidence trap secret is caught
// with a non-zero exit code, hits the expected rule, and is redacted in both output and report.
func TestNegativeCounterProofWithRepoConfig(t *testing.T) {
	bin, err := toolutil.ResolveBinary("", "GITLEAKS_BIN", "gitleaks")
	if err != nil {
		t.Fatalf("gitleaks not available for mandatory negative counter-proof: %v", err)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(repoRoot, ".gitleaks.toml")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("missing repo .gitleaks.toml at %s: %v", cfgPath, err)
	}

	// Synthesize trap credential strictly at runtime via concatenation so no literal secret exists in source.
	trapSecret := "ghp_" + strings.Repeat("aB3dE6fG9h", 3) + "K1mN2p"
	sandbox := t.TempDir()
	trapFile := filepath.Join(sandbox, "trap-sample.txt")
	if err := os.WriteFile(trapFile, []byte("token = \""+trapSecret+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(t.TempDir(), "report.json")

	args := append(buildModeArgs("dir", sandbox, cfgPath), "--report-format", "json", "--report-path", reportPath)
	stdout, stderr, code, err := toolutil.RunCmd(sandbox, nil, bin, args...)
	if err != nil {
		t.Fatalf("failed executing gitleaks: %v", err)
	}
	if code == 0 {
		t.Fatalf("counter-proof FAILED: gitleaks returned exit 0 on synthesized trap credential")
	}
	combined := stdout + "\n" + stderr
	if strings.Contains(combined, trapSecret) {
		t.Fatalf("redaction FAILED: raw trap secret leaked into console output:\n%s", combined)
	}

	reportRaw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("expected gitleaks json report at %s: %v", reportPath, err)
	}
	if strings.Contains(string(reportRaw), trapSecret) {
		t.Fatalf("redaction FAILED: raw trap secret leaked into json report:\n%s", string(reportRaw))
	}
	var findings []struct {
		RuleID string `json:"RuleID"`
		Secret string `json:"Secret"`
	}
	if err := json.Unmarshal(reportRaw, &findings); err != nil {
		t.Fatalf("invalid json report: %v\n%s", err, string(reportRaw))
	}
	if len(findings) == 0 || !strings.Contains(strings.ToLower(findings[0].RuleID), "github-pat") {
		t.Fatalf("expected github-pat rule hit in report, got: %+v", findings)
	}
}
