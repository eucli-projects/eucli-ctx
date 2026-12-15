package tests

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"eucli-ctx/internal/graph"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/placeholder"
)

func TestPropertyRandomDAGsAcyclicAndBackEdgesAlwaysCaught(t *testing.T) {
	rng := rand.New(rand.NewSource(20261216))
	for trial := 0; trial < 40; trial++ {
		n := 5 + rng.Intn(20)
		presets := make(map[string]model.Preset, n)
		// Edges strictly go from lower index i -> higher index j (guaranteed DAG).
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("n%02d", i)
			var refs []string
			for j := i + 1; j < n; j++ {
				if rng.Intn(4) == 0 {
					refs = append(refs, fmt.Sprintf("{{n%02d}}", j))
				}
			}
			presets[id] = model.Preset{
				SchemaVersion: model.SchemaVersion,
				ID:            id,
				Kind:          model.KindText,
				Content:       strings.Join(refs, " "),
				Version:       1,
			}
		}
		g, err := graph.Build(presets)
		if err != nil {
			t.Fatalf("trial %d Build failed: %v", trial, err)
		}
		if cyc, ok := g.DetectAnyCycle(); ok {
			t.Fatalf("trial %d DAG falsely flagged as cycle: %v", trial, cyc)
		}
		// Transpose invariant: if b in DirectDeps(a), then a in DirectCallers(b).
		for i := 0; i < n; i++ {
			a := fmt.Sprintf("n%02d", i)
			deps, err := g.DirectDeps(a)
			if err != nil {
				t.Fatalf("DirectDeps(%s): %v", a, err)
			}
			for _, b := range deps {
				callers, err := g.DirectCallers(b)
				if err != nil {
					t.Fatalf("DirectCallers(%s): %v", b, err)
				}
				found := false
				for _, c := range callers {
					if c == a {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("transpose invariant broken: %s -> %s not in DirectCallers(%s)=%v", a, b, b, callers)
				}
			}
		}
		// Any back-edge along an existing reachable path MUST be rejected by CheckCandidate.
		for i := 0; i < n; i++ {
			a := fmt.Sprintf("n%02d", i)
			deps, _ := g.DirectDeps(a)
			for _, b := range deps {
				if err := g.CheckCandidate(b, []string{a}); err == nil {
					t.Fatalf("trial %d CheckCandidate failed to catch back-edge %s -> %s", trial, b, a)
				}
			}
		}
	}
}

func FuzzPlaceholderParse(f *testing.F) {
	f.Add("plain text")
	f.Add("{{alpha}} and \\{{beta}}")
	f.Add("{{unclosed")
	f.Add("{{}}")
	f.Add("E:\\dev\\tools\\{{a_1.b-2}}")
	f.Fuzz(func(t *testing.T, input string) {
		parsed, err := placeholder.Parse(input)
		if err != nil {
			return
		}
		// Every extracted ref must be a valid preset ID.
		for _, ref := range parsed.Refs {
			if err := model.ValidateID(ref); err != nil {
				t.Fatalf("Parse returned invalid ref %q: %v", ref, err)
			}
		}
	})
}
