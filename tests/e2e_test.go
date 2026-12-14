package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func buildBinary(t *testing.T, pkg, outPath string) string {
	t.Helper()
	if runtime.GOOS == "windows" && !strings.HasSuffix(outPath, ".exe") {
		outPath += ".exe"
	}
	cmd := exec.Command("go", "build", "-trimpath", "-o", outPath, pkg)
	cmd.Dir = ".."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build %s: %v\n%s", pkg, err, string(out))
	}
	return outPath
}

func buildMockExecUpstream(t *testing.T, dir string) string {
	t.Helper()
	src := `package main

import (
	"encoding/json"
	"io"
	"os"
)

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(2)
	}
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		os.Exit(2)
	}
	if req["action"] == "probe" {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"protocolVersion": 1,
			"ok":              true,
			"provider": map[string]any{
				"id":          "local-cli",
				"name":        "Local Exec Adapter",
				"version":     "0.2.0",
				"description": "Mock ECP v1 exec provider",
			},
		})
		return
	}
	params, _ := req["params"].(map[string]any)
	topic, _ := params["topic"].(string)
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"protocolVersion": 1,
		"ok":              true,
		"items": []map[string]any{{
			"id":      "exec-doc-1",
			"title":   "本地适配器片段",
			"source":  "local-cli://" + topic,
			"format":  "markdown",
			"content": "来自本地适配器的主题：" + topic,
		}},
	})
}
`
	srcFile := filepath.Join(dir, "mock_exec.go")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	outBin := filepath.Join(dir, "mock-ecp-adapter")
	if runtime.GOOS == "windows" {
		outBin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", outBin, srcFile)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build mock exec upstream failed: %v\n%s", err, string(out))
	}
	return outBin
}

type cliRunResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

func runCLI(t *testing.T, bin, cwd, stdin string, extraEnv map[string]string, args ...string) cliRunResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	env := make([]string, 0, len(os.Environ())+len(extraEnv))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(strings.ToUpper(kv), model.DataDirEnvVar+"=") {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to execute CLI: %v", err)
		}
	}
	return cliRunResult{
		ExitCode: code,
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
	}
}

