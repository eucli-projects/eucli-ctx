package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"eucli-ctx/internal/datadir"
	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/graph"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/placeholder"
)

const (
	configFileName = "config.json"
	portalFileName = "portal.json"
	indexFileName  = "index.json"
	presetsDirName = "presets"
)

// Store provides atomic, lock-serialized JSON persistence and an auto-synced derived index.
type Store struct {
	DataDir string
}

// IndexVerifyResult summarizes whether index.json matches the authoritative preset files.
type IndexVerifyResult struct {
	InSync  bool     `json:"inSync"`
	Issues  []string `json:"issues,omitempty"`
	Presets int      `json:"presets"`
	Indexed int      `json:"indexed"`
}

// WriteOptions controls optimistic concurrency, dry-run planning, and force overrides.
type WriteOptions struct {
	ExpectedVersion *uint64
	DryRun          bool
	Force           bool
}

// PresetPatch describes incremental updates applied to an existing preset.
type PresetPatch struct {
	Description         *string
	Content             *string
	Command             *string
	Args                *[]string
	AddEnv              map[string]string
	RemoveEnv           []string
	AddTags             []string
	RemoveTags          []string
	WorkDir             *string
	TimeoutMs           *int
	TrimTrailingNewline *bool
}

// New creates a Store rooted at dataDir.
func New(dataDir string) *Store {
	return &Store{DataDir: dataDir}
}

func (s *Store) resolved() datadir.Resolved {
	return datadir.Resolved{Path: s.DataDir, Source: "store"}
}

func (s *Store) configPath() string { return filepath.Join(s.DataDir, configFileName) }
func (s *Store) portalPath() string { return filepath.Join(s.DataDir, portalFileName) }
func (s *Store) indexPath() string  { return filepath.Join(s.DataDir, indexFileName) }
func (s *Store) presetsDir() string { return filepath.Join(s.DataDir, presetsDirName) }
func (s *Store) presetPath(id string) string {
	return filepath.Join(s.presetsDir(), id+".json")
}

// LoadConfig reads config.json or returns clean defaults if not yet initialized.
func (s *Store) LoadConfig() (model.Config, error) {
	raw, err := os.ReadFile(s.configPath())
	if err != nil {
		if os.IsNotExist(err) {
			return model.DefaultConfig(), nil
		}
		return model.Config{}, exitcode.ConfigErr("CONFIG_READ_FAILED", fmt.Sprintf("读取配置失败：%v", err), err)
	}
	cfg := model.DefaultConfig()
	if err := decodeStrictJSON(raw, &cfg); err != nil {
		return model.Config{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("配置 JSON 解析失败：%v", err), err)
	}
	if err := cfg.Validate(); err != nil {
		return model.Config{}, exitcode.ConfigErr("CONFIG_INVALID", err.Error(), err)
	}
	return cfg, nil
}

// SaveConfig validates and atomically writes config.json.
func (s *Store) SaveConfig(cfg model.Config, dryRun bool) (model.Config, error) {
	cfg.SchemaVersion = model.SchemaVersion
	if err := cfg.Validate(); err != nil {
		return model.Config{}, exitcode.Validation(err.Error())
	}
	if dryRun {
		return cfg, nil
	}
	err := s.resolved().WithWriteLock(func() error {
		return writeJSONAtomic(s.configPath(), cfg)
	})
	if err != nil {
		return model.Config{}, err
	}
	return cfg, nil
}

// ResetConfig restores default portable configuration.
func (s *Store) ResetConfig(dryRun bool) (model.Config, error) {
	return s.SaveConfig(model.DefaultConfig(), dryRun)
}

