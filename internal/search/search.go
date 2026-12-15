package search

import (
	"sort"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

// Options controls cross-type preset search filtering and ranking.
type Options struct {
	Query         string
	Kind          model.PresetKind
	Tag           string
	CaseSensitive bool
	Limit         int
}

// Match represents one matched preset with ranked match locations and a short snippet.
type Match struct {
	ID          string           `json:"id"`
	Kind        model.PresetKind `json:"kind"`
	Description string           `json:"description,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	MatchedIn   []string         `json:"matchedIn"`
	Snippet     string           `json:"snippet,omitempty"`
	Line        int              `json:"line,omitempty"`
}

type scoredMatch struct {
	score int
	match Match
}

type matcher struct {
	needle        string
	caseSensitive bool
}

func (m matcher) contains(haystack string) bool {
	if m.caseSensitive {
		return strings.Contains(haystack, m.needle)
	}
	return strings.Contains(strings.ToLower(haystack), m.needle)
}

func (m matcher) equals(a string) bool {
	if m.caseSensitive {
		return a == m.needle
	}
	return strings.EqualFold(a, m.needle)
}

// Query searches both text and command presets deterministically without ever inspecting
// sensitive environment variable values.
func Query(presets map[string]model.Preset, opts Options) ([]Match, error) {
	q := strings.TrimSpace(opts.Query)
	if q == "" {
		return nil, exitcode.InvalidArg("检索关键词不能为空")
	}
	if opts.Kind != "" && opts.Kind != model.KindText && opts.Kind != model.KindCommand {
		return nil, exitcode.InvalidArg("检索类型 --kind 仅支持 text 或 command")
	}
	if opts.Limit < 0 {
		return nil, exitcode.InvalidArg("检索条数 --limit 不能为负数")
	}

	needle := q
	if !opts.CaseSensitive {
		needle = strings.ToLower(q)
	}
	m := matcher{needle: needle, caseSensitive: opts.CaseSensitive}
	tagFilter := strings.TrimSpace(opts.Tag)

	var scored []scoredMatch
	for _, p := range presets {
		if !passesFilters(p, opts.Kind, tagFilter) {
			continue
		}
		if sm, ok := scorePreset(p, m); ok {
			scored = append(scored, sm)
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].match.ID < scored[j].match.ID
	})

	if opts.Limit > 0 && len(scored) > opts.Limit {
		scored = scored[:opts.Limit]
	}

	out := make([]Match, len(scored))
	for i, s := range scored {
		out[i] = s.match
	}
	return out, nil
}

func passesFilters(p model.Preset, kind model.PresetKind, tagFilter string) bool {
	if kind != "" && p.Kind != kind {
		return false
	}
	if tagFilter != "" && !hasTag(p.Tags, tagFilter) {
		return false
	}
	return true
}

func scorePreset(p model.Preset, m matcher) (scoredMatch, bool) {
	score := 0
	var matchedIn []string
	snippet := ""
	matchLine := 0

	if m.equals(p.ID) {
		score += 100
		matchedIn = append(matchedIn, "id")
	} else if m.contains(p.ID) {
		score += 70
		matchedIn = append(matchedIn, "id")
	}

	if p.Description != "" && m.contains(p.Description) {
		score += 40
		matchedIn = append(matchedIn, "description")
		snippet = trimSnippet(p.Description, 140)
	}

	if matchAnyTag(p.Tags, m) {
		score += 35
		matchedIn = append(matchedIn, "tags")
	}

	switch p.Kind {
	case model.KindText:
		if line, snip, ok := matchTextContent(p.Content, m); ok {
			score += 20
			matchedIn = append(matchedIn, "content")
			matchLine = line
			snippet = snip
		}
	case model.KindCommand:
		cmdScore, cmdLocs, cmdSnip := matchCommandFields(p, m)
		score += cmdScore
		matchedIn = append(matchedIn, cmdLocs...)
		if snippet == "" && cmdSnip != "" {
			snippet = cmdSnip
		}
	}

	if score == 0 {
		return scoredMatch{}, false
	}
	return scoredMatch{
		score: score,
		match: Match{
			ID:          p.ID,
			Kind:        p.Kind,
			Description: p.Description,
			Tags:        append([]string(nil), p.Tags...),
			MatchedIn:   matchedIn,
			Snippet:     snippet,
			Line:        matchLine,
		},
	}, true
}

func matchAnyTag(tags []string, m matcher) bool {
	for _, tag := range tags {
		if m.contains(tag) {
			return true
		}
	}
	return false
}

func matchTextContent(content string, m matcher) (int, string, bool) {
	lines := strings.Split(content, "\n")
	for i, rawLine := range lines {
		if m.contains(rawLine) {
			return i + 1, trimSnippet(strings.TrimRight(rawLine, "\r"), 160), true
		}
	}
	return 0, "", false
}

func matchCommandFields(p model.Preset, m matcher) (int, []string, string) {
	score := 0
	var locs []string
	snippet := ""
	cmdLine := strings.TrimSpace(strings.Join(append([]string{p.Command}, p.Args...), " "))

	if m.contains(p.Command) {
		score += 30
		locs = append(locs, "command")
		snippet = trimSnippet(cmdLine, 160)
	}
	for _, arg := range p.Args {
		if m.contains(arg) {
			score += 20
			locs = append(locs, "args")
			if snippet == "" {
				snippet = trimSnippet(cmdLine, 160)
			}
			break
		}
	}
	if p.WorkDir != "" && m.contains(p.WorkDir) {
		score += 15
		locs = append(locs, "workDir")
		if snippet == "" {
			snippet = trimSnippet(p.WorkDir, 160)
		}
	}
	if envSnip, ok := matchSafeEnv(p.Env, m); ok {
		score += 10
		locs = append(locs, "env")
		if snippet == "" {
			snippet = envSnip
		}
	}
	return score, locs, snippet
}

func matchSafeEnv(env map[string]string, m matcher) (string, bool) {
	if len(env) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sensitive := model.IsSensitiveKey(k)
		if m.contains(k) || (!sensitive && m.contains(env[k])) {
			if sensitive {
				return k + "=***REDACTED***", true
			}
			return trimSnippet(k+"="+env[k], 160), true
		}
	}
	return "", false
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

func trimSnippet(s string, maxRunes int) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) <= maxRunes {
		return trimmed
	}
	return string(runes[:maxRunes]) + "..."
}
