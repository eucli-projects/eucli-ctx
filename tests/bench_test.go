package tests

import (
	"fmt"
	"strings"
	"testing"

	"eucli-ctx/internal/graph"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/placeholder"
)

func BenchmarkPlaceholderParse(b *testing.B) {
	sample := strings.Repeat("Section text with {{preset-a}} and \\{{escaped}} and {{preset-b}}.\n", 50)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := placeholder.Parse(sample); err != nil {
			b.Fatalf("Parse failed: %v", err)
		}
	}
}

func BenchmarkGraphPreFlight50Nodes(b *testing.B) {
	presets := make(map[string]model.Preset, 50)
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("p%02d", i)
		content := "leaf"
		if i < 49 {
			content = fmt.Sprintf("{{p%02d}}", i+1)
			if i < 48 {
				content += fmt.Sprintf(" {{p%02d}}", i+2)
			}
		}
		presets[id] = model.Preset{
			SchemaVersion: model.SchemaVersion,
			ID:            id,
			Kind:          model.KindText,
			Content:       content,
			Version:       1,
		}
	}
	g, err := graph.Build(presets)
	if err != nil {
		b.Fatalf("Build failed: %v", err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := g.PreFlight("p00", 0); err != nil {
			b.Fatalf("PreFlight failed: %v", err)
		}
	}
}
