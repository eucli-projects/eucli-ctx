package tests

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/model"
)

func TestPropertyPresetDAGAndCycleInvariants(t *testing.T) {
	const fixedSeed = int64(20261214)
	rng := rand.New(rand.NewSource(fixedSeed))

	upstreams := map[string]model.Upstream{
		"kb": {ID: "kb", Kind: model.UpstreamKindHTTP, Endpoint: "http://127.0.0.1:18420"},
	}

	for trial := 0; trial < 120; trial++ {
		n := 2 + rng.Intn(8)
		presets := make(map[string]model.Preset, n)
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("p%d", i)
			var includes []string
			for j := 0; j < i; j++ {
				if rng.Intn(3) == 0 {
					includes = append(includes, fmt.Sprintf("p%d", j))
				}
			}
			presets[name] = model.Preset{
				Name:     name,
				Includes: includes,
				Sources: []model.SourceSpec{{
					ID:       fmt.Sprintf("s%d", i),
					Upstream: "kb",
					Params:   map[string]any{"idx": i},
				}},
			}
		}

		root := fmt.Sprintf("p%d", n-1)
		planA, err := engine.ResolvePlan(presets, upstreams, root, engine.ResolveOptions{})
		if err != nil {
			t.Fatalf("trial %d acyclic graph failed: %v", trial, err)
		}
		planB, err := engine.ResolvePlan(presets, upstreams, root, engine.ResolveOptions{})
		if err != nil {
			t.Fatalf("trial %d second resolve failed: %v", trial, err)
		}

		// Invariant 1: deterministic expansion order & zero duplicate presets.
		if strings.Join(planA.ResolvedPresets, ",") != strings.Join(planB.ResolvedPresets, ",") {
			t.Fatalf("trial %d non-deterministic expansion: %v vs %v", trial, planA.ResolvedPresets, planB.ResolvedPresets)
		}
		seen := make(map[string]bool, len(planA.ResolvedPresets))
		for _, pName := range planA.ResolvedPresets {
			if seen[pName] {
				t.Fatalf("trial %d duplicate preset %q in %v", trial, pName, planA.ResolvedPresets)
			}
			seen[pName] = true
		}

		// Invariant 2: injecting a back-edge from p0 -> root (when p0 is reachable) MUST trigger cycle detection.
		if seen["p0"] && root != "p0" {
			p0 := presets["p0"]
			p0.Includes = append(p0.Includes, root)
			presets["p0"] = p0
			if _, cycErr := engine.ResolvePlan(presets, upstreams, root, engine.ResolveOptions{}); cycErr == nil {
				t.Fatalf("trial %d injected cycle was not detected", trial)
			}
		}
	}
}

func TestPropertyRedactionNeverLeaksSensitiveValues(t *testing.T) {
	const fixedSeed = int64(20261214)
	rng := rand.New(rand.NewSource(fixedSeed))

	sensitiveKeys := []string{
		"Authorization", "X-API-Key", "X-Access-Token", "Private_Secret",
		"Session-Cookie", "DB_PASSWORD", "ClientCredential",
	}
	for i := 0; i < 100; i++ {
		secret := fmt.Sprintf("synth-val-%d-%d", i, rng.Int63())
		key := sensitiveKeys[i%len(sensitiveKeys)]
		u := model.Upstream{
			ID:       "u1",
			Kind:     model.UpstreamKindHTTP,
			Endpoint: "http://127.0.0.1:9999",
			Headers:  map[string]string{key: secret, "X-Plain": "visible"},
			Env:      map[string]string{key: secret, "PLAIN_ENV": "visible"},
		}
		safe := u.RedactedCopy()
		if safe.Headers[key] != model.RedactedPlaceholder || strings.Contains(safe.Headers[key], secret) {
			t.Fatalf("header %q leaked value %q", key, safe.Headers[key])
		}
		if safe.Env[key] != model.RedactedPlaceholder || strings.Contains(safe.Env[key], secret) {
			t.Fatalf("env %q leaked value %q", key, safe.Env[key])
		}
		if safe.Headers["X-Plain"] != "visible" || safe.Env["PLAIN_ENV"] != "visible" {
			t.Fatalf("non-sensitive keys altered: %+v", safe)
		}
	}
}

func FuzzIdentifierAndVarValidation(f *testing.F) {
	seeds := []string{"", "a", "dev-init", "123_abc.def", "../bad", "含中文", "a b", strings.Repeat("x", 80)}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if !utf8.ValidString(input) {
			return
		}
		errID := model.ValidateIdentifier("test", input)
		if errID == nil {
			if len(input) == 0 || len(input) > 64 {
				t.Fatalf("accepted out-of-range identifier len=%d", len(input))
			}
			if strings.ContainsAny(input, "/\\ \t\n") {
				t.Fatalf("accepted unsafe identifier %q", input)
			}
		}
		errVar := model.ValidateVarName(input)
		if errVar == nil {
			if len(input) == 0 || len(input) > 64 {
				t.Fatalf("accepted out-of-range var len=%d", len(input))
			}
		}
	})
}
