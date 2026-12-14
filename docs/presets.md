> 归属：[文档总索引](./README.md)

# 预设编排与安全写入（`presets`）

预设是 `ectx` 的核心资产，用一份声明式 JSON 配方把多源上下文检索固定成单一调用入口。

---

## 一、预设数据结构

单条预设定义（通过 `ectx preset set <名称> --file <路径|->` 写入）：

```json
{
  "description": "研发任务开场必读上下文",
  "tags": ["dev", "onboarding"],
  "includes": ["doc-standards", "test-standards"],
  "vars": {
    "repo": {
      "required": false,
      "default": "开发规范仓库",
      "description": "目标规范仓库名"
    }
  },
  "sources": [
    {
      "id": "cli-spec",
      "title": "CLI 本体设计规范",
      "upstream": "hypercortex",
      "params": {
        "repo": "{{repo}}",
        "noteIds": ["20261206113649188"]
      },
      "optional": false,
      "timeoutMs": 15000
    }
  ]
}
```

---

## 二、组合展开与确定性顺序

1. **深度优先展开 `includes`**：先展开被引用的子预设，再执行当前预设自身的 `sources`。
2. **菱形依赖自动去重**：若多个分支引用了同一子预设，只在首次遇到时拉取一次，不重复灌入上下文。
3. **环依赖硬拦截**：`includes` 形成环路时，在校验与执行前即刻报错（退出码 `2`）。

---

## 三、变量插值规则

- 在预设的 `sources[].params` 任意字符串值（递归支持对象与数组）中，可使用 `{{变量名}}` 占位符。
- 变量名须在当前预设或其展开链路中声明于 `vars`（或由调用方通过 `--var k=v` / `--vars-file` 显式传入）。
- 优先级：命令行显式传入 > `vars` 默认值。
- **未解析占位符硬拦截**：若 `required: true` 缺失或存在任何未赋值的 `{{变量名}}`，在发往上游前即报错中止，绝不把残缺字面量发给上游。

---

## 四、失败边界与可选降级

- 默认所有来源均为**必选（`optional: false`）**：任意必选来源失败，`ectx get` 整体失败并返回退出码 `4`，绝不吐出貌似正常的残缺正文。
- 仅当来源显式标记 `"optional": true` 时，该来源失败才会降级为显式告警，同时出现在文本输出的告警区与 `--json` 的 `warnings` 数组中。

---

## 五、安全写入与引用保护

1. **离线校验**：随时运行 `ectx preset validate --all` 检查缺失上游、悬空 `includes`、环路及非法配置。
2. **预演模式**：`ectx preset set/remove --dry-run` 与 `ectx get --dry-run` 只输出计划与影响范围，零副作用。
3. **乐观锁**：每次保存均递增版本号，写命令传入 `--expected-version <N>` 可防并发覆盖（版本不匹配返回退出码 `6`）。
4. **引用保护**：删除仍被预设引用的上游，或删除仍被其他预设 `includes` 的子预设时，默认拦截（退出码 `6`），需显式 `--force` 方可强制删除。
