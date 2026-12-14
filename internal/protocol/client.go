package protocol

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

const (
	probePathSuffix = "/ecp/v1/probe"
	fetchPathSuffix = "/ecp/v1/fetch"

	headerVersion   = "X-ECP-Version"
	headerRequestID = "X-ECP-Request-Id"
	headerTimeoutMs = "X-ECP-Timeout-Ms"
)

// Client executes ECP v1 probe and fetch requests across http and exec transports.
type Client struct {
	Config model.Config
}

func NewClient(cfg model.Config) *Client {
	return &Client{Config: cfg}
}

// NewRequestID produces a correlation trace ID shared across a single CLI run.
func NewRequestID() string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("ectx-%s-%s", time.Now().UTC().Format("20060102150405"), hex.EncodeToString(buf[:]))
}

func (c *Client) effectiveConnectTimeout(u model.Upstream) time.Duration {
	ms := c.Config.ConnectTimeoutMs
	if u.ConnectTimeoutMs > 0 {
		ms = u.ConnectTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

func (c *Client) effectiveProbeTimeout(u model.Upstream) time.Duration {
	ms := c.Config.ProbeTimeoutMs
	if u.ProbeTimeoutMs > 0 {
		ms = u.ProbeTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

func (c *Client) effectiveFetchTimeout(u model.Upstream, overrideMs int) time.Duration {
	ms := c.Config.FetchTimeoutMs
	if u.FetchTimeoutMs > 0 {
		ms = u.FetchTimeoutMs
	}
	if overrideMs > 0 {
		ms = overrideMs
	}
	return time.Duration(ms) * time.Millisecond
}

func (c *Client) Probe(ctx context.Context, reqID string, u model.Upstream) (*model.ProbeResponse, error) {
	timeout := c.effectiveProbeTimeout(u)
	req := model.ProbeRequest{
		ProtocolVersion: model.ProtocolVersion,
		Action:          "probe",
		RequestID:       reqID,
		TimeoutMs:       int(timeout.Milliseconds()),
	}

	var body []byte
	var err error
	switch u.Kind {
	case model.UpstreamKindHTTP:
		body, err = c.doHTTP(ctx, u, http.MethodGet, probePathSuffix, nil, reqID, "probe", timeout)
	case model.UpstreamKindExec:
		payload, mErr := json.Marshal(req)
		if mErr != nil {
			return nil, exitcode.InternalErr("序列化 probe 请求失败", mErr)
		}
		body, err = c.doExec(ctx, u, payload, "probe", timeout)
	default:
		return nil, exitcode.Validation(fmt.Sprintf("不支持的上游类型 %q", u.Kind))
	}
	if err != nil {
		return nil, err
	}

	var resp model.ProbeResponse
	if err := decodeEnvelope(body, u.ID, "probe", &resp); err != nil {
		return nil, err
	}
	if err := validateProtocolResponse(resp.ProtocolVersion, resp.OK, resp.Error, u.ID, "probe"); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) Fetch(ctx context.Context, reqID string, u model.Upstream, req model.FetchRequest, timeoutOverrideMs int) (*model.FetchResponse, error) {
	timeout := c.effectiveFetchTimeout(u, timeoutOverrideMs)
	req.ProtocolVersion = model.ProtocolVersion
	req.Action = "fetch"
	req.RequestID = reqID
	req.TimeoutMs = int(timeout.Milliseconds())
	if req.Params == nil {
		req.Params = map[string]any{}
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return nil, exitcode.InternalErr("序列化 fetch 请求失败", err)
	}

	var body []byte
	switch u.Kind {
	case model.UpstreamKindHTTP:
		body, err = c.doHTTP(ctx, u, http.MethodPost, fetchPathSuffix, payload, reqID, "fetch", timeout)
	case model.UpstreamKindExec:
		body, err = c.doExec(ctx, u, payload, "fetch", timeout)
	default:
		return nil, exitcode.Validation(fmt.Sprintf("不支持的上游类型 %q", u.Kind))
	}
	if err != nil {
		return nil, err
	}

	var resp model.FetchResponse
	if err := decodeEnvelope(body, u.ID, "fetch", &resp); err != nil {
		return nil, err
	}
	if err := validateProtocolResponse(resp.ProtocolVersion, resp.OK, resp.Error, u.ID, "fetch"); err != nil {
		return nil, err
	}
	if resp.Items == nil {
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 返回成功响应但缺少必填数组字段 items（fetch）", u.ID),
			nil,
		).WithDetail("upstream", u.ID).WithDetail("stage", "fetch")
	}
	return &resp, nil
}

func (c *Client) doHTTP(
	parentCtx context.Context,
	u model.Upstream,
	method string,
	pathSuffix string,
	payload []byte,
	reqID string,
	stage string,
	stageTimeout time.Duration,
) ([]byte, error) {
	connectTimeout := c.effectiveConnectTimeout(u)
	ctx, cancel := context.WithTimeout(parentCtx, stageTimeout)
	defer cancel()

	var connectTimedOut atomic.Bool
	dialer := &net.Dialer{Timeout: connectTimeout}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(dCtx, network, addr)
			if err != nil {
				var netErr net.Error
				if errors.As(err, &netErr) && netErr.Timeout() && ctx.Err() == nil {
					connectTimedOut.Store(true)
				}
			}
			return conn, err
		},
		TLSHandshakeTimeout: connectTimeout,
	}
	defer transport.CloseIdleConnections()

	targetURL := strings.TrimRight(u.Endpoint, "/") + pathSuffix
	originURL, _ := url.Parse(targetURL)

	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if originURL == nil || !sameOrigin(originURL, req.URL) {
				return fmt.Errorf("禁止跨源 HTTP 重定向至 %s（防止凭据与请求体泄漏）", model.SanitizeURL(req.URL.String()))
			}
			if len(via) >= 5 {
				return fmt.Errorf("HTTP 重定向次数过多")
			}
			return nil
		},
	}

	var bodyReader io.Reader
	if payload != nil {
		bodyReader = bytes.NewReader(payload)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, exitcode.UpstreamErr("UPSTREAM_UNREACHABLE", fmt.Sprintf("上游 %q 构造 HTTP 请求失败：%v", u.ID, err), err)
	}
	httpReq.Header.Set("Accept", "application/json")
	if payload != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set(headerVersion, strconv.Itoa(model.ProtocolVersion))
	httpReq.Header.Set(headerRequestID, reqID)
	httpReq.Header.Set(headerTimeoutMs, strconv.FormatInt(stageTimeout.Milliseconds(), 10))
	for k, v := range u.Headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := httpClient.Do(httpReq)
	if err != nil {
		if connectTimedOut.Load() {
			return nil, exitcode.UpstreamErr(
				"UPSTREAM_TIMEOUT",
				fmt.Sprintf("上游 %q 在 connect 阶段超时（阈值 %dms）", u.ID, connectTimeout.Milliseconds()),
				err,
			).WithDetail("upstream", u.ID).WithDetail("stage", "connect").WithDetail("timeoutMs", connectTimeout.Milliseconds())
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, exitcode.UpstreamErr(
				"UPSTREAM_TIMEOUT",
				fmt.Sprintf("上游 %q 在 %s 阶段超时（阈值 %dms）", u.ID, stage, stageTimeout.Milliseconds()),
				err,
			).WithDetail("upstream", u.ID).WithDetail("stage", stage).WithDetail("timeoutMs", stageTimeout.Milliseconds())
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) && strings.Contains(urlErr.Error(), "禁止跨源 HTTP 重定向") {
			return nil, exitcode.UpstreamErr(
				"UPSTREAM_PROTOCOL_ERROR",
				fmt.Sprintf("上游 %q（%s）：%v", u.ID, stage, urlErr.Err),
				err,
			).WithDetail("upstream", u.ID).WithDetail("stage", stage)
		}
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_UNREACHABLE",
			fmt.Sprintf("上游 %q 无法连通（%s）：%v", u.ID, model.SanitizeURL(targetURL), sanitizeError(err)),
			err,
		).WithDetail("upstream", u.ID).WithDetail("stage", stage)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := readBounded(resp.Body, c.Config.MaxResponseBytes, u.ID, stage)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, exitcode.UpstreamErr(
				"UPSTREAM_TIMEOUT",
				fmt.Sprintf("上游 %q 在 %s 阶段读取响应超时（阈值 %dms）", u.ID, stage, stageTimeout.Milliseconds()),
				err,
			).WithDetail("upstream", u.ID).WithDetail("stage", stage).WithDetail("timeoutMs", stageTimeout.Milliseconds())
		}
		return nil, err
	}

	if resp.StatusCode >= 400 {
		if isECPErrorEnvelope(body) {
			return body, nil
		}
		snippet := truncateDiagnostic(strings.TrimSpace(string(body)), 512)
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_ERROR",
			fmt.Sprintf("上游 %q 返回 HTTP %d（%s）：%s", u.ID, resp.StatusCode, stage, snippet),
			nil,
		).WithDetail("upstream", u.ID).WithDetail("httpStatus", resp.StatusCode)
	}
	return body, nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Sprintf("%s %q: %v", urlErr.Op, model.SanitizeURL(urlErr.URL), urlErr.Err)
	}
	return err.Error()
}

