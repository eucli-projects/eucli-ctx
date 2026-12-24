package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"eucli-ctx-devtools/internal/toolutil"
)

var semverPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

type versionFile struct {
	Version string `json:"version"`
}

type cliManifest struct {
	ID            string `json:"id"`
	VersionSource string `json:"versionSource"`
	Package       struct {
		WindowsExecutable string   `json:"windowsExecutable"`
		LinuxExecutable   string   `json:"linuxExecutable"`
		Include           []string `json:"include"`
	} `json:"package"`
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("verify-static-lint", flag.ContinueOnError)
	root := fs.String("root", ".", "仓库根目录路径")
	versionOnly := fs.Bool("version-only", false, "仅校验 version.json 与 eucli-cli.json 一致性")
	golangciBin := fs.String("golangci-bin", "", "golangci-lint 可执行文件路径")
	edmBin := fs.String("edm-bin", "", "edm 可执行文件路径")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 无法解析 --root: %v\n", err)
		return 2
	}

	if err := checkVersionAndManifest(absRoot, "eucli-ctx", "ectx.exe", "ectx"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	fmt.Println("[OK]   version & eucli-cli.json consistency")
	if *versionOnly {
		return 0
	}

	if err := checkGoFmt(absRoot, "root"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	devToolsDir := filepath.Join(absRoot, ".dev-tools")
	if err := checkGoFmt(devToolsDir, ".dev-tools"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	fmt.Println("[OK]   gofmt (root + .dev-tools)")

	if err := checkGoVet(absRoot, "root"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	if err := checkGoVet(devToolsDir, ".dev-tools"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	fmt.Println("[OK]   go vet (root + .dev-tools)")

	lintPath, err := toolutil.ResolveBinary(*golangciBin, "GOLANGCI_LINT_BIN", "golangci-lint")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 未找到 golangci-lint: %v\n", err)
		return 1
	}
	if err := checkGolangCILint(lintPath, absRoot, "root"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	if err := checkGolangCILint(lintPath, devToolsDir, ".dev-tools"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	fmt.Println("[OK]   golangci-lint (root + .dev-tools)")

	edmPath, err := toolutil.ResolveBinary(*edmBin, "EDM_BIN", "edm")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 未找到 edm: %v\n", err)
		return 1
	}
	if err := checkEDM(edmPath, absRoot); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	fmt.Println("[OK]   edm documentation check")
	return 0
}

func checkVersionAndManifest(root, expectedID, expectedWinExe, expectedLinuxExe string) error {
	vRaw, err := os.ReadFile(filepath.Join(root, "version.json"))
	if err != nil {
		return fmt.Errorf("读取 version.json 失败: %w", err)
	}
	var vf versionFile
	if err := json.Unmarshal(vRaw, &vf); err != nil {
		return fmt.Errorf("解析 version.json 失败: %w", err)
	}
	if !semverPattern.MatchString(strings.TrimSpace(vf.Version)) {
		return fmt.Errorf("version.json 版本号 %q 不符合严格 x.y.z 格式", vf.Version)
	}

	mRaw, err := os.ReadFile(filepath.Join(root, "eucli-cli.json"))
	if err != nil {
		return fmt.Errorf("读取 eucli-cli.json 失败: %w", err)
	}
	var mf cliManifest
	if err := json.Unmarshal(mRaw, &mf); err != nil {
		return fmt.Errorf("解析 eucli-cli.json 失败: %w", err)
	}
	if mf.ID != expectedID {
		return fmt.Errorf("eucli-cli.json id=%q，期望 %q", mf.ID, expectedID)
	}
	if mf.VersionSource != "version.json" {
		return fmt.Errorf("eucli-cli.json versionSource=%q，期望 version.json", mf.VersionSource)
	}
	if mf.Package.WindowsExecutable != expectedWinExe {
		return fmt.Errorf("eucli-cli.json windowsExecutable=%q，期望 %q", mf.Package.WindowsExecutable, expectedWinExe)
	}
	if mf.Package.LinuxExecutable != expectedLinuxExe {
		return fmt.Errorf("eucli-cli.json linuxExecutable=%q，期望 %q", mf.Package.LinuxExecutable, expectedLinuxExe)
	}
	for _, rel := range mf.Package.Include {
		full := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			return fmt.Errorf("eucli-cli.json package.include 缺少文件: %s", rel)
		}
	}
	return nil
}

func checkGoFmt(dir, label string) error {
	stdout, stderr, code, err := toolutil.RunCmd(dir, nil, "gofmt", "-l", ".")
	if err != nil {
		return fmt.Errorf("gofmt (%s) 执行失败: %w", label, err)
	}
	if code != 0 {
		return fmt.Errorf("gofmt (%s) 退出码 %d: %s", label, code, strings.TrimSpace(stderr))
	}
	if strings.TrimSpace(stdout) != "" {
		return fmt.Errorf("gofmt (%s) 发现未格式化文件:\n%s", label, strings.TrimSpace(stdout))
	}
	return nil
}

func checkGoVet(dir, label string) error {
	stdout, stderr, code, err := toolutil.RunCmd(dir, nil, "go", "vet", "./...")
	if err != nil {
		return fmt.Errorf("go vet (%s) 执行失败: %w", label, err)
	}
	if code != 0 {
		return fmt.Errorf("go vet (%s) 未通过:\n%s%s", label, stdout, stderr)
	}
	return nil
}

func checkGolangCILint(bin, dir, label string) error {
	stdout, stderr, code, err := toolutil.RunCmd(dir, nil, bin, "run", "./...")
	if err != nil {
		return fmt.Errorf("golangci-lint (%s) 执行失败: %w", label, err)
	}
	if code != 0 {
		return fmt.Errorf("golangci-lint (%s) 未通过:\n%s%s", label, stdout, stderr)
	}
	return nil
}

func checkEDM(bin, root string) error {
	stdout, stderr, code, err := toolutil.RunCmd(root, nil, bin, "check", "--mode", "source", "--strict", root)
	if err != nil {
		return fmt.Errorf("edm check 执行失败: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("edm check 未通过:\n%s%s", stdout, stderr)
	}
	return nil
}
