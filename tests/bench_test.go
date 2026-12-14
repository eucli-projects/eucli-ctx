package tests

import (
	"fmt"
	"testing"

	"eucli-ctx/internal/engine"
	"eucli-ctx/internal/model"
)

func BenchmarkResolvePlanCompositeGraph(b *testing.B) {
	upstreams := map[string]model.Upstream{
		"kb": {ID: "kb", Kind: model.UpstreamKindHTTP, Endpoint: "http://127.0.0.1:18420"},
	}
	presets := make(map[string]model.Preset, 24)
	for i := 0; i < 24; i++ {
		name := fmt.Sprintf("node-%02d", i)
		var includes []string
		if i > 0 {
			includes = append(includes, fmt.Sprintf("node-%02d", i-1))
		}
		if i > 2 {
			includes = append(includes, fmt.Sprintf("node-%02d", i-3))
		}
		presets[name] = model.Preset{
			Name:     name,
			Includes: includes,
			Vars: map[string]model.VarSpec{
				"repo": {Required: true},
			},
			Sources: []model.SourceSpec{{
				ID:       fmt.Sprintf("src-%02d", i),
				Upstream: "kb",
				Params:   map[string]any{"repo": "{{repo}}", "index": i},
			}},
		}
	}

	opts := engine.ResolveOptions{ProvidedVars: map[string]string{"repo": "开发规范仓库"}}
	// Warmup before timed loop.
	if _, err := engine.ResolvePlan(presets, upstreams, "node-23", opts); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := engine.ResolvePlan(presets, upstreams, "node-23", opts); err != nil {
			b.Fatal(err)
		}
	}
}
