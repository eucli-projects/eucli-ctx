package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"eucli-ctx-devtools/common/localinst"
	"eucli-ctx-devtools/common/testdatagen"
	"eucli-ctx-devtools/common/toolutil"
)

const (
	testdataBuildTimeout = 60 * time.Second
	testdataRunTimeout   = 30 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-testdata", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "目标仓库根目录")
	skipBuild := fs.Bool("skip-build", false, "跳过编译并复用 dist/ectx(.exe)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stdout, "用法: verify-testdata [--root <DIR>] [--skip-build]\n\n在隔离沙箱验证 eucli-testdata 确定性指纹、增量追加保旧、路径守卫与安全清理，并以真实 ectx 二进制消费全场景样本且核验零污染。\n")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	absRoot, err := toolutil.CanonicalPath(*root)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] %v\n", err)
		return 2
	}

	_, hasGit := os.Stat(filepath.Join(absRoot, ".git"))
	sess, err := localinst.NewSession(localinst.SessionOptions{
		Prefix:   "verify-testdata",
		RepoRoot: absRoot,
		SkipGit:  hasGit != nil,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] 创建隔离会话失败: %v\n", err)
		return 1
	}
	defer func() { _ = sess.Close() }()

	genBin, err := buildToolBin(filepath.Join(absRoot, ".dev-tools"), "./cmd/eucli-testdata", filepath.Join(sess.TempDir, exeName("eucli-testdata")))
	if err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] 编译 eucli-testdata 失败: %v\n", err)
		return 1
	}
	ectxBin, err := prepareEctxBinary(absRoot, sess.TempDir, *skipBuild)
	if err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] 编译 ectx 失败: %v\n", err)
		return 1
	}

	if err := verifyGeneratorDeterminismAndConsumption(genBin, ectxBin, absRoot, sess); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL (consumption): %v\n", err)
		return 1
	}
	if err := verifyNegativeGuards(genBin, absRoot, sess); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL (negative-guards): %v\n", err)
		return 1
	}
	if err := sess.VerifyZeroPollution(); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL (zero-pollution): %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "[verify-testdata] PASS (determinism, append, guards, clean, ectx consumption, zero-pollution)\n")
	return 0
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func prepareEctxBinary(absRoot, tempDir string, skipBuild bool) (string, error) {
	name := exeName("ectx")
	if skipBuild {
		candidate := filepath.Join(absRoot, "dist", name)
		if toolutil.PathFileExists(candidate) {
			return candidate, nil
		}
	}
	return buildToolBin(absRoot, "./cmd/ectx", filepath.Join(tempDir, "bin", name))
}

func buildToolBin(modDir, pkg, outBin string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(outBin), 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), testdataBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", outBin, pkg)
	cmd.Dir = modDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return outBin, nil
}

func runBin(binPath string, sess *localinst.Session, extraEnv map[string]string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), testdataRunTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = sess.EmptyCWD
	cmd.Env = sess.IsolatedEnv(extraEnv)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode(), err
	}
	return string(out), -1, err
}

func verifyGeneratorDeterminismAndConsumption(genBin, ectxBin, absRoot string, sess *localinst.Session) error {
	left := filepath.Join(sess.DataDir, "showcase-a")
	right := filepath.Join(sess.DataDir, "showcase-b")

	// 1. Determinism check across full showcase directory fingerprint.
	for _, outDir := range []string{left, right} {
		if out, code, err := runBin(genBin, sess, nil,
			"generate", "--out", outDir, "--repo-root", absRoot, "--preset", "showcase", "--seed", "20261216", "--cmd-bin", ectxBin,
		); err != nil || code != 0 {
			return fmt.Errorf("eucli-testdata showcase 生成失败 (code=%d): %w\n%s", code, err, out)
		}
	}
	fpLeft, err := toolutil.DirFingerprint(left)
	if err != nil {
		return err
	}
	fpRight, err := toolutil.DirFingerprint(right)
	if err != nil {
		return err
	}
	if diffs := toolutil.DiffFingerprints(fpLeft, fpRight); len(diffs) > 0 {
		return fmt.Errorf("同种子生成的 showcase 目录指纹不一致: %v", diffs)
	}

	// 2. Real ectx binary consumes showcase data-dir cleanly.
	if err := verifyEctxShowcaseConsumption(ectxBin, left, sess); err != nil {
		return err
	}

	// 3. Append preserves prior preset files and remains valid to ectx.
	if out, code, err := runBin(genBin, sess, nil,
		"generate", "--out", left, "--repo-root", absRoot, "--topic", "nested-tree", "--seed", "20261216", "--cmd-bin", ectxBin, "--append",
	); err != nil || code != 0 {
		return fmt.Errorf("--append 追加失败 (code=%d): %w\n%s", code, err, out)
	}
	fpAfter, err := toolutil.DirFingerprint(left)
	if err != nil {
		return err
	}
	for rel, oldHash := range fpLeft {
		if rel == testdatagen.ManifestFileName || rel == "data-dir/index.json" {
			continue
		}
		if fpAfter[rel] != oldHash {
			return fmt.Errorf("--append 篡改了既有批次文件 %q", rel)
		}
	}
	if out, code, err := runBin(ectxBin, sess, nil, "--data-dir", filepath.Join(left, "data-dir"), "index", "verify", "--json"); err != nil || code != 0 {
		return fmt.Errorf("append 后 ectx index verify 失败 (code=%d): %w\n%s", code, err, out)
	}

	// 4. Stress DAG consumption via real ectx.
	stressOut := filepath.Join(sess.DataDir, "stress")
	if err := verifyStressDAGConsumption(genBin, ectxBin, absRoot, stressOut, sess); err != nil {
		return err
	}

	// 5. Clean removes generated directories cleanly.
	for _, target := range []string{left, right, stressOut} {
		if out, code, err := runBin(genBin, sess, nil, "clean", "--out", target, "--repo-root", absRoot); err != nil || code != 0 {
			return fmt.Errorf("clean %q 失败 (code=%d): %w\n%s", target, code, err, out)
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			return fmt.Errorf("clean 后目录 %q 仍然存在", target)
		}
	}
	return nil
}