func (c *Client) doExec(
	parentCtx context.Context,
	u model.Upstream,
	payload []byte,
	stage string,
	stageTimeout time.Duration,
) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parentCtx, stageTimeout)
	defer cancel()

	cmd := exec.Command(u.Command, u.Args...)
	prepareCmd(cmd)
	if strings.TrimSpace(u.WorkDir) != "" {
		cmd.Dir = u.WorkDir
	}
	if len(u.Env) > 0 {
		env := os.Environ()
		for k, v := range u.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}

	cmd.Stdin = bytes.NewReader(append(payload, '\n'))
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, exitcode.UpstreamErr("UPSTREAM_UNREACHABLE", fmt.Sprintf("上游 %q 创建 stdout 管道失败：%v", u.ID, err), err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, exitcode.UpstreamErr("UPSTREAM_UNREACHABLE", fmt.Sprintf("上游 %q 创建 stderr 管道失败：%v", u.ID, err), err)
	}

	if err := cmd.Start(); err != nil {
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_UNREACHABLE",
			fmt.Sprintf("上游 %q 启动命令 %q 失败：%v", u.ID, u.Command, err),
			err,
		).WithDetail("upstream", u.ID).WithDetail("stage", stage)
	}

	guard := attachProcessGuard(cmd)
	defer guard.Close()

	doneCh := make(chan struct{})
	defer close(doneCh)
	go func() {
		select {
		case <-ctx.Done():
			guard.TerminateTree()
		case <-doneCh:
		}
	}()

	type readRes struct {
		data []byte
		err  error
	}
	outCh := make(chan readRes, 1)
	errCh := make(chan readRes, 1)

	go func() {
		data, rErr := readBounded(stdoutPipe, c.Config.MaxResponseBytes, u.ID, stage)
		if rErr != nil {
			guard.TerminateTree()
		}
		outCh <- readRes{data: data, err: rErr}
	}()
	go func() {
		// Capture up to MaxStderrDiagnosticBytes and always drain the rest so child never deadlocks on pipe buffer.
		data, rErr := io.ReadAll(io.LimitReader(stderrPipe, model.MaxStderrDiagnosticBytes+1))
		_, _ = io.Copy(io.Discard, stderrPipe)
		errCh <- readRes{data: data, err: rErr}
	}()

	outRes := <-outCh
	errRes := <-errCh
	waitErr := cmd.Wait()

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_TIMEOUT",
			fmt.Sprintf("上游 %q 在 %s 阶段超时（阈值 %dms），已终止子进程树", u.ID, stage, stageTimeout.Milliseconds()),
			ctx.Err(),
		).WithDetail("upstream", u.ID).WithDetail("stage", stage).WithDetail("timeoutMs", stageTimeout.Milliseconds())
	}
	if outRes.err != nil {
		return nil, outRes.err
	}

	stderrText := truncateDiagnostic(strings.TrimSpace(string(errRes.data)), model.MaxStderrDiagnosticBytes)
	if waitErr != nil {
		if isECPErrorEnvelope(outRes.data) {
			return outRes.data, nil
		}
		msg := fmt.Sprintf("上游 %q 子进程退出失败（%s）：%v", u.ID, stage, waitErr)
		if stderrText != "" {
			msg += "；stderr: " + stderrText
		}
		return nil, exitcode.UpstreamErr("UPSTREAM_ERROR", msg, waitErr).
			WithDetail("upstream", u.ID).
			WithDetail("stage", stage)
	}
	return outRes.data, nil
}

