package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/protocol"
)

func (e *runtimeEnv) runUpstream(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("upstream 需要子命令：list / show / set / remove / probe（运行 `ectx help upstream` 查看用法）")
	}
	switch args[0] {
	case "list":
		return e.runUpstreamList(args[1:])
	case "show":
		return e.runUpstreamShow(args[1:])
	case "set":
		return e.runUpstreamSet(args[1:])
	case "remove":
		return e.runUpstreamRemove(args[1:])
	case "probe":
		return e.runUpstreamProbe(context.Background(), args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 upstream 子命令 %q（可用：list / show / set / remove / probe）", args[0]))
	}
}

func (e *runtimeEnv) runUpstreamList(args []string) error {
	if len(args) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("upstream list 不接受多余参数：%v", args))
	}
	st, err := e.openStore()
	if err != nil {
		return err
	}
	items, storeVer, err := st.LoadUpstreams()
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(items))
	for id := range items {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	redacted := make([]model.Upstream, 0, len(ids))
	for _, id := range ids {
		redacted = append(redacted, items[id].RedactedCopy())
	}

	if e.globals.jsonOutput {
		return e.emitJSON("upstream list", map[string]any{
			"storeVersion": storeVer,
			"count":        len(redacted),
			"upstreams":    redacted,
		})
	}
	if len(redacted) == 0 {
		e.outln("尚未注册任何上游（使用 `ectx upstream set` 注册）。")
		return nil
	}
	for _, u := range redacted {
		target := u.Endpoint
		if u.Kind == model.UpstreamKindExec {
			target = u.Command
			if len(u.Args) > 0 {
				target += " " + strings.Join(u.Args, " ")
			}
		}
		line := fmt.Sprintf("- %s [%s] v%d -> %s", u.ID, u.Kind, u.Version, target)
		if u.Description != "" {
			line += " ｜ " + u.Description
		}
		e.outln(line)
	}
	return nil
}

func (e *runtimeEnv) runUpstreamShow(args []string) error {
	if len(args) != 1 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("upstream show 需要唯一参数：<上游ID>")
	}
	st, err := e.openStore()
	if err != nil {
		return err
	}
	u, err := st.GetUpstream(args[0])
	if err != nil {
		return err
	}
	safe := u.RedactedCopy()
	if e.globals.jsonOutput {
		return e.emitJSON("upstream show", map[string]any{"upstream": safe})
	}
	e.printUpstreamDetail(safe)
	return nil
}

func (e *runtimeEnv) printUpstreamDetail(safe model.Upstream) {
	e.outf("上游：%s（版本：%d）\n", safe.ID, safe.Version)
	e.outf("类型：%s\n", safe.Kind)
	if safe.Description != "" {
		e.outf("说明：%s\n", safe.Description)
	}
	if safe.Kind == model.UpstreamKindHTTP {
		e.outf("地址：%s\n", safe.Endpoint)
		if len(safe.Headers) > 0 {
			e.outln("请求头（敏感项已脱敏）：")
			for _, k := range sortedMapKeys(safe.Headers) {
				e.outf("  %s: %s\n", k, safe.Headers[k])
			}
		}
	} else {
		e.outf("命令：%s\n", safe.Command)
		if len(safe.Args) > 0 {
			e.outf("参数：%v\n", safe.Args)
		}
		if safe.WorkDir != "" {
			e.outf("工作目录：%s\n", safe.WorkDir)
		}
		if len(safe.Env) > 0 {
			e.outln("环境变量（敏感项已脱敏）：")
			for _, k := range sortedMapKeys(safe.Env) {
				e.outf("  %s=%s\n", k, safe.Env[k])
			}
		}
	}
	if safe.ConnectTimeoutMs > 0 {
		e.outf("connectTimeoutMs：%d\n", safe.ConnectTimeoutMs)
	}
	if safe.ProbeTimeoutMs > 0 {
		e.outf("probeTimeoutMs：%d\n", safe.ProbeTimeoutMs)
	}
	if safe.FetchTimeoutMs > 0 {
		e.outf("fetchTimeoutMs：%d\n", safe.FetchTimeoutMs)
	}
	if safe.UpdatedAt != "" {
		e.outf("更新时间：%s\n", safe.UpdatedAt)
	}
}

type upstreamSetOpts struct {
	specFile        string
	usedInlineFlags bool
	expectedVersion *int64
	dryRun          bool
	upstream        model.Upstream
}

