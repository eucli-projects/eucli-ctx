package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"eucli-ctx-devtools/internal/toolutil"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("verify-secret-scan", flag.ContinueOnError)
	root := fs.String("root", ".", "仓库根目录路径")
	mode := fs.String("mode", "all", "扫描模式：all | dir | staged | git")
	gitleaksBin := fs.String("gitleaks-bin", "", "gitleaks 可执行文件路径")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 无法解析 --root: %v\n", err)
		return 2
	}
	cfgPath := filepath.Join(absRoot, ".gitleaks.toml")
	if _, err := os.Stat(cfgPath); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 缺少仓根配置文件 %s: %v\n", cfgPath, err)
		return 1
	}

	bin, err := toolutil.ResolveBinary(*gitleaksBin, "GITLEAKS_BIN", "gitleaks")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 未找到 gitleaks: %v\n", err)
		return 1
	}

	modes, err := expandModes(*mode)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 2
	}

	for _, m := range modes {
		if err := runSingleMode(bin, absRoot, cfgPath, m); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
			return 1
		}
		fmt.Printf("[OK]   gitleaks mode=%s\n", m)
	}
	return 0
}

func expandModes(raw string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "all":
		return []string{"dir", "staged", "git"}, nil
	case "dir", "staged", "git":
		return []string{strings.ToLower(strings.TrimSpace(raw))}, nil
	default:
		return nil, fmt.Errorf("不支持的 --mode %q（可选：all | dir | staged | git）", raw)
	}
}

func buildModeArgs(mode, targetDir, cfgPath string) []string {
	common := []string{"--config", cfgPath, "--no-banner", "--redact"}
	switch mode {
	case "dir":
		return append([]string{"dir", targetDir}, common...)
	case "staged":
		return append([]string{"protect", "--staged"}, common...)
	case "git":
		return append([]string{"git", "--log-opts=--all"}, common...)
	default:
		return nil
	}
}

func runSingleMode(bin, root, cfgPath, mode string) error {
	args := buildModeArgs(mode, root, cfgPath)
	stdout, stderr, code, err := toolutil.RunCmd(root, nil, bin, args...)
	if err != nil {
		return fmt.Errorf("gitleaks (%s) 启动失败: %w", mode, err)
	}
	if code != 0 {
		return fmt.Errorf("gitleaks (%s) 命中疑似密钥或执行异常（exit=%d）:\n%s%s", mode, code, stdout, stderr)
	}
	return nil
}
