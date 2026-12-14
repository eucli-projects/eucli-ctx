package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"eucli-ctx/internal/exitcode"
)

const (
	ProtocolVersion = 1
	SchemaVersion   = 1

	DefaultConnectTimeoutMs  = 3000
	DefaultProbeTimeoutMs    = 5000
	DefaultFetchTimeoutMs    = 30000
	DefaultMaxResponseBytes  = 10 * 1024 * 1024
	DefaultMaxChars          = 0
	MaxStderrDiagnosticBytes = 4096

	DataDirSubfolder = "ectx-data"
	DataDirEnvVar    = "ECTX_DATA_DIR"

	UpstreamKindHTTP = "http"
	UpstreamKindExec = "exec"

	RedactedPlaceholder = "***REDACTED***"
)

var (
	identifierPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	varNamePattern    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$`)
)

// DecodeStrictJSON validates UTF-8, rejects top-level null, disallows unknown fields,
// and rejects trailing non-whitespace tokens.
func DecodeStrictJSON(raw []byte, dst any) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("输入包含非法 UTF-8 字节序列")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fmt.Errorf("JSON 内容为空")
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("JSON 顶层不能为 null")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("JSON 尾部存在多余数据")
	}
	return nil
}

// Config holds global CLI runtime settings persisted in config.json.
type Config struct {
	SchemaVersion    int    `json:"schemaVersion"`
	Version          int64  `json:"version"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
	ConnectTimeoutMs int    `json:"connectTimeoutMs"`
	ProbeTimeoutMs   int    `json:"probeTimeoutMs"`
	FetchTimeoutMs   int    `json:"fetchTimeoutMs"`
	MaxResponseBytes int64  `json:"maxResponseBytes"`
	DefaultMaxChars  int    `json:"defaultMaxChars"`
}

func DefaultConfig() Config {
	return Config{
		SchemaVersion:    SchemaVersion,
		Version:          0,
		ConnectTimeoutMs: DefaultConnectTimeoutMs,
		ProbeTimeoutMs:   DefaultProbeTimeoutMs,
		FetchTimeoutMs:   DefaultFetchTimeoutMs,
		MaxResponseBytes: DefaultMaxResponseBytes,
		DefaultMaxChars:  DefaultMaxChars,
	}
}

func (c Config) Validate() error {
	if c.SchemaVersion != 0 && c.SchemaVersion != SchemaVersion {
		return exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("不支持的配置 schemaVersion %d（期望 %d）", c.SchemaVersion, SchemaVersion), nil)
	}
	if c.ConnectTimeoutMs <= 0 {
		return exitcode.Validation("connectTimeoutMs 必须大于 0")
	}
	if c.ProbeTimeoutMs <= 0 {
		return exitcode.Validation("probeTimeoutMs 必须大于 0")
	}
	if c.FetchTimeoutMs <= 0 {
		return exitcode.Validation("fetchTimeoutMs 必须大于 0")
	}
	if c.MaxResponseBytes <= 0 {
		return exitcode.Validation("maxResponseBytes 必须大于 0")
	}
	if c.DefaultMaxChars < 0 {
		return exitcode.Validation("defaultMaxChars 不能为负数")
	}
	return nil
}

// Upstream describes an ECP v1 context provider.
type Upstream struct {
	ID               string            `json:"id"`
	Kind             string            `json:"kind"`
	Description      string            `json:"description,omitempty"`
	Endpoint         string            `json:"endpoint,omitempty"`
	Headers          map[string]string `json:"headers,omitempty"`
	Command          string            `json:"command,omitempty"`
	Args             []string          `json:"args,omitempty"`
	Env              map[string]string `json:"env,omitempty"`
	WorkDir          string            `json:"workDir,omitempty"`
	ConnectTimeoutMs int               `json:"connectTimeoutMs,omitempty"`
	ProbeTimeoutMs   int               `json:"probeTimeoutMs,omitempty"`
	FetchTimeoutMs   int               `json:"fetchTimeoutMs,omitempty"`
	Version          int64             `json:"version"`
	UpdatedAt        string            `json:"updatedAt,omitempty"`
}

