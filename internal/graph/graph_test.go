package graph_test

import (
	"fmt"
	"reflect"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/graph"
	"eucli-ctx/internal/model"
)

func textPreset(id, content string) model.Preset {
	return model.Preset{
		SchemaVersion: model.SchemaVersion,
		ID:            id,
		Kind:          model.KindText,
		Description:   "desc " + id,
		Content:       content,
		Version:       1,
	}
}

func cmdPreset(id, cmd string) model.Preset {
	return model.Preset{
		SchemaVersion: model.SchemaVersion,
		ID:            id,
		Kind:          model.KindCommand,
		Description:   "cmd " + id,
		Command:       cmd,
		Version:       1,
	}
}

func TestDeepLinearNestingAndOptionalMaxDepth(t *testing.T) {
	presets := map[string]model.Preset{}
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("p%02d", i)
		if i == 11 {
			presets[id] = cmdPreset(id, "echo")
		} else {
			presets[id] = textPreset(id, fmt.Sprintf("{{p%02d}}", i+1))
		}
	}
	g, err := graph.Build(presets)
	if err != nil {
		t.Fatalf("graph.Build failed: %v", err)
	}
	plan, err := g.PreFlight("p00", 0) // 0 = unlimited
	if err != nil {
		t.Fatalf("PreFlight unlimited failed: %v", err)
	}
	if plan.MaxDepth != 11 {
		t.Fatalf("plan.MaxDepth = %d, want 11", plan.MaxDepth)
	}
	if plan.TextCount != 11 || plan.CmdCount != 1 {
		t.Fatalf("counts text=%d cmd=%d, want 11/1", plan.TextCount, plan.CmdCount)
	}

	// Optional depth cap should fail fast if exceeded.
	if _, err := g.PreFlight("p00", 5); err == nil {
		t.Fatalf("expected MAX_DEPTH_EXCEEDED when maxDepth=5 for 11-level chain")
	}
}

func TestDiamondDAGIsNotACycle(t *testing.T) {
	presets := map[string]model.Preset{
		"a": textPreset("a", "{{b}} {{c}}"),
		"b": textPreset("b", "{{d}}"),
		"c": textPreset("c", "{{d}}"),
		"d": cmdPreset("d", "echo"),
	}
	g, err := graph.Build(presets)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if cyc, ok := g.DetectAnyCycle(); ok {
		t.Fatalf("diamond DAG falsely flagged as cycle: %v", cyc)
	}
	if _, err := g.PreFlight("a", 0); err != nil {
		t.Fatalf("PreFlight rejected diamond DAG: %v", err)
	}
	callers, err := g.DirectCallers("d")
	if err != nil {
		t.Fatalf("DirectCallers failed: %v", err)
	}
	if !reflect.DeepEqual(callers, []string{"b", "c"}) {
		t.Fatalf("DirectCallers(d) = %v, want [b c]", callers)
	}
}

func TestCycleDetectionWriteGateAndPreFlight(t *testing.T) {
	presets := map[string]model.Preset{
		"a": textPreset("a", "{{b}}"),
		"b": textPreset("b", "{{c}}"),
		"c": textPreset("c", "leaf"),
	}
	g, err := graph.Build(presets)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	// Self-loop rejected.
	if err := g.CheckCandidate("c", []string{"c"}); err == nil {
		t.Fatalf("expected self-loop CYCLE_DETECTED")
	} else if exitcode.FromError(err).Code != "CYCLE_DETECTED" {
		t.Fatalf("got code %s, want CYCLE_DETECTED", exitcode.FromError(err).Code)
	}

	// Transitive cycle c -> a rejected.
	if err := g.CheckCandidate("c", []string{"a"}); err == nil {
		t.Fatalf("expected transitive CYCLE_DETECTED")
	} else if exitcode.FromError(err).Code != "CYCLE_DETECTED" {
		t.Fatalf("got code %s, want CYCLE_DETECTED", exitcode.FromError(err).Code)
	}

	// Corrupted disk state with cycle must fail PreFlight fast.
	presets["c"] = textPreset("c", "{{a}}")
	gCorrupt, err := graph.Build(presets)
	if err != nil {
		t.Fatalf("Build corrupt failed: %v", err)
	}
	if _, err := gCorrupt.PreFlight("a", 0); err == nil {
		t.Fatalf("expected PreFlight CYCLE_DETECTED")
	} else if appErr := exitcode.FromError(err); appErr.Code != "CYCLE_DETECTED" || appErr.ExitCode != exitcode.Conflict {
		t.Fatalf("got code=%s exit=%d, want CYCLE_DETECTED exit=%d", appErr.Code, appErr.ExitCode, exitcode.Conflict)
	}
}

func TestForwardAndReverseTreesWithDepth(t *testing.T) {
	// A -> B, C; B -> D, E; C -> F, G
	presets := map[string]model.Preset{
		"a": textPreset("a", "{{b}} {{c}}"),
		"b": textPreset("b", "{{d}} {{e}}"),
		"c": textPreset("c", "{{f}} {{g}}"),
		"d": textPreset("d", "leaf d"),
		"e": textPreset("e", "leaf e"),
		"f": textPreset("f", "leaf f"),
		"g": textPreset("g", "leaf g"),
	}
	g, err := graph.Build(presets)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	deps, err := g.DirectDeps("a")
	if err != nil {
		t.Fatalf("DirectDeps failed: %v", err)
	}
	if !reflect.DeepEqual(deps, []string{"b", "c"}) {
		t.Fatalf("DirectDeps(a) = %v, want [b c]", deps)
	}

	// Depth 1 forward tree: b and c present, truncated=true, no grandchildren.
	t1, err := g.ForwardTree("a", 1)
	if err != nil {
		t.Fatalf("ForwardTree(depth=1) failed: %v", err)
	}
	if len(t1.Children) != 2 || !t1.Children[0].Truncated || len(t1.Children[0].Children) != 0 {
		t.Fatalf("unexpected depth=1 tree: %+v", t1)
	}

	// Unlimited forward tree: full 2 levels.
	tFull, err := g.ForwardTree("a", 0)
	if err != nil {
		t.Fatalf("ForwardTree(depth=0) failed: %v", err)
	}
	if len(tFull.Children[0].Children) != 2 || len(tFull.Children[1].Children) != 2 {
		t.Fatalf("expected 2 grandchildren per branch: %+v", tFull)
	}

	// Reverse tree from d: d <- b <- a.
	rFull, err := g.ReverseTree("d", 0)
	if err != nil {
		t.Fatalf("ReverseTree failed: %v", err)
	}
	if len(rFull.Children) != 1 || rFull.Children[0].ID != "b" ||
		len(rFull.Children[0].Children) != 1 || rFull.Children[0].Children[0].ID != "a" {
		t.Fatalf("unexpected ReverseTree(d): %+v", rFull)
	}

	// Reverse tree depth=1 from d: b is present and truncated=true.
	r1, err := g.ReverseTree("d", 1)
	if err != nil {
		t.Fatalf("ReverseTree(depth=1) failed: %v", err)
	}
	if len(r1.Children) != 1 || r1.Children[0].ID != "b" || !r1.Children[0].Truncated || len(r1.Children[0].Children) != 0 {
		t.Fatalf("unexpected ReverseTree(d, 1): %+v", r1)
	}
}
