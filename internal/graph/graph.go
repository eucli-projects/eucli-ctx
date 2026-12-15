package graph

import (
	"fmt"
	"sort"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
	"eucli-ctx/internal/placeholder"
)

// NodeMeta captures lightweight metadata for dependency trees and reports.
type NodeMeta struct {
	ID          string
	Kind        model.PresetKind
	Description string
	Refs        []string
}

// Graph holds preset forward adjacency relations and derived reverse caller edges.
type Graph struct {
	Nodes   map[string]NodeMeta
	Callers map[string][]string
}

// TreeNode represents one node in a forward or reverse nesting tree.
type TreeNode struct {
	ID          string           `json:"id"`
	Kind        model.PresetKind `json:"kind,omitempty"`
	Description string           `json:"description,omitempty"`
	Depth       int              `json:"depth"`
	Truncated   bool             `json:"truncated,omitempty"`
	Missing     bool             `json:"missing,omitempty"`
	Cycle       bool             `json:"cycle,omitempty"`
	Children    []*TreeNode      `json:"children,omitempty"`
}

// PreFlightPlan holds the validated acyclic execution plan for a root preset.
type PreFlightPlan struct {
	RootID    string    `json:"rootId"`
	Order     []string  `json:"order"`
	TextCount int       `json:"textCount"`
	CmdCount  int       `json:"commandCount"`
	MaxDepth  int       `json:"maxDepth"`
	Tree      *TreeNode `json:"tree"`
}

// Build constructs an authoritative dependency graph by parsing every text preset.
func Build(presets map[string]model.Preset) (*Graph, error) {
	nodes := make(map[string]NodeMeta, len(presets))
	ids := make([]string, 0, len(presets))
	for id := range presets {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		p := presets[id]
		var refs []string
		if p.Kind == model.KindText {
			extracted, err := placeholder.ExtractRefs(p.Content)
			if err != nil {
				return nil, exitcode.Wrap(
					exitcode.InvalidArgument,
					"PLACEHOLDER_SYNTAX_ERROR",
					fmt.Sprintf("预设 %q 的占位符语法错误：%v", p.ID, err),
					err,
				).WithDetail("presetId", p.ID)
			}
			refs = extracted
		}
		nodes[id] = NodeMeta{
			ID:          p.ID,
			Kind:        p.Kind,
			Description: p.Description,
			Refs:        refs,
		}
	}
	return finalizeGraph(nodes), nil
}

// BuildFromIndex constructs a read-only graph directly from index.json entries.
func BuildFromIndex(idx model.Index) *Graph {
	nodes := make(map[string]NodeMeta, len(idx.Entries))
	for _, entry := range idx.Entries {
		nodes[entry.ID] = NodeMeta{
			ID:          entry.ID,
			Kind:        entry.Kind,
			Description: entry.Description,
			Refs:        append([]string(nil), entry.Refs...),
		}
	}
	return finalizeGraph(nodes)
}

func finalizeGraph(nodes map[string]NodeMeta) *Graph {
	callerSets := make(map[string]map[string]struct{}, len(nodes))
	for id, node := range nodes {
		for _, ref := range node.Refs {
			if callerSets[ref] == nil {
				callerSets[ref] = make(map[string]struct{})
			}
			callerSets[ref][id] = struct{}{}
		}
	}
	callers := make(map[string][]string, len(callerSets))
	for target, set := range callerSets {
		list := make([]string, 0, len(set))
		for caller := range set {
			list = append(list, caller)
		}
		sort.Strings(list)
		callers[target] = list
	}
	return &Graph{Nodes: nodes, Callers: callers}
}

// CheckCandidate verifies write-time Gate 1: inserting/updating (id -> refs) must not
// create a self-loop or multi-hop cycle anywhere reachable from id.
func (g *Graph) CheckCandidate(id string, refs []string) error {
	// Immediate self-loop check for crisp diagnostics.
	for _, ref := range refs {
		if ref == id {
			cyc := []string{id, id}
			return cycleError(cyc)
		}
	}

	// Build temporary adjacency view overriding id's outgoing edges.
	adj := make(map[string][]string, len(g.Nodes)+1)
	for nid, meta := range g.Nodes {
		adj[nid] = meta.Refs
	}
	adj[id] = refs

	if cyc, ok := detectCycleFrom(id, adj); ok {
		return cycleError(cyc)
	}
	return nil
}

