package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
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

	if err := verifyGeneratorAndConsume(absRoot, sandbox, ectxBin); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	afterStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil || beforeStatus != afterStatus {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 验证前后仓库 git status 发生非预期漂移\n")
		return 1
	}

	fmt.Println("[OK]   verify-testdata passed (determinism + showcase/stress/cycle/corrupt consumption + zero pollution)")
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

func verifyGeneratorAndConsume(absRoot, sandbox, ectxBin string) error {
	devToolsDir := filepath.Join(absRoot, ".dev-tools")
	genA := filepath.Join(sandbox, "showcase-a")
	genB := filepath.Join(sandbox, "showcase-b")

	// 1. Determinism check: two showcase generations with same seed produce identical index.json.
	for _, outDir := range []string{genA, genB} {
		stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
			"go", "run", "./cmd/eucli-testdata", "generate",
			"--out", outDir, "--preset", "showcase", "--seed", "20261216", "--repo-root", absRoot,
		)
		if err != nil || code != 0 {
			return fmt.Errorf("eucli-testdata showcase 生成失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
		}
	}
	idxA, err := os.ReadFile(filepath.Join(genA, "data-dir", "index.json"))
	if err != nil {
		return err
	}
	idxB, err := os.ReadFile(filepath.Join(genB, "data-dir", "index.json"))
	if err != nil {
		return err
	}
	if !bytes.Equal(idxA, idxB) {
		return fmt.Errorf("同种子生成的 showcase index.json 不一致")
	}

	// 2. Real ectx binary consumes showcase data-dir cleanly.
	dataDir := filepath.Join(genA, "data-dir")
	checks := [][]string{
		{"--data-dir", dataDir, "portal"},
		{"--data-dir", dataDir, "index", "verify", "--json"},
		{"--data-dir", dataDir, "preset", "validate", "--all", "--json"},
		{"--data-dir", dataDir, "preset", "tree", "root-context", "--depth", "2", "--json"},
		{"--data-dir", dataDir, "preset", "callers", "cmd-version", "--depth", "0", "--json"},
		{"--data-dir", dataDir, "search", "验收清单", "--json"},
		{"--data-dir", dataDir, "get", "root-context"},
	}
	for _, cmdArgs := range checks {
		stdout, stderr, code, err := toolutil.RunCmd(sandbox, nil, ectxBin, cmdArgs...)
		if err != nil || code != 0 {
			return fmt.Errorf("ectx %v 失败 (code=%d): %w\n%s%s", cmdArgs, code, err, stdout, stderr)
		}
		if cmdArgs[2] == "get" && !strings.Contains(stdout, "go version") {
			return fmt.Errorf("ectx get root-context 未包含外部命令标准输出：%s", stdout)
		}
	}

	// 3. Cycle-data-dir must fail fast with exit code 6.
	cycleDir := filepath.Join(genA, "cycle-data-dir")
	stdout, _, code, _ := toolutil.RunCmd(sandbox, nil, ectxBin, "--data-dir", cycleDir, "get", "cyc-a", "--json")
	if code != 6 || !strings.Contains(stdout, "CYCLE_DETECTED") {
		return fmt.Errorf("期望回环样本返回退出码 6 且含 CYCLE_DETECTED，实际 code=%d out=%s", code, stdout)
	}

	// 4. Corrupt-data-dir must fail fast with exit code 3.
	corruptDir := filepath.Join(genA, "corrupt-data-dir")
	_, _, code, _ = toolutil.RunCmd(sandbox, nil, ectxBin, "--data-dir", corruptDir, "preset", "list", "--json")
	if code != 3 {
		return fmt.Errorf("期望损坏样本返回退出码 3，实际 code=%d", code)
	}

	// 5. Stress DAG consumption.
	stressOut := filepath.Join(sandbox, "stress")
	stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
		"go", "run", "./cmd/eucli-testdata", "generate",
		"--out", stressOut, "--preset", "stress", "--seed", "777", "--count", "25", "--repo-root", absRoot,
	)
	if err != nil || code != 0 {
		return fmt.Errorf("stress 生成失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	stressData := filepath.Join(stressOut, "data-dir")
	stdout, stderr, code, err = toolutil.RunCmd(sandbox, nil, ectxBin, "--data-dir", stressData, "preset", "validate", "--all", "--json")
	if err != nil || code != 0 {
		return fmt.Errorf("stress preset validate 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	var valResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &valResp); err != nil || !valResp.OK || valResp.Data.Count < 25 {
		return fmt.Errorf("stress validate JSON 异常：%s", stdout)
	}

	return nil
}
