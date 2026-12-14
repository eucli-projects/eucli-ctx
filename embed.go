package euclictx

import (
	"embed"
	"encoding/json"
	"strings"
)

//go:embed version.json
var versionJSON []byte

//go:embed docs/*.md
var DocsFS embed.FS

type versionManifest struct {
	Version string `json:"version"`
}

// Version returns the single-source-of-truth semantic version from version.json.
func Version() string {
	var m versionManifest
	if err := json.Unmarshal(versionJSON, &m); err != nil {
		return "0.0.0-invalid"
	}
	v := strings.TrimSpace(m.Version)
	if v == "" {
		return "0.0.0-invalid"
	}
	return v
}
