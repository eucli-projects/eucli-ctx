package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

func TestHTTPProbeFetchErrorsAndLimits(t *testing.T) {
	var seenReqID, seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenReqID = r.Header.Get(headerRequestID)
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/ecp/v1/probe":
			_ = json.NewEncoder(w).Encode(model.ProbeResponse{
				ProtocolVersion: model.ProtocolVersion,
				OK:              true,
				Provider: &model.ProviderInfo{
					ID:      "mock-http",
					Name:    "Mock HTTP Provider",
					Version: "1.0.0",
				},
			})
		case "/ecp/v1/fetch":
			var req model.FetchRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mode, _ := req.Params["mode"].(string)
			switch mode {
			case "ok":
				_ = json.NewEncoder(w).Encode(model.FetchResponse{
					ProtocolVersion: model.ProtocolVersion,
					OK:              true,
					Items: []model.ContextItem{{
						ID:      "n1",
						Title:   "Spec One",
						Format:  "markdown",
						Content: "hello from http",
					}},
				})
			case "biz-err":
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(model.FetchResponse{
					ProtocolVersion: model.ProtocolVersion,
					OK:              false,
					Error: &model.ProtocolError{
						Code:    "NOTE_NOT_FOUND",
						Message: "note 404 missing",
					},
				})
			case "bad-ver":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"protocolVersion": 99,
					"ok":              true,
					"items":           []any{},
				})
			case "slow":
				time.Sleep(400 * time.Millisecond)
				_ = json.NewEncoder(w).Encode(model.FetchResponse{ProtocolVersion: 1, OK: true})
			case "huge":
				_ = json.NewEncoder(w).Encode(model.FetchResponse{
					ProtocolVersion: 1,
					OK:              true,
					Items:           []model.ContextItem{{Content: strings.Repeat("A", 4096)}},
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := model.DefaultConfig()
	cfg.MaxResponseBytes = 1024
	client := NewClient(cfg)
	u := model.Upstream{
		ID:       "mock-http",
		Kind:     model.UpstreamKindHTTP,
		Endpoint: srv.URL,
		Headers:  map[string]string{"Authorization": "Bearer test-token"},
	}

	probeResp, err := client.Probe(context.Background(), "req-1", u)
	if err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if probeResp.Provider == nil || probeResp.Provider.Name != "Mock HTTP Provider" {
		t.Fatalf("unexpected probe resp: %+v", probeResp)
	}
	if seenReqID != "req-1" || seenAuth != "Bearer test-token" {
		t.Fatalf("missing expected headers: reqId=%q auth=%q", seenReqID, seenAuth)
	}

	// Normal fetch.
	fetchResp, err := client.Fetch(context.Background(), "req-2", u, model.FetchRequest{
		Preset:   "p1",
		SourceID: "s1",
		Params:   map[string]any{"mode": "ok"},
	}, 0)
	if err != nil || len(fetchResp.Items) != 1 || fetchResp.Items[0].Content != "hello from http" {
		t.Fatalf("unexpected fetch resp=%+v err=%v", fetchResp, err)
	}

	// Structured business error on HTTP 404.
	_, err = client.Fetch(context.Background(), "req-3", u, model.FetchRequest{
		Params: map[string]any{"mode": "biz-err"},
	}, 0)
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.UpstreamFailed || appErr.Code != "UPSTREAM_ERROR" || appErr.Details["upstreamCode"] != "NOTE_NOT_FOUND" {
		t.Fatalf("expected UPSTREAM_ERROR NOTE_NOT_FOUND, got %+v", appErr)
	}

	// Protocol version mismatch.
	_, err = client.Fetch(context.Background(), "req-4", u, model.FetchRequest{
		Params: map[string]any{"mode": "bad-ver"},
	}, 0)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.Code != "UPSTREAM_PROTOCOL_ERROR" {
		t.Fatalf("expected UPSTREAM_PROTOCOL_ERROR, got %+v", appErr)
	}

	// Oversized response intercepted.
	_, err = client.Fetch(context.Background(), "req-5", u, model.FetchRequest{
		Params: map[string]any{"mode": "huge"},
	}, 0)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.Code != "UPSTREAM_PROTOCOL_ERROR" {
		t.Fatalf("expected UPSTREAM_PROTOCOL_ERROR for huge body, got %+v", appErr)
	}

	// Timeout reports stage=fetch.
	_, err = client.Fetch(context.Background(), "req-6", u, model.FetchRequest{
		Params: map[string]any{"mode": "slow"},
	}, 80)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.Code != "UPSTREAM_TIMEOUT" || appErr.Details["stage"] != "fetch" {
		t.Fatalf("expected UPSTREAM_TIMEOUT stage=fetch, got %+v", appErr)
	}
}

func TestExecHelperProcess(t *testing.T) {
	if os.Getenv("ECTX_TEST_HELPER") != "1" {
		return
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(2)
	}
	var envelope struct {
		Action string         `json:"action"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		fmt.Fprintln(os.Stderr, "invalid stdin json")
		os.Exit(2)
	}
	if envelope.Action == "probe" {
		_ = json.NewEncoder(os.Stdout).Encode(model.ProbeResponse{
			ProtocolVersion: 1,
			OK:              true,
			Provider:        &model.ProviderInfo{ID: "helper", Name: "Exec Helper", Version: "0.1"},
		})
		os.Exit(0)
	}
	mode, _ := envelope.Params["mode"].(string)
	switch mode {
	case "ok":
		_ = json.NewEncoder(os.Stdout).Encode(model.FetchResponse{
			ProtocolVersion: 1,
			OK:              true,
			Items:           []model.ContextItem{{ID: "e1", Title: "From Exec", Content: "exec payload"}},
		})
		os.Exit(0)
	case "sleep":
		time.Sleep(5 * time.Second)
		os.Exit(0)
	case "spam":
		fmt.Fprint(os.Stdout, strings.Repeat("X", 8192))
		os.Exit(0)
	case "stderr-flood":
		// Write >128KB to stderr (exceeding OS 64KB pipe buffer) before writing valid stdout JSON.
		fmt.Fprint(os.Stderr, strings.Repeat("E", 160*1024))
		_ = json.NewEncoder(os.Stdout).Encode(model.FetchResponse{
			ProtocolVersion: 1,
			OK:              true,
			Items:           []model.ContextItem{{ID: "sf1", Content: "survived stderr flood"}},
		})
		os.Exit(0)
	case "crash":
		fmt.Fprintln(os.Stderr, "boom diagnostic detail")
		os.Exit(7)
	default:
		_ = json.NewEncoder(os.Stdout).Encode(model.FetchResponse{
			ProtocolVersion: 1,
			OK:              false,
			Error:           &model.ProtocolError{Code: "BAD_MODE", Message: "unknown mode"},
		})
		os.Exit(1)
	}
}

func TestExecProbeFetchTimeoutAndLimit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultConfig()
	cfg.MaxResponseBytes = 2048
	client := NewClient(cfg)

	u := model.Upstream{
		ID:      "mock-exec",
		Kind:    model.UpstreamKindExec,
		Command: exe,
		Args:    []string{"-test.run=TestExecHelperProcess"},
		Env:     map[string]string{"ECTX_TEST_HELPER": "1"},
	}

	probeResp, err := client.Probe(context.Background(), "exec-1", u)
	if err != nil || probeResp.Provider == nil || probeResp.Provider.Name != "Exec Helper" {
		t.Fatalf("exec probe failed: resp=%+v err=%v", probeResp, err)
	}

	fetchResp, err := client.Fetch(context.Background(), "exec-2", u, model.FetchRequest{
		Params: map[string]any{"mode": "ok"},
	}, 0)
	if err != nil || len(fetchResp.Items) != 1 || fetchResp.Items[0].Content != "exec payload" {
		t.Fatalf("exec fetch failed: resp=%+v err=%v", fetchResp, err)
	}

	// Non-zero exit with valid ECP error envelope surfaces upstream error code.
	_, err = client.Fetch(context.Background(), "exec-3", u, model.FetchRequest{
		Params: map[string]any{"mode": "other"},
	}, 0)
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.Code != "UPSTREAM_ERROR" || appErr.Details["upstreamCode"] != "BAD_MODE" {
		t.Fatalf("expected BAD_MODE error, got %+v", appErr)
	}

	// Crash without JSON envelope captures stderr diagnostic.
	_, err = client.Fetch(context.Background(), "exec-4", u, model.FetchRequest{
		Params: map[string]any{"mode": "crash"},
	}, 0)
	if err == nil || !strings.Contains(err.Error(), "boom diagnostic detail") {
		t.Fatalf("expected stderr diagnostic in error, got %v", err)
	}

	// Oversized stdout intercepted.
	_, err = client.Fetch(context.Background(), "exec-5", u, model.FetchRequest{
		Params: map[string]any{"mode": "spam"},
	}, 0)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.Code != "UPSTREAM_PROTOCOL_ERROR" {
		t.Fatalf("expected UPSTREAM_PROTOCOL_ERROR for spam, got %+v", appErr)
	}

	// Large stderr flood (>128KB) must NOT deadlock child process.
	fetchFlood, err := client.Fetch(context.Background(), "exec-flood", u, model.FetchRequest{
		Params: map[string]any{"mode": "stderr-flood"},
	}, 3000)
	if err != nil || len(fetchFlood.Items) != 1 || fetchFlood.Items[0].Content != "survived stderr flood" {
		t.Fatalf("stderr flood caused failure or deadlock: resp=%+v err=%v", fetchFlood, err)
	}

	// Hanging child process killed promptly on timeout.
	started := time.Now()
	_, err = client.Fetch(context.Background(), "exec-6", u, model.FetchRequest{
		Params: map[string]any{"mode": "sleep"},
	}, 150)
	elapsed := time.Since(started)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.Code != "UPSTREAM_TIMEOUT" || appErr.Details["stage"] != "fetch" {
		t.Fatalf("expected UPSTREAM_TIMEOUT stage=fetch, got %+v", appErr)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("hanging process was not terminated promptly: elapsed=%v", elapsed)
	}
}