func TestE2EPortableZeroCWDPollutionAndMultiUpstreamWorkflow(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	cwdDir := filepath.Join(tmp, "empty-cwd")
	adapterDir := filepath.Join(tmp, "adapter")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(adapterDir, 0o755); err != nil {
		t.Fatal(err)
	}

	ectxBin := buildBinary(t, "./cmd/ectx", filepath.Join(binDir, "ectx"))
	adapterBin := buildMockExecUpstream(t, adapterDir)

	var fetchHitCount int
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ecp/v1/probe":
			_ = json.NewEncoder(w).Encode(model.ProbeResponse{
				ProtocolVersion: 1,
				OK:              true,
				Provider: &model.ProviderInfo{
					ID:      "hypercortex-mock",
					Name:    "HyperCortex Mock",
					Version: "1.0.0",
				},
			})
		case "/ecp/v1/fetch":
			fetchHitCount++
			if r.Header.Get("Authorization") != "Bearer top-secret-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(model.FetchResponse{
					ProtocolVersion: 1,
					OK:              false,
					Error:           &model.ProtocolError{Code: "UNAUTHORIZED", Message: "bad token"},
				})
				return
			}
			var req model.FetchRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			repo, _ := req.Params["repo"].(string)
			_ = json.NewEncoder(w).Encode(model.FetchResponse{
				ProtocolVersion: 1,
				OK:              true,
				Items: []model.ContextItem{{
					ID:      "20261205204103396",
					Title:   "文档体系总规范",
					Source:  repo + " / Notes/20261205204103396",
					Format:  "markdown",
					Version: "1796694266044",
					Content: "来自知识库仓库[" + repo + "]的核心规范正文。",
				}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer httpSrv.Close()

	// 1. Version, help, and guide commands succeed.
	res := runCLI(t, ectxBin, cwdDir, "", nil, "--version")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "0.1.0") {
		t.Fatalf("unexpected --version: %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "guide", "protocol")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "/ecp/v1/fetch") {
		t.Fatalf("unexpected guide protocol: %+v", res)
	}

	// 2. Register HTTP upstream (with secret Authorization header) in default portable mode.
	res = runCLI(t, ectxBin, cwdDir, "", nil,
		"upstream", "set", "kb",
		"--kind", "http",
		"--endpoint", httpSrv.URL,
		"--header", "Authorization=Bearer top-secret-token",
		"--desc", "模拟知识库服务",
	)
	if res.ExitCode != 0 {
		t.Fatalf("upstream set kb failed: %+v", res)
	}

	// Verify secret is masked in upstream show output.
	res = runCLI(t, ectxBin, cwdDir, "", nil, "upstream", "show", "kb", "--json")
	if res.ExitCode != 0 || strings.Contains(res.Stdout, "top-secret-token") || !strings.Contains(res.Stdout, model.RedactedPlaceholder) {
		t.Fatalf("secret redaction failed: %+v", res)
	}

	// 3. Register EXEC upstream via --spec-file - (stdin channel).
	execSpec, _ := json.Marshal(map[string]any{
		"kind":        "exec",
		"description": "模拟本地命令行上游",
		"command":     adapterBin,
	})
	res = runCLI(t, ectxBin, cwdDir, string(execSpec), nil, "upstream", "set", "local", "--spec-file", "-")
	if res.ExitCode != 0 {
		t.Fatalf("upstream set local via stdin failed: %+v", res)
	}

	// 4. Probe all upstreams.
	res = runCLI(t, ectxBin, cwdDir, "", nil, "upstream", "probe", "--all", "--json")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "HyperCortex Mock") || !strings.Contains(res.Stdout, "Local Exec Adapter") {
		t.Fatalf("upstream probe --all failed: %+v", res)
	}

	// 5. Create base preset via --file - (stdin with Chinese UTF-8 & default var).
	basePreset := `{
		"description": "中心文档规范基座",
		"tags": ["core", "docs"],
		"vars": {
			"repo": { "required": false, "default": "开发规范仓库" }
		},
		"sources": [
			{
				"id": "doc-spec",
				"upstream": "kb",
				"params": { "repo": "{{repo}}", "noteIds": ["20261205204103396"] }
			}
		]
	}`
	res = runCLI(t, ectxBin, cwdDir, basePreset, nil, "preset", "set", "core-docs", "--file", "-")
	if res.ExitCode != 0 {
		t.Fatalf("preset set core-docs failed: %+v", res)
	}

	// Create composite preset including core-docs + exec upstream with required var.
	compositePreset := `{
		"description": "开场合集预设",
		"tags": ["dev"],
		"includes": ["core-docs"],
		"vars": {
			"topic": { "required": true }
		},
		"sources": [
			{
				"id": "local-brief",
				"upstream": "local",
				"params": { "topic": "{{topic}}" }
			}
		]
	}`
	res = runCLI(t, ectxBin, cwdDir, compositePreset, nil, "preset", "set", "dev-init", "--file", "-")
	if res.ExitCode != 0 {
		t.Fatalf("preset set dev-init failed: %+v", res)
	}

	// Validate all presets offline.
	res = runCLI(t, ectxBin, cwdDir, "", nil, "preset", "validate", "--all", "--json")
	if res.ExitCode != 0 {
		t.Fatalf("preset validate failed: %+v", res)
	}

	// 6. Dry-run does NOT invoke HTTP upstream.
	res = runCLI(t, ectxBin, cwdDir, "", nil, "get", "dev-init", "--var", "topic=协议设计", "--dry-run", "--json")
	if res.ExitCode != 0 || fetchHitCount != 0 {
		t.Fatalf("dry-run failed or hit upstream: hits=%d res=%+v", fetchHitCount, res)
	}

	// 7. Live get (text mode, raw mode, and json mode with --vars-file -).
	res = runCLI(t, ectxBin, cwdDir, "", nil, "get", "dev-init", "--var", "topic=协议设计")
	if res.ExitCode != 0 ||
		!strings.Contains(res.Stdout, "来自知识库仓库[开发规范仓库]的核心规范正文") ||
		!strings.Contains(res.Stdout, "来自本地适配器的主题：协议设计") {
		t.Fatalf("live get text failed: %+v", res)
	}

	res = runCLI(t, ectxBin, cwdDir, `{"topic":"钩子注入","repo":"自定义仓库"}`, nil,
		"get", "dev-init", "--vars-file", "-", "--max-chars", "18", "--json")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, `"truncated": true`) || !strings.Contains(res.Stdout, "自定义仓库") {
		t.Fatalf("live get json with vars-file and max-chars failed: %+v", res)
	}

	// 8. Optimistic lock mismatch & referential protection both return exit code 6.
	res = runCLI(t, ectxBin, cwdDir, basePreset, nil, "preset", "set", "core-docs", "--file", "-", "--expected-version", "99")
	if res.ExitCode != exitcode.Conflict {
		t.Fatalf("expected exit 6 for stale expected-version, got %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "upstream", "remove", "kb")
	if res.ExitCode != exitcode.Conflict {
		t.Fatalf("expected exit 6 for removing referenced upstream, got %+v", res)
	}

	// 9. Verify ZERO CWD pollution & exact portable data location under <binDir>/ectx-data.
	cwdEntries, err := os.ReadDir(cwdDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cwdEntries) != 0 {
		t.Fatalf("CWD was polluted! entries=%v", cwdEntries)
	}
	portableDataDir := filepath.Join(binDir, model.DataDirSubfolder)
	if _, err := os.Stat(filepath.Join(portableDataDir, "presets.json")); err != nil {
		t.Fatalf("expected portable presets.json in %s: %v", portableDataDir, err)
	}

	// 10. Explicit invalid --data-dir fails with exit code 3 and NEVER falls back to portable data.
	badFile := filepath.Join(tmp, "bad-data-dir-file")
	if err := os.WriteFile(badFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", badFile, "preset", "list", "--json")
	if res.ExitCode != exitcode.ConfigInvalid || strings.Contains(res.Stdout, "core-docs") {
		t.Fatalf("expected exit 3 without fallback to portable data, got %+v", res)
	}
}