// DetectAnyCycle checks the entire graph for any cycle using deterministic 3-color DFS.
func (g *Graph) DetectAnyCycle() ([]string, bool) {
	adj := make(map[string][]string, len(g.Nodes))
	ids := make([]string, 0, len(g.Nodes))
	for id, meta := range g.Nodes {
		adj[id] = meta.Refs
		ids = append(ids, id)
	}
	sort.Strings(ids)

	state := make(map[string]uint8, len(ids)) // 0=white, 1=gray, 2=black
	var stack []string
	indexInStack := make(map[string]int, len(ids))

	var dfs func(u string) ([]string, bool)
	dfs = func(u string) ([]string, bool) {
		state[u] = 1
		indexInStack[u] = len(stack)
		stack = append(stack, u)

		for _, v := range adj[u] {
			if _, exists := adj[v]; !exists {
				continue
			}
			switch state[v] {
			case 1:
				start := indexInStack[v]
				cyc := append([]string(nil), stack[start:]...)
				cyc = append(cyc, v)
				return cyc, true
			case 0:
				if cyc, ok := dfs(v); ok {
					return cyc, true
				}
			}
		}

		stack = stack[:len(stack)-1]
		delete(indexInStack, u)
		state[u] = 2
		return nil, false
	}

	for _, id := range ids {
		if state[id] == 0 {
			if cyc, ok := dfs(id); ok {
				return cyc, true
			}
		}
	}
	return nil, false
}

func detectCycleFrom(startID string, adj map[string][]string) ([]string, bool) {
	state := make(map[string]uint8)
	var stack []string
	indexInStack := make(map[string]int)

	var dfs func(u string) ([]string, bool)
	dfs = func(u string) ([]string, bool) {
		state[u] = 1
		indexInStack[u] = len(stack)
		stack = append(stack, u)

		for _, v := range adj[u] {
			if _, exists := adj[v]; !exists {
				continue
			}
			switch state[v] {
			case 1:
				start := indexInStack[v]
				cyc := append([]string(nil), stack[start:]...)
				cyc = append(cyc, v)
				return cyc, true
			case 0:
				if cyc, ok := dfs(v); ok {
					return cyc, true
				}
			}
		}

		stack = stack[:len(stack)-1]
		delete(indexInStack, u)
		state[u] = 2
		return nil, false
	}

	return dfs(startID)
}

// PreFlight runs Gate 2 before execution: verifies root existence, absence of cycles,
// absence of dangling references, and optional maxDepth across the ENTIRE reachable subgraph.
func (g *Graph) PreFlight(rootID string, maxDepth int) (*PreFlightPlan, error) {
	if _, ok := g.Nodes[rootID]; !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", rootID)).
			WithDetail("presetId", rootID)
	}

	state := make(map[string]uint8) // 0=white, 1=gray, 2=black
	var stack []string
	indexInStack := make(map[string]int)
	var topoOrder []string
	seenOrder := make(map[string]struct{})
	maxSeenDepth := 0
	textCount := 0
	cmdCount := 0

	var dfs func(u string, depth int) error
	dfs = func(u string, depth int) error {
		if maxDepth > 0 && depth > maxDepth {
			chain := append(append([]string(nil), stack...), u)
			return exitcode.New(
				exitcode.InvalidArgument,
				"MAX_DEPTH_EXCEEDED",
				fmt.Sprintf("嵌套深度 %d 超过上限 %d：%s", depth, maxDepth, strings.Join(chain, " -> ")),
			).WithDetail("maxDepth", maxDepth).WithDetail("chain", chain)
		}
		if depth > maxSeenDepth {
			maxSeenDepth = depth
		}

		node, exists := g.Nodes[u]
		if !exists {
			chain := append(append([]string(nil), stack...), u)
			return exitcode.NotFoundErr(
				"DANGLING_REFERENCE",
				fmt.Sprintf("预设引用断裂（目标不存在）：%s", strings.Join(chain, " -> ")),
			).WithDetail("missingId", u).WithDetail("chain", chain)
		}

		// If already fully validated (black), still check depth along alternate DAG path when maxDepth > 0.
		if state[u] == 2 {
			if maxDepth > 0 {
				return checkSubtreeDepth(u, depth, maxDepth, g.Nodes, stack)
			}
			return nil
		}

		state[u] = 1
		indexInStack[u] = len(stack)
		stack = append(stack, u)

		for _, ref := range node.Refs {
			if _, ok := g.Nodes[ref]; !ok {
				chain := append(append([]string(nil), stack...), ref)
				return exitcode.NotFoundErr(
					"DANGLING_REFERENCE",
					fmt.Sprintf("预设 %q 引用了不存在的预设 %q（链路：%s）", u, ref, strings.Join(chain, " -> ")),
				).WithDetail("presetId", u).WithDetail("missingId", ref).WithDetail("chain", chain)
			}
			if state[ref] == 1 {
				start := indexInStack[ref]
				cyc := append([]string(nil), stack[start:]...)
				cyc = append(cyc, ref)
				return cycleError(cyc)
			}
			if err := dfs(ref, depth+1); err != nil {
				return err
			}
		}

		stack = stack[:len(stack)-1]
		delete(indexInStack, u)
		state[u] = 2

		if _, done := seenOrder[u]; !done {
			seenOrder[u] = struct{}{}
			topoOrder = append(topoOrder, u)
			if node.Kind == model.KindText {
				textCount++
			} else {
				cmdCount++
			}
		}
		return nil
	}

	if err := dfs(rootID, 0); err != nil {
		return nil, err
	}

	tree, err := g.ForwardTree(rootID, 0)
	if err != nil {
		return nil, err
	}

	return &PreFlightPlan{
		RootID:    rootID,
		Order:     topoOrder,
		TextCount: textCount,
		CmdCount:  cmdCount,
		MaxDepth:  maxSeenDepth,
		Tree:      tree,
	}, nil
}