func ValidateIdentifier(kind, id string) error {
	if !identifierPattern.MatchString(id) {
		return exitcode.Validation(fmt.Sprintf("%s 标识 %q 非法：仅允许字母、数字、点、下划线、短横线，且以字母或数字开头（1-64 字符）", kind, id))
	}
	return nil
}

func ValidateVarName(name string) error {
	if !varNamePattern.MatchString(name) {
		return exitcode.Validation(fmt.Sprintf("变量名 %q 非法：须以字母或下划线开头（1-64 字符）", name))
	}
	return nil
}

func (u Upstream) Validate() error {
	if err := ValidateIdentifier("上游", u.ID); err != nil {
		return err
	}
	if u.ConnectTimeoutMs < 0 || u.ProbeTimeoutMs < 0 || u.FetchTimeoutMs < 0 {
		return exitcode.Validation("上游超时配置不能为负数")
	}
	switch u.Kind {
	case UpstreamKindHTTP:
		if strings.TrimSpace(u.Endpoint) == "" {
			return exitcode.Validation("http 上游必须提供 endpoint")
		}
		parsed, err := url.Parse(u.Endpoint)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return exitcode.Validation(fmt.Sprintf("http 上游 endpoint %q 非法：必须为完整的 http:// 或 https:// 地址", SanitizeURL(u.Endpoint)))
		}
		if strings.TrimSpace(u.Command) != "" || len(u.Args) > 0 || len(u.Env) > 0 || strings.TrimSpace(u.WorkDir) != "" {
			return exitcode.Validation("http 上游不允许配置 exec 专属字段（command/args/env/workDir）")
		}
		for k, v := range u.Headers {
			if err := validateHeaderKV(k, v); err != nil {
				return err
			}
		}
	case UpstreamKindExec:
		if strings.TrimSpace(u.Command) == "" {
			return exitcode.Validation("exec 上游必须提供 command")
		}
		if strings.TrimSpace(u.Endpoint) != "" || len(u.Headers) > 0 {
			return exitcode.Validation("exec 上游不允许配置 http 专属字段（endpoint/headers）")
		}
		for k, v := range u.Env {
			if strings.TrimSpace(k) == "" || strings.ContainsRune(k, '=') || strings.ContainsRune(k, 0) {
				return exitcode.Validation(fmt.Sprintf("环境变量名 %q 非法", k))
			}
			if v == RedactedPlaceholder {
				return exitcode.Validation(fmt.Sprintf("环境变量 %q 不能填入脱敏占位符 %s（请传入真实值或使用 `upstream patch` 仅改其他字段）", k, RedactedPlaceholder))
			}
		}
	default:
		return exitcode.Validation(fmt.Sprintf("不支持的上游类型 %q：仅支持 http 或 exec", u.Kind))
	}
	return nil
}

func validateHeaderKV(k, v string) error {
	trimmedKey := strings.TrimSpace(k)
	if trimmedKey == "" {
		return exitcode.Validation("请求头名称不能为空")
	}
	if strings.ContainsAny(trimmedKey, " \t\r\n:") || containsControlChar(trimmedKey) {
		return exitcode.Validation(fmt.Sprintf("请求头名称 %q 包含非法字符", k))
	}
	if containsControlChar(v) {
		return exitcode.Validation(fmt.Sprintf("请求头 %q 的值包含控制字符或换行（CRLF）", k))
	}
	if v == RedactedPlaceholder {
		return exitcode.Validation(fmt.Sprintf("请求头 %q 不能填入脱敏占位符 %s（请传入真实值或使用 `upstream patch` 仅改其他字段）", k, RedactedPlaceholder))
	}
	return nil
}

func containsControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 && b != '\t' {
			return true
		}
		if b == 0x7f {
			return true
		}
	}
	return false
}

// SanitizeURL masks any password in URL userinfo so credentials never surface in logs or outputs.
func SanitizeURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if parsed.User != nil {
		if _, hasPass := parsed.User.Password(); hasPass {
			parsed.User = url.UserPassword(parsed.User.Username(), RedactedPlaceholder)
			return parsed.String()
		}
	}
	return raw
}

// RedactedCopy returns a copy of Upstream with sensitive headers, env values, and endpoint credentials masked.
func (u Upstream) RedactedCopy() Upstream {
	cp := u
	if cp.Endpoint != "" {
		cp.Endpoint = SanitizeURL(cp.Endpoint)
	}
	if len(u.Headers) > 0 {
		cp.Headers = make(map[string]string, len(u.Headers))
		for k, v := range u.Headers {
			if IsSensitiveKey(k) {
				cp.Headers[k] = RedactedPlaceholder
			} else {
				cp.Headers[k] = v
			}
		}
	}
	if len(u.Env) > 0 {
		cp.Env = make(map[string]string, len(u.Env))
		for k, v := range u.Env {
			if IsSensitiveKey(k) {
				cp.Env[k] = RedactedPlaceholder
			} else {
				cp.Env[k] = v
			}
		}
	}
	if len(u.Args) > 0 {
		cp.Args = append([]string(nil), u.Args...)
	}
	return cp
}

// IsSensitiveKey checks whether a header or env key name likely stores a secret.
func IsSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	sensitiveTokens := []string{
		"authorization",
		"auth",
		"token",
		"secret",
		"password",
		"passwd",
		"pass",
		"pwd",
		"credential",
		"cookie",
		"session",
		"signature",
		"bearer",
		"oauth",
		"jwt",
		"private",
		"key",
	}
	for _, tok := range sensitiveTokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// VarSpec defines an optional or required runtime variable for a preset.
type VarSpec struct {
	Required    bool    `json:"required,omitempty"`
	Default     *string `json:"default,omitempty"`
	Description string  `json:"description,omitempty"`
}

// SourceSpec describes a single upstream fetch step inside a preset.
type SourceSpec struct {
	ID        string         `json:"id,omitempty"`
	Title     string         `json:"title,omitempty"`
	Upstream  string         `json:"upstream"`
	Params    map[string]any `json:"params,omitempty"`
	Optional  bool           `json:"optional,omitempty"`
	TimeoutMs int            `json:"timeoutMs,omitempty"`
}

// Preset defines a named context aggregation recipe.
type Preset struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Tags        []string           `json:"tags,omitempty"`
	Includes    []string           `json:"includes,omitempty"`
	Vars        map[string]VarSpec `json:"vars,omitempty"`
	Sources     []SourceSpec       `json:"sources,omitempty"`
	Version     int64              `json:"version"`
	UpdatedAt   string             `json:"updatedAt,omitempty"`
}

func (p Preset) Validate() error {
	if err := ValidateIdentifier("预设", p.Name); err != nil {
		return err
	}
	if len(p.Includes) == 0 && len(p.Sources) == 0 {
		return exitcode.Validation("预设至少需要包含一个 includes 引用或一个 sources 来源")
	}
	for _, t := range p.Tags {
		if strings.TrimSpace(t) == "" {
			return exitcode.Validation("预设标签不能为空字符串")
		}
	}
	for _, inc := range p.Includes {
		if err := ValidateIdentifier("引用预设", inc); err != nil {
			return err
		}
		if inc == p.Name {
			return exitcode.Validation(fmt.Sprintf("预设 %q 不能直接引用自身", p.Name))
		}
	}
	for k := range p.Vars {
		if err := ValidateVarName(k); err != nil {
			return err
		}
	}
	seenIDs := make(map[string]struct{}, len(p.Sources))
	for i, src := range p.Sources {
		if err := ValidateIdentifier("来源上游", src.Upstream); err != nil {
			return exitcode.Validation(fmt.Sprintf("第 %d 个来源上游标识非法：%s", i+1, err.Error()))
		}
		if src.TimeoutMs < 0 {
			return exitcode.Validation(fmt.Sprintf("第 %d 个来源的 timeoutMs 不能为负数", i+1))
		}
		if src.ID != "" {
			if err := ValidateIdentifier("来源 ID", src.ID); err != nil {
				return err
			}
			if _, dup := seenIDs[src.ID]; dup {
				return exitcode.Validation(fmt.Sprintf("预设 %q 中存在重复的来源 ID %q", p.Name, src.ID))
			}
			seenIDs[src.ID] = struct{}{}
		}
	}
	return nil
}

