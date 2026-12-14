package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"eucli-ctx-devtools/internal/toolutil"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("verify-testdata", flag.ContinueOnError)
	root := fs.String("root", ".", "仓库根目录路径")
	skipBuild := fs.Bool("skip-build", false, "跳过编译并复用 dist/ectx.exe")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 无法解析 --root: %v\n", err)
		return 2
	}

	beforeStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	sandbox, err := os.MkdirTemp("", "ectx-verify-testdata-*")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 创建临时沙箱失败: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(sandbox) }()

	ectxBin, err := prepareEctxBinary(absRoot, sandbox, *skipBuild)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	srv := startMockECPServer()
	defer srv.Close()

	if err := verifyGeneratorAndConsume(absRoot, sandbox, ectxBin, srv.URL); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	afterStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil || beforeStatus != afterStatus {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 验证前后仓库 git status 发生非预期漂移\n")
		return 1
	}

	fmt.Println("[OK]   verify-testdata passed (determinism + showcase/stress/corrupt consumption + zero pollution)")
	return 0
}

func prepareEctxBinary(absRoot, sandbox string, skipBuild bool) (string, error) {
	exeName := "ectx"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	if skipBuild {
		candidate := filepath.Join(absRoot, "dist", exeName)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	outBin := filepath.Join(sandbox, "bin", exeName)
	stdout, stderr, code, err := toolutil.RunCmd(absRoot, nil, "go", "build", "-trimpath", "-o", outBin, "./cmd/ectx")
	if err != nil || code != 0 {
		return "", fmt.Errorf("构建 ectx 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	return outBin, nil
}

func startMockECPServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ecp/v1/probe":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"protocolVersion": 1,
				"ok":              true,
				"provider":        map[string]any{"id": "mock-kb", "name": "Sandbox ECP Server", "version": "1.0.0"},
			})
		case "/ecp/v1/fetch":
			var req struct {
				Params map[string]any `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			mode, _ := req.Params["mode"].(string)
			key, _ := req.Params["key"].(string)
			switch mode {
			case "fail":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"protocolVersion": 1,
					"ok":              false,
					"error":           map[string]any{"code": "TEMP_DOWN", "message": "simulated optional failure"},
				})
			case "cn":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"protocolVersion": 1,
					"ok":              true,
					"items":           []any{map[string]any{"id": key, "title": "中文片段-" + key, "content": "甲乙丙丁戊己庚辛壬癸"}},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"protocolVersion": 1,
					"ok":              true,
					"items":           []any{map[string]any{"id": key, "title": "Item-" + key, "content": "payload:" + key}},
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func verifyGeneratorAndConsume(absRoot, sandbox, ectxBin, endpoint string) error {
	devToolsDir := filepath.Join(absRoot, ".dev-tools")
	outShow1 := filepath.Join(sandbox, "show-1")
	outShow2 := filepath.Join(sandbox, "show-2")
	outStress := filepath.Join(sandbox, "stress")
	cleanCWD := filepath.Join(sandbox, "clean-cwd")
	if err := os.MkdirAll(cleanCWD, 0o755); err != nil {
		return err
	}

	// 1. Generate showcase twice with identical seed and assert determinism.
	for _, out := range []string{outShow1, outShow2} {
		stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
			"go", "run", "./cmd/eucli-testdata", "generate",
			"--out", out, "--repo-root", absRoot, "--preset", "showcase", "--seed", "20261214", "--endpoint", endpoint,
		)
		if err != nil || code != 0 {
			return fmt.Errorf("eucli-testdata showcase 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
		}
	}
	raw1, err := os.ReadFile(filepath.Join(outShow1, "data-dir", "presets.json"))
	if err != nil {
		return err
	}
	raw2, err := os.ReadFile(filepath.Join(outShow2, "data-dir", "presets.json"))
	if err != nil {
		return err
	}
	if !bytes.Equal(raw1, raw2) {
		return fmt.Errorf("同种子 showcase 生成产物不一致")
	}

	// 2. Consume showcase with real ectx binary.
	dataDir := filepath.Join(outShow1, "data-dir")
	if err := assertCLI(cleanCWD, ectxBin, 0, "Sandbox ECP Server", "--data-dir", dataDir, "upstream", "probe", "--all", "--json"); err != nil {
		return err
	}
	if err := assertCLI(cleanCWD, ectxBin, 0, `"valid": true`, "--data-dir", dataDir, "preset", "validate", "--all", "--json"); err != nil {
		return err
	}
	if err := assertCLI(cleanCWD, ectxBin, 0, "payload:testing", "--data-dir", dataDir, "get", "dev-showcase", "--var", "topic=testing", "--json"); err != nil {
		return err
	}
	if err := assertCLI(cleanCWD, ectxBin, 0, `"truncated": true`, "--data-dir", dataDir, "get", "edge-degrade", "--max-chars", "12", "--json"); err != nil {
		return err
	}

	// 3. Consume frozen corrupt-state -> MUST exit 3 with CONFIG_INVALID.
	corruptDir := filepath.Join(outShow1, "corrupt-data")
	if err := assertCLI(cleanCWD, ectxBin, 3, "CONFIG_INVALID", "--data-dir", corruptDir, "config", "show", "--json"); err != nil {
		return err
	}

	// 4. Generate & consume stress preset (24 nodes).
	stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
		"go", "run", "./cmd/eucli-testdata", "generate",
		"--out", outStress, "--repo-root", absRoot, "--preset", "stress", "--seed", "20261214", "--count", "24", "--endpoint", endpoint,
	)
	if err != nil || code != 0 {
		return fmt.Errorf("eucli-testdata stress 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	stressData := filepath.Join(outStress, "data-dir")
	if err := assertCLI(cleanCWD, ectxBin, 0, `"valid": true`, "--data-dir", stressData, "preset", "validate", "--all", "--json"); err != nil {
		return err
	}
	if err := assertCLI(cleanCWD, ectxBin, 0, "payload:item-23-", "--data-dir", stressData, "get", "bulk-023", "--json"); err != nil {
		return err
	}

	// 5. Verify zero CWD pollution.
	entries, err := os.ReadDir(cleanCWD)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("cleanCWD 被污染，发现 %d 个非预期文件", len(entries))
	}
	return nil
}

func assertCLI(cwd, bin string, wantExit int, wantSubstr string, args ...string) error {
	stdout, stderr, code, err := toolutil.RunCmd(cwd, nil, bin, args...)
	if err != nil {
		return fmt.Errorf("执行 ectx %v 失败: %w", args, err)
	}
	if code != wantExit {
		return fmt.Errorf("ectx %v 退出码=%d（期望 %d）\nstdout:\n%s\nstderr:\n%s", args, code, wantExit, stdout, stderr)
	}
	if wantSubstr != "" && !strings.Contains(stdout+stderr, wantSubstr) {
		return fmt.Errorf("ectx %v 输出缺少预期片段 %q\nstdout:\n%s\nstderr:\n%s", args, wantSubstr, stdout, stderr)
	}
	return nil
}
