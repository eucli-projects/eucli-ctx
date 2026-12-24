package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eucli-ctx-devtools/internal/toolutil"
)

func TestCheckVersionAndManifest(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"0.1.0"}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# ok\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "eucli-cli.json"), []byte(`{
		"id": "eucli-ctx",
		"versionSource": "version.json",
		"package": { "windowsExecutable": "ectx.exe", "linuxExecutable": "ectx", "include": ["README.md"] }
	}`), 0o644)

	if err := checkVersionAndManifest(dir, "eucli-ctx", "ectx.exe", "ectx"); err != nil {
		t.Fatalf("expected valid manifest, got %v", err)
	}

	// Reject non-semver version.
	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"0.1"}`), 0o644)
	if err := checkVersionAndManifest(dir, "eucli-ctx", "ectx.exe", "ectx"); err == nil {
		t.Fatal("expected invalid semver error")
	}

	// Reject missing include file.
	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"0.1.0"}`), 0o644)
	_ = os.Remove(filepath.Join(dir, "README.md"))
	if err := checkVersionAndManifest(dir, "eucli-ctx", "ectx.exe", "ectx"); err == nil {
		t.Fatal("expected missing include error")
	}

	// Reject missing linuxExecutable.
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# ok\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "eucli-cli.json"), []byte(`{
		"id": "eucli-ctx",
		"versionSource": "version.json",
		"package": { "windowsExecutable": "ectx.exe", "include": ["README.md"] }
	}`), 0o644)
	if err := checkVersionAndManifest(dir, "eucli-ctx", "ectx.exe", "ectx"); err == nil {
		t.Fatal("expected missing linuxExecutable error")
	}
}

func TestCheckEDMBlocksTwoHopAndDeadLink(t *testing.T) {
	edmBin, err := toolutil.ResolveBinary("", "EDM_BIN", "edm")
	if err != nil {
		t.Fatalf("edm not available for mandatory negative counter-proof: %v", err)
	}
	sandbox := t.TempDir()
	_ = os.WriteFile(filepath.Join(sandbox, "README.md"), []byte("# Root\n\n- [Docs](docs/README.md)\n- [Missing](missing.md)\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(sandbox, "docs"), 0o750)
	_ = os.WriteFile(filepath.Join(sandbox, "docs", "README.md"), []byte("# Docs\n\n- [Deep](deep.md)\n"), 0o600)
	_ = os.WriteFile(filepath.Join(sandbox, "docs", "deep.md"), []byte("# Deep\n"), 0o600)

	err = checkEDM(edmBin, sandbox)
	if err == nil {
		t.Fatal("expected checkEDM to block two-hop doc chain and dead link")
	}
	for _, rule := range []string{"depth-exceeded", "dead-link"} {
		if !strings.Contains(err.Error(), rule) {
			t.Fatalf("expected error to mention %q, got:\n%v", rule, err)
		}
	}
}
