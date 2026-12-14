package main

import (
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
	fs := flag.NewFlagSet("verify-repro-build", flag.ContinueOnError)
	root := fs.String("root", ".", "仓库根目录路径")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 无法解析 --root: %v\n", err)
		return 2
	}

	expectedVersion, err := readExpectedVersion(absRoot)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	beforeStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	dirA, err := os.MkdirTemp("", "ectx-repro-a-*")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 创建临时目录失败: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dirA) }()

	dirB, err := os.MkdirTemp("", "ectx-repro-b-*")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 创建临时目录失败: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dirB) }()

	exeName := "ectx"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	binA := filepath.Join(dirA, exeName)
	binB := filepath.Join(dirB, exeName)

	if err := buildDeterministic(absRoot, binA); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 首次构建失败: %v\n", err)
		return 1
	}
	if err := buildDeterministic(absRoot, binB); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 二次构建失败: %v\n", err)
		return 1
	}

	hashA, err := toolutil.FileSHA256(binA)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 计算首次产物哈希失败: %v\n", err)
		return 1
	}
	hashB, err := toolutil.FileSHA256(binB)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 计算二次产物哈希失败: %v\n", err)
		return 1
	}
	if hashA != hashB {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 构建不可复现：hashA=%s != hashB=%s\n", hashA, hashB)
		return 1
	}

	for label, bin := range map[string]string{"buildA": binA, "buildB": binB} {
		stdout, stderr, code, err := toolutil.RunCmd(dirA, nil, bin, "--version")
		if err != nil || code != 0 || !strings.Contains(stdout, expectedVersion) {
			_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %s 版本探测异常: code=%d stdout=%q stderr=%q err=%v\n", label, code, stdout, stderr, err)
			return 1
		}
	}

	afterStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil || beforeStatus != afterStatus {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 构建验证前后仓库 git status 发生变化\n")
		return 1
	}

	fmt.Printf("[OK]   reproducible build verified: version=%s sha256=%s\n", expectedVersion, hashA)
	return 0
}

func buildDeterministic(repoRoot, outPath string) error {
	stdout, stderr, code, err := toolutil.RunCmd(
		repoRoot,
		map[string]string{"CGO_ENABLED": "0"},
		"go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", outPath, "./cmd/ectx",
	)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("go build 退出码 %d:\n%s%s", code, stdout, stderr)
	}
	return nil
}

func readExpectedVersion(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "version.json"))
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	if strings.TrimSpace(v.Version) == "" {
		return "", fmt.Errorf("version.json 缺少 version 字段")
	}
	return strings.TrimSpace(v.Version), nil
}