func verifyEctxShowcaseConsumption(ectxBin, genDir string, sess *localinst.Session) error {
	dataDir := filepath.Join(genDir, "data-dir")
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
		out, code, err := runBin(ectxBin, sess, nil, cmdArgs...)
		if err != nil || code != 0 {
			return fmt.Errorf("ectx %v 失败 (code=%d): %w\n%s", cmdArgs, code, err, out)
		}
		if cmdArgs[2] == "get" && !strings.Contains(out, "ectx ") {
			return fmt.Errorf("ectx get root-context 未包含外部命令标准输出: %s", out)
		}
	}

	cycleDir := filepath.Join(genDir, "cycle-data-dir")
	out, code, _ := runBin(ectxBin, sess, nil, "--data-dir", cycleDir, "get", "cyc-a", "--json")
	if code != 6 || !strings.Contains(out, "CYCLE_DETECTED") {
		return fmt.Errorf("期望回环样本返回退出码 6 且含 CYCLE_DETECTED，实际 code=%d out=%s", code, out)
	}

	corruptDir := filepath.Join(genDir, "corrupt-data-dir")
	_, code, _ = runBin(ectxBin, sess, nil, "--data-dir", corruptDir, "preset", "list", "--json")
	if code != 3 {
		return fmt.Errorf("期望损坏样本返回退出码 3，实际 code=%d", code)
	}
	return nil
}

func verifyStressDAGConsumption(genBin, ectxBin, absRoot, stressOut string, sess *localinst.Session) error {
	if out, code, err := runBin(genBin, sess, nil,
		"generate", "--out", stressOut, "--repo-root", absRoot, "--preset", "stress", "--seed", "777", "--count", "25",
	); err != nil || code != 0 {
		return fmt.Errorf("stress 生成失败 (code=%d): %w\n%s", code, err, out)
	}
	stressData := filepath.Join(stressOut, "data-dir")
	out, code, err := runBin(ectxBin, sess, nil, "--data-dir", stressData, "preset", "validate", "--all", "--json")
	if err != nil || code != 0 {
		return fmt.Errorf("stress preset validate 失败 (code=%d): %w\n%s", code, err, out)
	}
	var valResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &valResp); err != nil || !valResp.OK || valResp.Data.Count < 25 {
		return fmt.Errorf("stress validate JSON 异常: %s", out)
	}
	return nil
}

func verifyNegativeGuards(genBin, absRoot string, sess *localinst.Session) error {
	foreign := filepath.Join(sess.DataDir, "foreign-dir")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		return err
	}
	sentinel := filepath.Join(foreign, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o644); err != nil {
		return err
	}

	badCalls := [][]string{
		{"generate", "--repo-root", absRoot, "--preset", "minimal"},
		{"generate", "--out", filepath.Join(absRoot, "illegal-inside"), "--repo-root", absRoot, "--preset", "minimal"},
		{"generate", "--out", foreign, "--repo-root", absRoot, "--preset", "minimal", "--reset"},
		{"clean", "--out", foreign, "--repo-root", absRoot},
	}
	for _, call := range badCalls {
		if out, code, err := runBin(genBin, sess, nil, call...); err == nil && code == 0 {
			return fmt.Errorf("非法调用 %v 竟返回成功: %s", call, out)
		}
	}
	if out, code, err := runBin(genBin, sess, map[string]string{"ECTX_DATA_DIR": foreign},
		"generate", "--out", foreign, "--repo-root", absRoot, "--preset", "minimal",
	); err == nil && code == 0 {
		return fmt.Errorf("ECTX_DATA_DIR 重叠调用竟返回成功: %s", out)
	}
	raw, err := os.ReadFile(sentinel)
	if err != nil || string(raw) != "untouched" {
		return fmt.Errorf("受保护陌生目录文件被破坏")
	}
	return nil
}
