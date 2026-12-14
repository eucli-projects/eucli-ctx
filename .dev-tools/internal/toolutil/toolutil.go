package toolutil

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveBinary locates a tool strictly by: explicit flag > env var > PATH.
func ResolveBinary(flagVal, envKey, fallbackName string) (string, error) {
	if s := strings.TrimSpace(flagVal); s != "" {
		return exec.LookPath(s)
	}
	if envKey != "" {
		if envVal := strings.TrimSpace(os.Getenv(envKey)); envVal != "" {
			return exec.LookPath(envVal)
		}
	}
	return exec.LookPath(fallbackName)
}

// RunCmd executes a command in dir and returns combined stdout/stderr plus exit code.
func RunCmd(dir string, extraEnv map[string]string, name string, args ...string) (string, string, int, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(extraEnv) > 0 {
		env := append([]string(nil), os.Environ()...)
		for k, v := range extraEnv {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), -1, err
}

// GitStatusSnapshot captures `git status --porcelain` in repoRoot to assert zero pollution.
func GitStatusSnapshot(repoRoot string) (string, error) {
	stdout, stderr, code, err := RunCmd(repoRoot, nil, "git", "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("git status 执行失败: %w", err)
	}
	if code != 0 {
		return "", fmt.Errorf("git status 退出码 %d: %s", code, strings.TrimSpace(stderr))
	}
	return stdout, nil
}

// FileSHA256 computes lowercase hex SHA-256 of a file.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ValidateOutDir enforces strict target-dir safety for test data generation.
func ValidateOutDir(rawOut, repoRoot, protectedEnvKey string) (string, error) {
	trimmed := strings.TrimSpace(rawOut)
	if trimmed == "" {
		return "", fmt.Errorf("--out 不能为空")
	}
	absOut, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("无法解析 --out=%q: %w", rawOut, err)
	}
	absOut = filepath.Clean(absOut)

	if isRootOrSystemDir(absOut) {
		return "", fmt.Errorf("拒绝写入根目录或系统关键目录：%s", absOut)
	}
	if repoRoot != "" {
		absRepo, err := filepath.Abs(repoRoot)
		if err == nil {
			absRepo = filepath.Clean(absRepo)
			if PathsOverlap(absOut, absRepo) {
				return "", fmt.Errorf("拒绝将测试数据写入源码仓库或与其重叠的目录：%s（仓库：%s）", absOut, absRepo)
			}
		}
	}
	if protectedEnvKey != "" {
		if envDir := strings.TrimSpace(os.Getenv(protectedEnvKey)); envDir != "" {
			if absEnv, err := filepath.Abs(envDir); err == nil && PathsOverlap(absOut, filepath.Clean(absEnv)) {
				return "", fmt.Errorf("拒绝将测试数据写入受保护环境目录 %s=%s", protectedEnvKey, absEnv)
			}
		}
	}
	return absOut, nil
}

func isRootOrSystemDir(absPath string) bool {
	if filepath.Dir(absPath) == absPath {
		return true
	}
	lower := strings.ToLower(absPath)
	if runtime.GOOS == "windows" {
		winDir := strings.ToLower(strings.TrimSpace(os.Getenv("SystemRoot")))
		if winDir == "" {
			winDir = `c:\windows`
		}
		if PathsOverlap(lower, winDir) {
			return true
		}
	}
	return false
}

// PathsOverlap reports whether a equals b or either is a parent of the other.
func PathsOverlap(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if pathsEqual(ca, cb) {
		return true
	}
	return isSub(ca, cb) || isSub(cb, ca)
}

func pathsEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isSub(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
