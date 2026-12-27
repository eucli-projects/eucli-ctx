package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	euclictx "eucli-ctx"
	"eucli-ctx/internal/cli"
	"eucli-ctx/internal/exitcode"
)

var semverThreeSegRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func TestContractVersionAndReleaseManifestSync(t *testing.T) {
	ver := euclictx.Version()
	if !semverThreeSegRe.MatchString(ver) {
		t.Fatalf("version.json must hold a valid 3-segment semver, got %q", ver)
	}

	root := filepath.Join("..")
	rawManifest, err := os.ReadFile(filepath.Join(root, "eucli-cli.json"))
	if err != nil {
		t.Fatalf("read eucli-cli.json failed: %v", err)
	}
	var manifest struct {
		ID            string `json:"id"`
		VersionSource string `json:"versionSource"`
		Package       struct {
			WindowsExecutable string   `json:"windowsExecutable"`
			LinuxExecutable   string   `json:"linuxExecutable"`
			Include           []string `json:"include"`
		} `json:"package"`
	}
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		t.Fatalf("invalid eucli-cli.json: %v", err)
	}
	if manifest.ID != "eucli-ctx" {
		t.Fatalf("expected id=eucli-ctx, got %q", manifest.ID)
	}
	if manifest.VersionSource != "version.json" {
		t.Fatalf("expected versionSource=version.json, got %q", manifest.VersionSource)
	}
	if manifest.Package.WindowsExecutable != "ectx.exe" || manifest.Package.LinuxExecutable != "ectx" {
		t.Fatalf("unexpected executables in eucli-cli.json: %+v", manifest.Package)
	}
	for _, rel := range manifest.Package.Include {
		info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if statErr != nil || info.IsDir() {
			t.Fatalf("eucli-cli.json include doc %q does not exist: %v", rel, statErr)
		}
	}

	var outBuf, errBuf bytes.Buffer
	code := cli.Run([]string{"--version"}, strings.NewReader(""), &outBuf, &errBuf)
	if code != exitcode.OK || !strings.Contains(outBuf.String(), ver) {
		t.Fatalf("--version failed: code=%d out=%q err=%q", code, outBuf.String(), errBuf.String())
	}
}