func parseUpstreamSetFlags(id string, args []string) (upstreamSetOpts, error) {
	opts := upstreamSetOpts{upstream: model.Upstream{ID: id}}
	for i := 0; i < len(args); i++ {
		if err := applyUpstreamSetFlag(args, &i, &opts); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func applyUpstreamSetFlag(args []string, idx *int, opts *upstreamSetOpts) error {
	name, inline, hasInline := splitFlagToken(args[*idx])
	if name == "--dry-run" {
		opts.dryRun = true
		return nil
	}
	raw, err := resolveFlagVal(args, idx, name, inline, hasInline)
	if err != nil {
		return err
	}
	switch name {
	case "--spec-file":
		opts.specFile = raw
	case "--expected-version":
		v, err := parseInt64Flag(name, raw)
		if err != nil {
			return err
		}
		opts.expectedVersion = &v
	case "--connect-timeout-ms", "--probe-timeout-ms", "--fetch-timeout-ms":
		v, err := parseIntFlag(name, raw)
		if err != nil {
			return err
		}
		assignUpstreamTimeout(name, v, &opts.upstream)
		opts.usedInlineFlags = true
	default:
		return applyUpstreamInlineFlag(name, raw, opts)
	}
	return nil
}

func assignUpstreamTimeout(flagName string, v int, u *model.Upstream) {
	switch flagName {
	case "--connect-timeout-ms":
		u.ConnectTimeoutMs = v
	case "--probe-timeout-ms":
		u.ProbeTimeoutMs = v
	case "--fetch-timeout-ms":
		u.FetchTimeoutMs = v
	}
}

func applyUpstreamInlineFlag(name, raw string, opts *upstreamSetOpts) error {
	u := &opts.upstream
	switch name {
	case "--kind":
		u.Kind = strings.ToLower(strings.TrimSpace(raw))
	case "--desc":
		u.Description = raw
	case "--endpoint":
		u.Endpoint = raw
	case "--header":
		k, v, err := parseKeyValue(name, raw)
		if err != nil {
			return err
		}
		if u.Headers == nil {
			u.Headers = make(map[string]string)
		}
		u.Headers[k] = v
	case "--command":
		u.Command = raw
	case "--arg":
		u.Args = append(u.Args, raw)
	case "--env":
		k, v, err := parseKeyValue(name, raw)
		if err != nil {
			return err
		}
		if u.Env == nil {
			u.Env = make(map[string]string)
		}
		u.Env[k] = v
	case "--work-dir":
		u.WorkDir = raw
	default:
		return exitcode.InvalidArg(fmt.Sprintf("upstream set 未知选项或参数：%s", name))
	}
	opts.usedInlineFlags = true
	return nil
}

func (e *runtimeEnv) runUpstreamSet(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("upstream set 需要位置参数：<上游ID>")
	}
	id := args[0]
	opts, err := parseUpstreamSetFlags(id, args[1:])
	if err != nil {
		return err
	}
	if opts.specFile != "" && opts.usedInlineFlags {
		return exitcode.InvalidArg("upstream set 中 --spec-file 与行内配置选项互斥，请二选一")
	}

	u := opts.upstream
	if opts.specFile != "" {
		raw, err := e.readInputSource(opts.specFile)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return exitcode.InvalidArg(fmt.Sprintf("解析 --spec-file JSON 失败：%v", err))
		}
		if u.ID != "" && u.ID != id {
			return exitcode.Validation(fmt.Sprintf("命令行上游 ID %q 与 --spec-file 中的 id %q 不一致", id, u.ID))
		}
		u.ID = id
		u.Kind = strings.ToLower(strings.TrimSpace(u.Kind))
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, created, err := st.SetUpstream(u, opts.expectedVersion, opts.dryRun)
	if err != nil {
		return err
	}
	safe := saved.RedactedCopy()
	action, actionCN := "updated", "更新"
	if created {
		action, actionCN = "created", "新增"
	}

	if e.globals.jsonOutput {
		return e.emitJSON("upstream set", map[string]any{"dryRun": opts.dryRun, "action": action, "upstream": safe})
	}
	if opts.dryRun {
		e.outf("[预演] 将%s上游 %s [%s]（目标版本：%d），未写入磁盘。\n", actionCN, safe.ID, safe.Kind, safe.Version)
		return nil
	}
	e.outf("已%s上游 %s [%s]（版本：%d）。\n", actionCN, safe.ID, safe.Kind, safe.Version)
	return nil
}

func (e *runtimeEnv) runUpstreamRemove(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("upstream remove 需要位置参数：<上游ID>")
	}
	id := args[0]
	rest := args[1:]

	var (
		expectedVersion *int64
		force           bool
		dryRun          bool
	)
	for i := 0; i < len(rest); i++ {
		name, inline, hasInline := splitFlagToken(rest[i])
		switch name {
		case "--force":
			force = true
		case "--dry-run":
			dryRun = true
		case "--expected-version":
			raw, err := resolveFlagVal(rest, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseInt64Flag(name, raw)
			if err != nil {
				return err
			}
			expectedVersion = &v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("upstream remove 未知选项或参数：%s", rest[i]))
		}
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	removed, err := st.RemoveUpstream(id, expectedVersion, force, dryRun)
	if err != nil {
		return err
	}
	safe := removed.RedactedCopy()
	if e.globals.jsonOutput {
		return e.emitJSON("upstream remove", map[string]any{"dryRun": dryRun, "removed": safe, "forced": force})
	}
	if dryRun {
		e.outf("[预演] 将删除上游 %s（当前版本：%d），未写入磁盘。\n", safe.ID, safe.Version)
		return nil
	}
	e.outf("已删除上游 %s（原版本：%d）。\n", safe.ID, safe.Version)
	return nil
}

type probeEntry struct {
	Upstream     string              `json:"upstream"`
	Kind         string              `json:"kind"`
	OK           bool                `json:"ok"`
	Provider     *model.ProviderInfo `json:"provider,omitempty"`
	Capabilities *model.Capabilities `json:"capabilities,omitempty"`
	Error        *exitcode.AppError  `json:"error,omitempty"`
}

func (e *runtimeEnv) runUpstreamProbe(ctx context.Context, args []string) error {
	probeAll, targetID, err := parseTargetOrAll(args, "upstream probe", "上游ID")
	if err != nil {
		return err
	}
	if !probeAll && targetID == "" {
		return exitcode.InvalidArg("upstream probe 需要指定 <上游ID> 或 --all")
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	client := protocol.NewClient(cfg)
	reqID := protocol.NewRequestID()

	if !probeAll {
		u, err := st.GetUpstream(targetID)
		if err != nil {
			return err
		}
		resp, err := client.Probe(ctx, reqID, u)
		if err != nil {
			return err
		}
		if e.globals.jsonOutput {
			return e.emitJSON("upstream probe", map[string]any{
				"requestId":    reqID,
				"upstream":     u.ID,
				"kind":         u.Kind,
				"provider":     resp.Provider,
				"capabilities": resp.Capabilities,
			})
		}
		printProbeOK(e, u, resp)
		return nil
	}

	return e.probeAllUpstreams(ctx, st, client, reqID)
}

func (e *runtimeEnv) probeAllUpstreams(ctx context.Context, st interface {
	LoadUpstreams() (map[string]model.Upstream, int64, error)
}, client *protocol.Client, reqID string) error {
	items, _, err := st.LoadUpstreams()
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(items))
	for id := range items {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	entries := make([]probeEntry, 0, len(ids))
	failedCount := 0
	for _, id := range ids {
		u := items[id]
		resp, err := client.Probe(ctx, reqID, u)
		if err != nil {
			failedCount++
			entries = append(entries, probeEntry{Upstream: u.ID, Kind: u.Kind, OK: false, Error: exitcode.FromError(err)})
			continue
		}
		entries = append(entries, probeEntry{Upstream: u.ID, Kind: u.Kind, OK: true, Provider: resp.Provider, Capabilities: resp.Capabilities})
	}

	if e.globals.jsonOutput {
		if failedCount > 0 {
			return exitcode.UpstreamErr("UPSTREAM_PROBE_FAILED", fmt.Sprintf("共探测 %d 个上游，其中 %d 个失败", len(entries), failedCount), nil).
				WithDetail("requestId", reqID).WithDetail("results", entries)
		}
		return e.emitJSON("upstream probe", map[string]any{"requestId": reqID, "count": len(entries), "results": entries})
	}

	if len(entries) == 0 {
		e.outln("尚未注册任何上游。")
		return nil
	}
	for _, entry := range entries {
		e.printProbeSummaryLine(entry)
	}
	if failedCount > 0 {
		return exitcode.UpstreamErr("UPSTREAM_PROBE_FAILED", fmt.Sprintf("共探测 %d 个上游，其中 %d 个失败", len(entries), failedCount), nil)
	}
	return nil
}

func (e *runtimeEnv) printProbeSummaryLine(entry probeEntry) {
	if !entry.OK {
		e.outf("[FAIL] %s [%s] -> [%s] %s\n", entry.Upstream, entry.Kind, entry.Error.Code, entry.Error.Message)
		return
	}
	name := entry.Upstream
	if entry.Provider != nil && entry.Provider.Name != "" {
		name = entry.Provider.Name
		if entry.Provider.Version != "" {
			name += " " + entry.Provider.Version
		}
	}
	e.outf("[OK]   %s [%s] -> %s\n", entry.Upstream, entry.Kind, name)
}

func printProbeOK(e *runtimeEnv, u model.Upstream, resp *model.ProbeResponse) {
	e.outf("探活成功：%s [%s]（ECP v%d）\n", u.ID, u.Kind, resp.ProtocolVersion)
	if resp.Provider != nil {
		if resp.Provider.Name != "" {
			e.outf("提供方：%s", resp.Provider.Name)
			if resp.Provider.Version != "" {
				e.outf("（%s）", resp.Provider.Version)
			}
			e.outln()
		}
		if resp.Provider.Description != "" {
			e.outf("简介：%s\n", resp.Provider.Description)
		}
	}
	if resp.Capabilities != nil && len(resp.Capabilities.ParamHints) > 0 {
		e.outln("参数提示：")
		for _, h := range resp.Capabilities.ParamHints {
			reqMark := "可选"
			if h.Required {
				reqMark = "必填"
			}
			e.outf("  - %s (%s, %s)：%s\n", h.Name, h.Type, reqMark, h.Description)
		}
	}
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