// LoadPortal reads the user-maintained top-level portal document (empty version 0 if absent).
func (s *Store) LoadPortal() (model.Portal, error) {
	raw, err := os.ReadFile(s.portalPath())
	if err != nil {
		if os.IsNotExist(err) {
			return model.Portal{SchemaVersion: model.SchemaVersion, Version: 0}, nil
		}
		return model.Portal{}, exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("读取顶层导读失败：%v", err), err)
	}
	var p model.Portal
	if err := decodeStrictJSON(raw, &p); err != nil {
		return model.Portal{}, exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("顶层导读 JSON 损坏：%v", err), err)
	}
	return p, nil
}

// SavePortal atomically updates the curated top-level portal document.
func (s *Store) SavePortal(content string, opts WriteOptions) (model.Portal, error) {
	var result model.Portal
	exec := func() error {
		cur, err := s.LoadPortal()
		if err != nil {
			return err
		}
		if err := checkExpectedVersion("portal", cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}
		next := model.Portal{
			SchemaVersion: model.SchemaVersion,
			Version:       cur.Version + 1,
			Content:       content,
			UpdatedAt:     nowUTC(),
		}
		result = next
		if opts.DryRun {
			return nil
		}
		return writeJSONAtomic(s.portalPath(), next)
	}

	if opts.DryRun {
		if err := exec(); err != nil {
			return model.Portal{}, err
		}
		return result, nil
	}
	if err := s.resolved().WithWriteLock(exec); err != nil {
		return model.Portal{}, err
	}
	return result, nil
}

// ClearPortal clears the portal body while advancing its version number.
func (s *Store) ClearPortal(opts WriteOptions) (model.Portal, error) {
	return s.SavePortal("", opts)
}

// GetPreset loads a single authoritative preset by ID.
func (s *Store) GetPreset(id string) (model.Preset, error) {
	if err := model.ValidateID(id); err != nil {
		return model.Preset{}, exitcode.InvalidArg(err.Error())
	}
	return s.readPresetFile(s.presetPath(id), id)
}

func (s *Store) readPresetFile(path, expectedID string) (model.Preset, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return model.Preset{}, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", expectedID)).
				WithDetail("presetId", expectedID)
		}
		return model.Preset{}, exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("读取预设 %q 失败：%v", expectedID, err), err)
	}
	var p model.Preset
	if err := decodeStrictJSON(raw, &p); err != nil {
		return model.Preset{}, exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("预设文件 %q 损坏：%v", filepath.Base(path), err), err)
	}
	if expectedID != "" && p.ID != expectedID {
		return model.Preset{}, exitcode.ConfigErr(
			"STORE_CORRUPT",
			fmt.Sprintf("预设文件 %q 内 ID=%q 与文件名不一致", filepath.Base(path), p.ID),
			nil,
		)
	}
	if err := p.ValidateStructural(); err != nil {
		return model.Preset{}, exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("预设 %q 结构无效：%v", p.ID, err), err)
	}
	return p, nil
}

// LoadAllPresets loads every authoritative preset from presets/*.json.
func (s *Store) LoadAllPresets() (map[string]model.Preset, error) {
	entries, err := os.ReadDir(s.presetsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]model.Preset{}, nil
		}
		return nil, exitcode.ConfigErr("STORE_CORRUPT", fmt.Sprintf("扫描预设目录失败：%v", err), err)
	}
	result := make(map[string]model.Preset, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		expectedID := strings.TrimSuffix(entry.Name(), ".json")
		p, err := s.readPresetFile(filepath.Join(s.presetsDir(), entry.Name()), expectedID)
		if err != nil {
			return nil, err
		}
		result[p.ID] = p
	}
	return result, nil
}