// DeduplicateStrings preserves order while removing empty/duplicate strings.
func DeduplicateStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// --- ECP v1 Protocol Wire Types ---

type ProbeRequest struct {
	ProtocolVersion int    `json:"protocolVersion"`
	Action          string `json:"action"`
	RequestID       string `json:"requestId"`
	TimeoutMs       int    `json:"timeoutMs"`
}

type ProviderInfo struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
}

type ParamHint struct {
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

type Capabilities struct {
	SupportsParams bool        `json:"supportsParams,omitempty"`
	SupportsBudget bool        `json:"supportsBudget,omitempty"`
	ParamHints     []ParamHint `json:"paramHints,omitempty"`
}

type ProtocolError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
}

type ProbeResponse struct {
	ProtocolVersion int            `json:"protocolVersion"`
	OK              bool           `json:"ok"`
	Provider        *ProviderInfo  `json:"provider,omitempty"`
	Capabilities    *Capabilities  `json:"capabilities,omitempty"`
	Error           *ProtocolError `json:"error,omitempty"`
}

type FetchBudget struct {
	MaxChars int `json:"maxChars"`
}

type FetchRequest struct {
	ProtocolVersion int            `json:"protocolVersion"`
	Action          string         `json:"action"`
	RequestID       string         `json:"requestId"`
	Preset          string         `json:"preset"`
	SourceID        string         `json:"sourceId"`
	TimeoutMs       int            `json:"timeoutMs"`
	Params          map[string]any `json:"params"`
	Budget          FetchBudget    `json:"budget"`
}

type ContextItem struct {
	ID      string         `json:"id,omitempty"`
	Title   string         `json:"title,omitempty"`
	Source  string         `json:"source,omitempty"`
	Format  string         `json:"format,omitempty"`
	Content string         `json:"content"`
	Version string         `json:"version,omitempty"`
	Meta    map[string]any `json:"meta,omitempty"`
}

func (c *ContextItem) UnmarshalJSON(data []byte) error {
	type rawContextItem struct {
		ID      string         `json:"id,omitempty"`
		Title   string         `json:"title,omitempty"`
		Source  string         `json:"source,omitempty"`
		Format  string         `json:"format,omitempty"`
		Content *string        `json:"content"`
		Version string         `json:"version,omitempty"`
		Meta    map[string]any `json:"meta,omitempty"`
	}
	var raw rawContextItem
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Content == nil {
		return fmt.Errorf("item 缺少必填字符串字段 content")
	}
	c.ID = raw.ID
	c.Title = raw.Title
	c.Source = raw.Source
	c.Format = raw.Format
	c.Content = *raw.Content
	c.Version = raw.Version
	c.Meta = raw.Meta
	return nil
}

type FetchResponse struct {
	ProtocolVersion int            `json:"protocolVersion"`
	OK              bool           `json:"ok"`
	Items           []ContextItem  `json:"items,omitempty"`
	Warnings        []string       `json:"warnings,omitempty"`
	Error           *ProtocolError `json:"error,omitempty"`
}
