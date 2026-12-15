package search_test

import (
	"testing"

	"eucli-ctx/internal/model"
	"eucli-ctx/internal/search"
)

func TestSearchAcrossTextAndCommandWithoutLeakingSecrets(t *testing.T) {
	presets := map[string]model.Preset{
		"dev-guide": {
			ID:          "dev-guide",
			Kind:        model.KindText,
			Description: "Development architecture checklist",
			Tags:        []string{"docs", "core"},
			Content:     "Line 1\nUse HyperCortex for specs\nLine 3",
		},
		"hyp-fetch": {
			ID:          "hyp-fetch",
			Kind:        model.KindCommand,
			Description: "Fetch note from knowledge base",
			Tags:        []string{"kb"},
			Command:     "hyp",
			Args:        []string{"-r", "开发规范仓库", "note", "get"},
			Env: map[string]string{
				"HYP_API_TOKEN": "super-secret-xyz-999",
				"PUBLIC_FLAG":   "visible-value",
			},
		},
	}

	// Cross-type search matches text body.
	hits, err := search.Query(presets, search.Options{Query: "hypercortex"})
	if err != nil {
		t.Fatalf("search text failed: %v", err)
	}
	if len(hits) != 1 || hits[0].ID != "dev-guide" || hits[0].Line != 2 {
		t.Fatalf("unexpected text search hits: %+v", hits)
	}

	// Cross-type search matches command & args.
	hitsCmd, err := search.Query(presets, search.Options{Query: "开发规范仓库", Kind: model.KindCommand})
	if err != nil {
		t.Fatalf("search cmd failed: %v", err)
	}
	if len(hitsCmd) != 1 || hitsCmd[0].ID != "hyp-fetch" {
		t.Fatalf("unexpected cmd search hits: %+v", hitsCmd)
	}

	// Sensitive env value must NEVER be matched or exposed.
	hitsSecret, err := search.Query(presets, search.Options{Query: "super-secret-xyz-999"})
	if err != nil {
		t.Fatalf("search secret failed: %v", err)
	}
	if len(hitsSecret) != 0 {
		t.Fatalf("search leaked sensitive env value: %+v", hitsSecret)
	}
}