// ListPresets lists presets sorted by ID, optionally filtered by kind and tag.
func (s *Store) ListPresets(kind model.PresetKind, tag string) ([]model.Preset, error) {
	if kind != "" && kind != model.KindText && kind != model.KindCommand {
		return nil, exitcode.InvalidArg("筛选类型 --kind 仅支持 text 或 command")
	}
	all, err := s.LoadAllPresets()
	if err != nil {
		return nil, err
	}
	tagFilter := strings.TrimSpace(tag)
	out := make([]model.Preset, 0, len(all))
	for _, p := range all {
		if kind != "" && p.Kind != kind {
			continue
		}
		if tagFilter != "" && !containsTag(p.Tags, tagFilter) {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// SavePreset validates structure, placeholders, referential existence, and write-time
// cycle freedom before atomically writing the preset and syncing index.json.
func (s *Store) SavePreset(candidate model.Preset, opts WriteOptions) (model.Preset, error) {
	var saved model.Preset
	exec := func() error {
		all, err := s.LoadAllPresets()
		if err != nil {
			return err
		}
		existing, exists := all[candidate.ID]
		var curVersion uint64
		if exists {
			curVersion = existing.Version
		}
		if err := checkExpectedVersion(candidate.ID, curVersion, opts.ExpectedVersion); err != nil {
			return err
		}

		candidate.SchemaVersion = model.SchemaVersion
		candidate.Tags = model.NormalizeTags(candidate.Tags)
		if err := validatePresetWriteGates(all, candidate); err != nil {
			return err
		}

		now := nowUTC()
		if exists {
			candidate.CreatedAt = existing.CreatedAt
		} else {
			candidate.CreatedAt = now
		}
		candidate.UpdatedAt = now
		candidate.Version = curVersion + 1
		saved = candidate

		if opts.DryRun {
			return nil
		}
		return s.commitPresetAndIndex(all, candidate)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

// PatchPreset applies incremental updates to an existing preset with all write-time gates enforced.
func (s *Store) PatchPreset(id string, patch PresetPatch, opts WriteOptions) (model.Preset, error) {
	if err := model.ValidateID(id); err != nil {
		return model.Preset{}, exitcode.InvalidArg(err.Error())
	}
	var saved model.Preset
	exec := func() error {
		all, err := s.LoadAllPresets()
		if err != nil {
			return err
		}
		cur, ok := all[id]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", id)).
				WithDetail("presetId", id)
		}
		if err := checkExpectedVersion(id, cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}

		next, err := applyPresetPatch(cur, patch)
		if err != nil {
			return err
		}
		if err := validatePresetWriteGates(all, next); err != nil {
			return err
		}

		next.Version = cur.Version + 1
		next.UpdatedAt = nowUTC()
		saved = next

		if opts.DryRun {
			return nil
		}
		return s.commitPresetAndIndex(all, next)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

func (s *Store) runWriteOp(dryRun bool, fn func() error) error {
	if dryRun {
		return fn()
	}
	return s.resolved().WithWriteLock(fn)
}

func (s *Store) commitPresetAndIndex(all map[string]model.Preset, p model.Preset) error {
	if err := writeJSONAtomic(s.presetPath(p.ID), p); err != nil {
		return err
	}
	all[p.ID] = p
	return s.writeDerivedIndex(all)
}

func validatePresetWriteGates(all map[string]model.Preset, candidate model.Preset) error {
	if err := candidate.ValidateStructural(); err != nil {
		return exitcode.Validation(err.Error())
	}
	var refs []string
	if candidate.Kind == model.KindText {
		extracted, err := placeholder.ExtractRefs(candidate.Content)
		if err != nil {
			return err
		}
		refs = extracted
		for _, ref := range refs {
			if ref == candidate.ID {
				return exitcode.ConflictErr(
					"CYCLE_DETECTED",
					fmt.Sprintf("检测到预设循环引用：%s -> %s", candidate.ID, candidate.ID),
				).WithDetail("cycle", []string{candidate.ID, candidate.ID})
			}
			if _, ok := all[ref]; !ok {
				return exitcode.NotFoundErr(
					"DANGLING_REFERENCE",
					fmt.Sprintf("预设 %q 引用了尚未注册的预设 %q，请先创建目标预设", candidate.ID, ref),
				).WithDetail("presetId", candidate.ID).WithDetail("missingId", ref)
			}
		}
	}
	g, err := graph.Build(all)
	if err != nil {
		return err
	}
	return g.CheckCandidate(candidate.ID, refs)
}

func applyPresetPatch(cur model.Preset, patch PresetPatch) (model.Preset, error) {
	next := clonePreset(cur)
	if patch.Description != nil {
		next.Description = *patch.Description
	}
	if len(patch.AddTags) > 0 || len(patch.RemoveTags) > 0 {
		next.Tags = applyTagPatch(next.Tags, patch.AddTags, patch.RemoveTags)
	}
	switch next.Kind {
	case model.KindText:
		if err := applyTextPatch(&next, patch); err != nil {
			return model.Preset{}, err
		}
	case model.KindCommand:
		if err := applyCommandPatch(&next, patch); err != nil {
			return model.Preset{}, err
		}
	}
	next.Tags = model.NormalizeTags(next.Tags)
	return next, nil
}

func clonePreset(cur model.Preset) model.Preset {
	next := cur
	if cur.Args != nil {
		next.Args = append([]string(nil), cur.Args...)
	}
	if cur.Env != nil {
		next.Env = make(map[string]string, len(cur.Env))
		for k, v := range cur.Env {
			next.Env[k] = v
		}
	}
	if cur.Tags != nil {
		next.Tags = append([]string(nil), cur.Tags...)
	}
	return next
}

func applyTextPatch(next *model.Preset, patch PresetPatch) error {
	if patch.Command != nil || patch.Args != nil || len(patch.AddEnv) > 0 || len(patch.RemoveEnv) > 0 ||
		patch.WorkDir != nil || patch.TimeoutMs != nil || patch.TrimTrailingNewline != nil {
		return exitcode.Validation(fmt.Sprintf("文本型预设 %q 不支持修改外部命令字段", next.ID))
	}
	if patch.Content != nil {
		next.Content = *patch.Content
	}
	return nil
}

func applyCommandPatch(next *model.Preset, patch PresetPatch) error {
	if patch.Content != nil {
		return exitcode.Validation(fmt.Sprintf("程序型预设 %q 不支持修改正文内容字段", next.ID))
	}
	if patch.Command != nil {
		next.Command = *patch.Command
	}
	if patch.Args != nil {
		next.Args = append([]string(nil), (*patch.Args)...)
	}
	if len(patch.AddEnv) > 0 {
		if next.Env == nil {
			next.Env = make(map[string]string, len(patch.AddEnv))
		}
		for k, v := range patch.AddEnv {
			next.Env[k] = v
		}
	}
	for _, k := range patch.RemoveEnv {
		delete(next.Env, k)
	}
	if len(next.Env) == 0 {
		next.Env = nil
	}
	if patch.WorkDir != nil {
		next.WorkDir = *patch.WorkDir
	}
	if patch.TimeoutMs != nil {
		next.TimeoutMs = *patch.TimeoutMs
	}
	if patch.TrimTrailingNewline != nil {
		next.TrimTrailingNewline = *patch.TrimTrailingNewline
	}
	return nil
}

// RemovePreset deletes a preset unless other presets reference it (overridable via Force).
func (s *Store) RemovePreset(id string, opts WriteOptions) (model.Preset, error) {
	if err := model.ValidateID(id); err != nil {
		return model.Preset{}, exitcode.InvalidArg(err.Error())
	}
	var removed model.Preset
	exec := func() error {
		all, err := s.LoadAllPresets()
		if err != nil {
			return err
		}
		cur, ok := all[id]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", id)).
				WithDetail("presetId", id)
		}
		if err := checkExpectedVersion(id, cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}

		if !opts.Force {
			g, err := graph.Build(all)
			if err != nil {
				return err
			}
			callers, err := g.DirectCallers(id)
			if err != nil {
				return err
			}
			if len(callers) > 0 {
				return exitcode.ConflictErr(
					"PRESET_IN_USE",
					fmt.Sprintf("预设 %q 正被其他预设引用（%s）；如需强制删除请附加 --force", id, strings.Join(callers, ", ")),
				).WithDetail("presetId", id).WithDetail("callers", callers)
			}
		}

		removed = cur
		if opts.DryRun {
			return nil
		}
		if err := os.Remove(s.presetPath(id)); err != nil && !os.IsNotExist(err) {
			return exitcode.InternalErr(fmt.Sprintf("删除预设 %q 失败：%v", id, err), err)
		}
		delete(all, id)
		return s.writeDerivedIndex(all)
	}

	if opts.DryRun {
		if err := exec(); err != nil {
			return model.Preset{}, err
		}
		return removed, nil
	}
	if err := s.resolved().WithWriteLock(exec); err != nil {
		return model.Preset{}, err
	}
	return removed, nil
}

// LoadIndex reads index.json; if absent and no presets exist, returns an empty index.
func (s *Store) LoadIndex() (model.Index, error) {
	raw, err := os.ReadFile(s.indexPath())
	if err != nil {
		if os.IsNotExist(err) {
			all, lerr := s.LoadAllPresets()
			if lerr == nil && len(all) == 0 {
				return model.Index{
					SchemaVersion: model.SchemaVersion,
					Entries:       []model.IndexEntry{},
					Callers:       map[string][]string{},
				}, nil
			}
			return model.Index{}, exitcode.ConfigErr("INDEX_MISSING", "派生索引 index.json 不存在，请运行 ectx index rebuild 重建", err)
		}
		return model.Index{}, exitcode.ConfigErr("INDEX_CORRUPT", fmt.Sprintf("读取索引失败：%v", err), err)
	}
	var idx model.Index
	if err := decodeStrictJSON(raw, &idx); err != nil {
		return model.Index{}, exitcode.ConfigErr("INDEX_CORRUPT", fmt.Sprintf("索引 index.json 损坏：%v", err), err)
	}
	if idx.Entries == nil {
		idx.Entries = []model.IndexEntry{}
	}
	if idx.Callers == nil {
		idx.Callers = map[string][]string{}
	}
	return idx, nil
}

// VerifyIndex compares index.json against the authoritative presets/*.json files.
func (s *Store) VerifyIndex() (IndexVerifyResult, error) {
	all, err := s.LoadAllPresets()
	if err != nil {
		return IndexVerifyResult{}, err
	}
	expected, err := buildIndexModel(all)
	if err != nil {
		return IndexVerifyResult{}, err
	}

	raw, readErr := os.ReadFile(s.indexPath())
	if readErr != nil {
		if os.IsNotExist(readErr) {
			if len(all) == 0 {
				return IndexVerifyResult{InSync: true, Presets: 0, Indexed: 0}, nil
			}
			return IndexVerifyResult{
				InSync:  false,
				Issues:  []string{"index.json 缺失"},
				Presets: len(all),
				Indexed: 0,
			}, nil
		}
		return IndexVerifyResult{}, exitcode.ConfigErr("INDEX_CORRUPT", fmt.Sprintf("读取 index.json 失败：%v", readErr), readErr)
	}

	var actual model.Index
	if err := decodeStrictJSON(raw, &actual); err != nil {
		return IndexVerifyResult{
			InSync:  false,
			Issues:  []string{fmt.Sprintf("index.json JSON 损坏：%v", err)},
			Presets: len(all),
			Indexed: 0,
		}, nil
	}

	var issues []string
	if actual.SchemaVersion != model.SchemaVersion {
		issues = append(issues, fmt.Sprintf("schemaVersion 不一致：实际 %d，期望 %d", actual.SchemaVersion, model.SchemaVersion))
	}
	if !reflect.DeepEqual(actual.Entries, expected.Entries) {
		issues = append(issues, "entries 与 presets/*.json 事实源不一致")
	}
	if !reflect.DeepEqual(normalizeCallersMap(actual.Callers), normalizeCallersMap(expected.Callers)) {
		issues = append(issues, "callers 反向引用表与事实源不一致")
	}

	return IndexVerifyResult{
		InSync:  len(issues) == 0,
		Issues:  issues,
		Presets: len(all),
		Indexed: len(actual.Entries),
	}, nil
}

// RebuildIndex deterministically regenerates index.json from presets/*.json under lock.
func (s *Store) RebuildIndex() (model.Index, error) {
	var rebuilt model.Index
	err := s.resolved().WithWriteLock(func() error {
		all, err := s.LoadAllPresets()
		if err != nil {
			return err
		}
		idx, err := buildIndexModel(all)
		if err != nil {
			return err
		}
		if err := writeJSONAtomic(s.indexPath(), idx); err != nil {
			return err
		}
		rebuilt = idx
		return nil
	})
	if err != nil {
		return model.Index{}, err
	}
	return rebuilt, nil
}

func (s *Store) writeDerivedIndex(all map[string]model.Preset) error {
	idx, err := buildIndexModel(all)
	if err != nil {
		return err
	}
	return writeJSONAtomic(s.indexPath(), idx)
}

func buildIndexModel(all map[string]model.Preset) (model.Index, error) {
	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	entries := make([]model.IndexEntry, 0, len(ids))
	callerSets := make(map[string]map[string]struct{})

	for _, id := range ids {
		p := all[id]
		var refs []string
		if p.Kind == model.KindText {
			extracted, err := placeholder.ExtractRefs(p.Content)
			if err != nil {
				return model.Index{}, err
			}
			refs = extracted
			for _, ref := range refs {
				if callerSets[ref] == nil {
					callerSets[ref] = make(map[string]struct{})
				}
				callerSets[ref][p.ID] = struct{}{}
			}
		}
		entries = append(entries, model.IndexEntry{
			ID:          p.ID,
			Kind:        p.Kind,
			Description: p.Description,
			Tags:        append([]string(nil), p.Tags...),
			Version:     p.Version,
			Refs:        refs,
			Command:     p.Command,
			UpdatedAt:   p.UpdatedAt,
		})
	}

	callers := make(map[string][]string, len(callerSets))
	for target, set := range callerSets {
		list := make([]string, 0, len(set))
		for c := range set {
			list = append(list, c)
		}
		sort.Strings(list)
		callers[target] = list
	}

	return model.Index{
		SchemaVersion: model.SchemaVersion,
		GeneratedAt:   nowUTC(),
		Entries:       entries,
		Callers:       callers,
	}, nil
}

func normalizeCallersMap(m map[string][]string) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, v := range m {
		if len(v) == 0 {
			continue
		}
		cp := append([]string(nil), v...)
		sort.Strings(cp)
		out[k] = cp
	}
	return out
}

func checkExpectedVersion(name string, actual uint64, expected *uint64) error {
	if expected == nil {
		return nil
	}
	if actual != *expected {
		return exitcode.ConflictErr(
			"VERSION_CONFLICT",
			fmt.Sprintf("目标 %q 版本冲突：期望版本 %d，实际版本 %d", name, *expected, actual),
		).WithDetail("target", name).WithDetail("expectedVersion", *expected).WithDetail("actualVersion", actual)
	}
	return nil
}

func applyTagPatch(cur, add, remove []string) []string {
	removeSet := make(map[string]struct{}, len(remove))
	for _, t := range remove {
		removeSet[strings.TrimSpace(t)] = struct{}{}
	}
	var out []string
	for _, t := range cur {
		if _, drop := removeSet[t]; !drop {
			out = append(out, t)
		}
	}
	out = append(out, add...)
	return model.NormalizeTags(out)
}

func containsTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

func writeJSONAtomic(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return exitcode.InternalErr(fmt.Sprintf("序列化 JSON 失败：%v", err), err)
	}
	return datadir.WriteFileAtomic(path, buf.Bytes())
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}
