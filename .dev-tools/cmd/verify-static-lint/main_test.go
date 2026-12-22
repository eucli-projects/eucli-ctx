package main

import (
	"os"
	"path/filepath"
	"testing"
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
