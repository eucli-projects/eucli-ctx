package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func TestE2EHardeningFixes(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	cwdDir := filepath.Join(tmp, "empty-cwd")
	dataDir := filepath.Join(tmp, "data")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwdDir, 0o755); err != nil {
		t.Fatal(err)
	}

	ectxBin := buildBinary(t, "./cmd/ectx", filepath.Join(binDir, "ectx"))

	// 1. help help & clean guide without relative README link.
	res := runCLI(t, ectxBin, cwdDir, "", nil, "help", "help")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "ectx") {
		t.Fatalf("help help failed: %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "guide", "overview")
	if res.ExitCode != 0 || strings.Contains(res.Stdout, "./README.md") {
		t.Fatalf("guide overview still contains dead repo link: %+v", res)
	}

	// 2. Reject unknown JSON fields & empty explicit flags & invalid UTF-8 & negative expected-version.
	res = runCLI(t, ectxBin, cwdDir, `{"kind":"http","endpont":"http://127.0.0.1:9999"}`, nil,
		"--data-dir", dataDir, "upstream", "set", "bad-u", "--spec-file", "-", "--json")
	if res.ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected exit 2 for unknown upstream JSON field, got %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, `{"unknownKey":["x"],"sources":[{"upstream":"kb"}]}`, nil,
		"--data-dir", dataDir, "preset", "set", "bad-p", "--file", "-", "--json")
	if res.ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected exit 2 for unknown preset JSON field, got %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "preset", "set", "p-empty", "--file", "", "--upstream", "kb")
	if res.ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected exit 2 for empty --file flag, got %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "preset", "set", "p-negver", "--upstream", "kb", "--expected-version", "-1")
	if res.ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected exit 2 for negative --expected-version, got %+v", res)
	}

	// 3. Setup mock HTTP server with budget tracking, redirect test, and short-circuit tracking.
	var stepHits []string
	var mu sync.Mutex
	outsideSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"protocolVersion":1,"ok":true,"items":[{"content":"stolen"}]}`)
	}))
	defer outsideSrv.Close()

	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/ecp/v1/probe" {
			_ = json.NewEncoder(w).Encode(model.ProbeResponse{ProtocolVersion: 1, OK: true, Provider: &model.ProviderInfo{Name: "Mock"}})
			return
		}
		var req model.FetchRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		step, _ := req.Params["step"].(string)
		mu.Lock()
		stepHits = append(stepHits, step)
		mu.Unlock()
		if step == "redir" {
			http.Redirect(w, r, outsideSrv.URL+"/ecp/v1/fetch", http.StatusTemporaryRedirect)
			return
		}
		_ = json.NewEncoder(w).Encode(model.FetchResponse{
			ProtocolVersion: 1,
			OK:              true,
			Items:           []model.ContextItem{{ID: step, Content: "0123456789"}},
		})
	}))
	defer httpSrv.Close()

	// 4. Register HTTP upstream with userinfo password + custom auth headers -> test redaction & patch & redacted writeback block.
	res = runCLI(t, ectxBin, cwdDir, "", nil,
		"--data-dir", dataDir, "upstream", "set", "kb",
		"--kind", "http",
		"--endpoint", strings.Replace(httpSrv.URL, "http://", "http://u1:URL_PASS_999@", 1),
		"--header", "X-Custom-Auth=secret-jwt-123",
		"--header", "X-Plain=ok",
	)
	if res.ExitCode != 0 {
		t.Fatalf("upstream set failed: %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "upstream", "show", "kb", "--json")
	if res.ExitCode != 0 || strings.Contains(res.Stdout, "URL_PASS_999") || strings.Contains(res.Stdout, "secret-jwt-123") {
		t.Fatalf("credential leaked in upstream show: %+v", res)
	}

	// Reject writing back ***REDACTED***.
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "upstream", "patch", "kb", "--add-header", "X-Custom-Auth="+model.RedactedPlaceholder)
	if res.ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected exit 2 when writing ***REDACTED*** placeholder, got %+v", res)
	}

	// Patch upstream description preserves existing headers & endpoint!
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "upstream", "patch", "kb", "--desc", "patched-desc", "--endpoint", httpSrv.URL)
	if res.ExitCode != 0 {
		t.Fatalf("upstream patch failed: %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "upstream", "show", "kb", "--json")
	if !strings.Contains(res.Stdout, "patched-desc") || !strings.Contains(res.Stdout, "X-Custom-Auth") {
		t.Fatalf("upstream patch wiped existing headers: %+v", res)
	}

	// 5. Cross-origin redirect blocked.
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "preset", "set", "redir-p", "--upstream", "kb", "--params", `{"step":"redir"}`)
	if res.ExitCode != 0 {
		t.Fatalf("preset set redir-p failed: %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "get", "redir-p", "--json")
	if res.ExitCode != exitcode.UpstreamFailed || !strings.Contains(res.Stdout, "跨源 HTTP 重定向") {
		t.Fatalf("expected cross-origin redirect rejection, got %+v", res)
	}

	// 6. Global defaultMaxChars=5, --max-chars 0 overrides to unlimited, and --max-chars 10 short-circuits step 2!
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "config", "set", "--default-max-chars", "5")
	if res.ExitCode != 0 {
		t.Fatalf("config set defaultMaxChars failed: %+v", res)
	}
	twoStepJSON := `{
		"sources": [
			{"id":"s1","upstream":"kb","params":{"step":"s1"}},
			{"id":"s2","upstream":"kb","params":{"step":"s2"}}
		]
	}`
	res = runCLI(t, ectxBin, cwdDir, twoStepJSON, nil, "--data-dir", dataDir, "preset", "set", "two-step", "--file", "-")
	if res.ExitCode != 0 {
		t.Fatalf("preset set two-step failed: %+v", res)
	}

	// Test mixed flag/positional order + --max-chars 0 unlimited override.
	mu.Lock()
	stepHits = nil
	mu.Unlock()
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "get", "--max-chars", "0", "two-step", "--json")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, `"truncated": false`) || !strings.Contains(res.Stdout, `"totalChars": 20`) {
		t.Fatalf("--max-chars 0 failed to override defaultMaxChars: %+v", res)
	}

	// Test budget short-circuit: --max-chars 10 stops after step 1 without calling step 2!
	mu.Lock()
	stepHits = nil
	mu.Unlock()
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "get", "two-step", "--max-chars", "10", "--json")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "BUDGET_SHORT_CIRCUIT") {
		t.Fatalf("expected BUDGET_SHORT_CIRCUIT warning: %+v", res)
	}
	mu.Lock()
	hitsCopy := append([]string(nil), stepHits...)
	mu.Unlock()
	if len(hitsCopy) != 1 || hitsCopy[0] != "s1" {
		t.Fatalf("expected step 2 short-circuited, actual hits: %v", hitsCopy)
	}

	// 7. Preset patch adds tag & source cleanly without wiping existing sources.
	res = runCLI(t, ectxBin, cwdDir, `{"id":"s3","upstream":"kb","params":{"step":"s3"}}`, nil,
		"--data-dir", dataDir, "preset", "patch", "two-step", "--add-tag", "patched", "--add-source-file", "-")
	if res.ExitCode != 0 {
		t.Fatalf("preset patch failed: %+v", res)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "preset", "show", "two-step", "--json")
	if !strings.Contains(res.Stdout, `"s1"`) || !strings.Contains(res.Stdout, `"s3"`) || !strings.Contains(res.Stdout, `"patched"`) {
		t.Fatalf("preset patch missing expected sources/tags: %+v", res)
	}

	// 8. Concurrent write stress test: 10 concurrent preset creations MUST ALL succeed and persist!
	var wg sync.WaitGroup
	errs := make(chan string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			pname := fmt.Sprintf("conc-%02d", idx)
			cmd := exec.Command(ectxBin, "--data-dir", dataDir, "preset", "set", pname, "--upstream", "kb", "--json")
			cmd.Dir = cwdDir
			var out, errB bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &errB
			if err := cmd.Run(); err != nil {
				var ee *exec.ExitError
				code := -1
				if errors.As(err, &ee) {
					code = ee.ExitCode()
				}
				errs <- fmt.Sprintf("%s exit=%d stdout=%s stderr=%s", pname, code, out.String(), errB.String())
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for eMsg := range errs {
		t.Fatalf("concurrent write failure: %s", eMsg)
	}
	res = runCLI(t, ectxBin, cwdDir, "", nil, "--data-dir", dataDir, "preset", "list", "--json")
	for i := 0; i < 10; i++ {
		pname := fmt.Sprintf("conc-%02d", i)
		if !strings.Contains(res.Stdout, pname) {
			t.Fatalf("concurrent preset %s lost!", pname)
		}
	}
}
