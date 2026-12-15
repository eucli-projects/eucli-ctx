package cli

import (
	"fmt"
	"strings"

	"eucli-ctx/internal/exitcode"
)

func (a *appContext) cmdIndex(args []string) error {
	sub := "show"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}
	if len(rest) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("index %s 不支持多余参数 %q", sub, rest[0]))
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}

	switch sub {
	case "show":
		idx, err := st.LoadIndex()
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(idx)
		}
		_, _ = fmt.Fprintf(a.stdout, "派生索引条目：%d 个（生成时间：%s）\n", len(idx.Entries), idx.GeneratedAt)
		for _, e := range idx.Entries {
			refInfo := ""
			if len(e.Refs) > 0 {
				refInfo = " -> " + strings.Join(e.Refs, ", ")
			}
			_, _ = fmt.Fprintf(a.stdout, "  %-22s [%-7s] v%d%s\n", e.ID, e.Kind, e.Version, refInfo)
		}
		return nil

	case "verify":
		res, err := st.VerifyIndex()
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(res)
		}
		if res.InSync {
			_, _ = fmt.Fprintf(a.stdout, "索引一致：共 %d 个预设，index.json 与事实源完全同步\n", res.Presets)
			return nil
		}
		_, _ = fmt.Fprintf(a.stdout, "索引漂移（预设 %d，索引 %d）：%s\n", res.Presets, res.Indexed, strings.Join(res.Issues, "；"))
		return exitcode.ConfigErr("INDEX_OUT_OF_SYNC", "派生索引与事实源不一致，请运行 ectx index rebuild 修复", nil)

	case "rebuild":
		idx, err := st.RebuildIndex()
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(idx)
		}
		_, _ = fmt.Fprintf(a.stdout, "已重建派生索引：共 %d 个预设，%d 个被引用节点\n", len(idx.Entries), len(idx.Callers))
		return nil

	default:
		return exitcode.InvalidArg(fmt.Sprintf("index 未知子命令 %q（支持 show / verify / rebuild）", sub))
	}
}