func checkSubtreeDepth(u string, depth, maxDepth int, nodes map[string]NodeMeta, path []string) error {
	if depth > maxDepth {
		chain := append(append([]string(nil), path...), u)
		return exitcode.New(
			exitcode.InvalidArgument,
			"MAX_DEPTH_EXCEEDED",
			fmt.Sprintf("嵌套深度 %d 超过上限 %d：%s", depth, maxDepth, strings.Join(chain, " -> ")),
		).WithDetail("maxDepth", maxDepth).WithDetail("chain", chain)
	}
	nextPath := append(append([]string(nil), path...), u)
	for _, ref := range nodes[u].Refs {
		if err := checkSubtreeDepth(ref, depth+1, maxDepth, nodes, nextPath); err != nil {
			return err
		}
	}
	return nil
}

// DirectDeps returns the direct child presets referenced by id in appearance order.
func (g *Graph) DirectDeps(id string) ([]string, error) {
	node, ok := g.Nodes[id]
	if !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", id)).
			WithDetail("presetId", id)
	}
	return append([]string(nil), node.Refs...), nil
}

// ForwardTree builds a cycle-safe forward nesting tree rooted at id.
// maxDepth == 0 expands all levels; maxDepth > 0 expands up to maxDepth levels and marks deeper nodes Truncated.
func (g *Graph) ForwardTree(id string, maxDepth int) (*TreeNode, error) {
	if maxDepth < 0 {
		return nil, exitcode.InvalidArg(fmt.Sprintf("深度参数 --depth 不能为负数（当前 %d）", maxDepth))
	}
	if _, ok := g.Nodes[id]; !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", id)).
			WithDetail("presetId", id)
	}
	ancestors := make(map[string]bool)
	return g.buildForwardNode(id, 0, maxDepth, ancestors), nil
}

func (g *Graph) buildForwardNode(id string, depth, maxDepth int, ancestors map[string]bool) *TreeNode {
	meta, exists := g.Nodes[id]
	if !exists {
		return &TreeNode{ID: id, Depth: depth, Missing: true}
	}
	node := &TreeNode{
		ID:          meta.ID,
		Kind:        meta.Kind,
		Description: meta.Description,
		Depth:       depth,
	}
	if ancestors[id] {
		node.Cycle = true
		return node
	}
	if len(meta.Refs) == 0 {
		return node
	}
	if maxDepth > 0 && depth >= maxDepth {
		node.Truncated = true
		return node
	}

	ancestors[id] = true
	node.Children = make([]*TreeNode, 0, len(meta.Refs))
	for _, ref := range meta.Refs {
		node.Children = append(node.Children, g.buildForwardNode(ref, depth+1, maxDepth, ancestors))
	}
	delete(ancestors, id)
	return node
}

// DirectCallers returns sorted preset IDs that directly reference id.
func (g *Graph) DirectCallers(id string) ([]string, error) {
	if _, ok := g.Nodes[id]; !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", id)).
			WithDetail("presetId", id)
	}
	return append([]string(nil), g.Callers[id]...), nil
}

// ReverseTree builds a cycle-safe upward caller tree rooted at id (showing who nests id).
// maxDepth == 0 expands all levels; maxDepth > 0 expands up to maxDepth levels and marks deeper callers Truncated.
func (g *Graph) ReverseTree(id string, maxDepth int) (*TreeNode, error) {
	if maxDepth < 0 {
		return nil, exitcode.InvalidArg(fmt.Sprintf("深度参数 --depth 不能为负数（当前 %d）", maxDepth))
	}
	if _, ok := g.Nodes[id]; !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", id)).
			WithDetail("presetId", id)
	}
	ancestors := make(map[string]bool)
	return g.buildReverseNode(id, 0, maxDepth, ancestors), nil
}

func (g *Graph) buildReverseNode(id string, depth, maxDepth int, ancestors map[string]bool) *TreeNode {
	meta, exists := g.Nodes[id]
	node := &TreeNode{
		ID:          id,
		Kind:        meta.Kind,
		Description: meta.Description,
		Depth:       depth,
		Missing:     !exists,
	}
	if ancestors[id] {
		node.Cycle = true
		return node
	}
	callers := g.Callers[id]
	if len(callers) == 0 {
		return node
	}
	if maxDepth > 0 && depth >= maxDepth {
		node.Truncated = true
		return node
	}

	ancestors[id] = true
	node.Children = make([]*TreeNode, 0, len(callers))
	for _, callerID := range callers {
		node.Children = append(node.Children, g.buildReverseNode(callerID, depth+1, maxDepth, ancestors))
	}
	delete(ancestors, id)
	return node
}

func cycleError(cycle []string) *exitcode.AppError {
	return exitcode.ConflictErr(
		"CYCLE_DETECTED",
		fmt.Sprintf("检测到预设循环引用：%s", strings.Join(cycle, " -> ")),
	).WithDetail("cycle", cycle)
}