func readBounded(r io.Reader, maxBytes int64, upstreamID, stage string) ([]byte, error) {
	limited := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_UNREACHABLE",
			fmt.Sprintf("读取上游 %q 响应失败（%s）：%v", upstreamID, stage, err),
			err,
		)
	}
	if int64(len(data)) > maxBytes {
		return nil, exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 响应体超过上限 %d 字节（%s）", upstreamID, maxBytes, stage),
			nil,
		).WithDetail("upstream", upstreamID).WithDetail("maxResponseBytes", maxBytes)
	}
	return data, nil
}

func isECPErrorEnvelope(body []byte) bool {
	var probe struct {
		ProtocolVersion int                  `json:"protocolVersion"`
		OK              bool                 `json:"ok"`
		Error           *model.ProtocolError `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(body), &probe); err != nil {
		return false
	}
	return probe.ProtocolVersion == model.ProtocolVersion && !probe.OK && probe.Error != nil
}

func decodeEnvelope(body []byte, upstreamID, stage string, dst any) error {
	if !utf8.Valid(body) {
		return exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 响应包含非法 UTF-8 字节序列（%s）", upstreamID, stage),
			nil,
		).WithDetail("upstream", upstreamID).WithDetail("stage", stage)
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 返回了空响应（%s）", upstreamID, stage),
			nil,
		).WithDetail("upstream", upstreamID).WithDetail("stage", stage)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(dst); err != nil {
		return exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 返回非法 JSON（%s）：%v", upstreamID, stage, err),
			err,
		).WithDetail("upstream", upstreamID).WithDetail("stage", stage)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 响应 JSON 尾部存在多余数据（%s）", upstreamID, stage),
			nil,
		).WithDetail("upstream", upstreamID).WithDetail("stage", stage)
	}
	return nil
}

func validateProtocolResponse(version int, ok bool, protoErr *model.ProtocolError, upstreamID, stage string) error {
	if version != model.ProtocolVersion {
		return exitcode.UpstreamErr(
			"UPSTREAM_PROTOCOL_ERROR",
			fmt.Sprintf("上游 %q 协议版本不兼容（%s）：期望 %d，实际 %d", upstreamID, stage, model.ProtocolVersion, version),
			nil,
		).WithDetail("upstream", upstreamID).WithDetail("expectedProtocolVersion", model.ProtocolVersion).WithDetail("actualProtocolVersion", version)
	}
	if !ok {
		if protoErr == nil {
			return exitcode.UpstreamErr(
				"UPSTREAM_PROTOCOL_ERROR",
				fmt.Sprintf("上游 %q 返回 ok=false 但缺少 error 对象（%s）", upstreamID, stage),
				nil,
			).WithDetail("upstream", upstreamID).WithDetail("stage", stage)
		}
		code := strings.TrimSpace(protoErr.Code)
		if code == "" {
			code = "UPSTREAM_ERROR"
		}
		msg := strings.TrimSpace(protoErr.Message)
		if msg == "" {
			msg = "上游未提供错误说明"
		}
		return exitcode.UpstreamErr(
			"UPSTREAM_ERROR",
			fmt.Sprintf("上游 %q 返回错误 [%s]：%s", upstreamID, code, msg),
			nil,
		).WithDetail("upstream", upstreamID).
			WithDetail("upstreamCode", code).
			WithDetail("retryable", protoErr.Retryable)
	}
	return nil
}

func truncateDiagnostic(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "...(truncated)"
}
