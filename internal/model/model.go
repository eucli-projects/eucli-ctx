package model

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const (
	SchemaVersion    = 2
	DataDirEnvVar    = "ECTX_DATA_DIR"
	DataDirSubfolder = "ectx-data"

	DefaultTimeoutMs      = 30000
	DefaultMaxOutputBytes = 10 * 1024 * 1024 // 10 MiB
	DefaultMaxTotalChars  = 0                // 0 = unlimited
	DefaultMaxNestDepth   = 0                // 0 = unlimited (cycles always forbidden)

	KindText    PresetKind = "text"
	KindCommand PresetKind = "command"
)

// PresetKind identifies the two primitive preset types.
type PresetKind string

// IDPattern enforces flat, safe, portable preset identifiers.
var IDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

var sensitiveKeyHints = []string{
	"TOKEN", "SECRET", "PASSWORD", "PASSWD", "APIKEY", "API_KEY", "AUTH", "CREDENTIAL", "PRIVATE", "KEY",
}

// Config holds portable global runtime defaults under <data-dir>/config.json.
type Config struct {
	SchemaVersion    int `json:"schemaVersion"`
	DefaultTimeoutMs int `json:"defaultTimeoutMs"`
	MaxOutputBytes   int `json:"maxOutputBytes"`
	MaxTotalChars    int `json:"maxTotalChars"`
	MaxNestingDepth  int `json:"maxNestingDepth"`
}

// DefaultConfig returns clean default portable configuration.
func DefaultConfig() Config {
	return Config{
		SchemaVersion:    SchemaVersion,
		DefaultTimeoutMs: DefaultTimeoutMs,
		MaxOutputBytes:   DefaultMaxOutputBytes,
		MaxTotalChars:    DefaultMaxTotalChars,
		MaxNestingDepth:  DefaultMaxNestDepth,
	}
}

// Validate checks configuration bounds.
func (c Config) Validate() error {
	if c.DefaultTimeoutMs <= 0 {
		return fmt.Errorf("defaultTimeoutMs 必须大于 0（当前 %d）", c.DefaultTimeoutMs)
	}
	if c.MaxOutputBytes <= 0 {
		return fmt.Errorf("maxOutputBytes 必须大于 0（当前 %d）", c.MaxOutputBytes)
	}
	if c.MaxTotalChars < 0 {
		return fmt.Errorf("maxTotalChars 不能为负数（当前 %d）", c.MaxTotalChars)
	}
	if c.MaxNestingDepth < 0 {
		return fmt.Errorf("maxNestingDepth 不能为负数（当前 %d）", c.MaxNestingDepth)
	}
	return nil
}

// Preset is the single unified core domain entity: either local "text" or external "command".
type Preset struct {
	SchemaVersion int        `json:"schemaVersion"`
	ID            string     `json:"id"`
	Kind          PresetKind `json:"kind"`
	Description   string     `json:"description,omitempty"`
	Tags          []string   `json:"tags,omitempty"`
	Version       uint64     `json:"version"`
	CreatedAt     string     `json:"createdAt"`
	UpdatedAt     string     `json:"updatedAt"`

	// Text preset fields (Kind == "text")
	Content string `json:"content,omitempty"`

	// Command preset fields (Kind == "command")
	Command             string            `json:"command,omitempty"`
	Args                []string          `json:"args,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
	WorkDir             string            `json:"workDir,omitempty"`
	TimeoutMs           int               `json:"timeoutMs,omitempty"`
	TrimTrailingNewline bool              `json:"trimTrailingNewline,omitempty"`
}

// Portal is the curated user-maintained top-level directory document.
type Portal struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       uint64 `json:"version"`
	Content       string `json:"content"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

// IndexEntry is a lightweight derived summary of one preset in index.json.
type IndexEntry struct {
	ID          string     `json:"id"`
	Kind        PresetKind `json:"kind"`
	Description string     `json:"description,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Version     uint64     `json:"version"`
	Refs        []string   `json:"refs,omitempty"`
	Command     string     `json:"command,omitempty"`
	UpdatedAt   string     `json:"updatedAt"`
}

// Index is the derived JSON index auto-synced on every write and rebuildable at any time.
type Index struct {
	SchemaVersion int                 `json:"schemaVersion"`
	GeneratedAt   string              `json:"generatedAt"`
	Entries       []IndexEntry        `json:"entries"`
	Callers       map[string][]string `json:"callers"`
}

// ValidateID checks whether a preset ID satisfies the strict naming rule.
func ValidateID(id string) error {
	if !IDPattern.MatchString(id) {
		return fmt.Errorf("非法预设 ID %q：仅允许字母/数字开头，包含字母、数字、点、下划线或连字符，长度 1..64", id)
	}
	return nil
}

// NormalizeTags deduplicates, trims, and sorts tags cleanly.
func NormalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// ValidateStructural validates a Preset's schema and kind-specific field boundaries.
func (p Preset) ValidateStructural() error {
	if err := ValidateID(p.ID); err != nil {
		return err
	}
	switch p.Kind {
	case KindText:
		if strings.TrimSpace(p.Command) != "" || len(p.Args) > 0 || len(p.Env) > 0 ||
			strings.TrimSpace(p.WorkDir) != "" || p.TimeoutMs != 0 || p.TrimTrailingNewline {
			return fmt.Errorf("文本型预设 %q 不允许设置外部命令字段（command/args/env/workDir/timeoutMs/trimTrailingNewline）", p.ID)
		}
	case KindCommand:
		if strings.TrimSpace(p.Command) == "" {
			return fmt.Errorf("程序型预设 %q 必须提供非空 command", p.ID)
		}
		if p.Content != "" {
			return fmt.Errorf("程序型预设 %q 不允许设置文本字段 content", p.ID)
		}
		if p.TimeoutMs < 0 {
			return fmt.Errorf("程序型预设 %q 的 timeoutMs 不能为负数（当前 %d）", p.ID, p.TimeoutMs)
		}
		for k := range p.Env {
			if strings.TrimSpace(k) == "" || strings.Contains(k, "=") {
				return fmt.Errorf("程序型预设 %q 包含非法环境变量名 %q", p.ID, k)
			}
		}
	default:
		return fmt.Errorf("预设 %q 的 kind %q 非法：仅支持 text 或 command", p.ID, p.Kind)
	}
	return nil
}

// IsSensitiveKey reports whether an environment key should be masked in display/search output.
func IsSensitiveKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, hint := range sensitiveKeyHints {
		if strings.Contains(upper, hint) {
			return true
		}
	}
	return false
}

// MaskedCopy returns a copy of Preset with sensitive env values masked for safe display.
func (p Preset) MaskedCopy() Preset {
	cp := p
	if len(p.Tags) > 0 {
		cp.Tags = append([]string(nil), p.Tags...)
	}
	if len(p.Args) > 0 {
		cp.Args = append([]string(nil), p.Args...)
	}
	if len(p.Env) > 0 {
		cp.Env = make(map[string]string, len(p.Env))
		for k, v := range p.Env {
			if IsSensitiveKey(k) {
				cp.Env[k] = "***REDACTED***"
			} else {
				cp.Env[k] = v
			}
		}
	}
	return cp
}
