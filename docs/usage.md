> 归属：[文档总索引](./README.md)

# 日常检索、索引维护、退出码与钩子用法（`usage`）

---

## 一、典型工作流

1. **摸清现有能力**：先跑 `ectx portal` 查看自定义顶层导读；需要定位具体项时跑 `ectx search <关键词>` 或 `ectx preset list`。
2. **登记与组合**：用 `ectx preset set` 分别登记外部命令与本地文本，用 `ectx preset tree <ID> --depth 2` 核对嵌套层级，用 `ectx preset callers <ID>` 核对被引用关系。
3. **预演与拉取**：先用 `ectx get <ID> --dry-run` 检查将触发哪些外部命令，再跑 `ectx get <ID>` 获取最终拼装好的上下文纯文本（适合直接管道给 AI 或作为会话启动钩子）。

---

## 二、跨类型检索（`search`）

`ectx search <关键词>` 同时覆盖文本型预设与程序型预设：

- 检索字段：预设 ID、简介、标签、文本正文（带命中行号与摘要）、外部命令名、参数、工作目录及非敏感环境变量。
- 过滤选项：`--kind text|command`、`--tag <TAG>`、`--case-sensitive`、`--limit N`、`--json`。
- 排序确定：精确 ID 命中 > ID 子串 > 简介与标签 > 正文与命令，同分按 ID 字典序排列。

---

## 三、派生 JSON 索引维护

`index.json` 在每次命令行写入时自动原子同步。若怀疑外部工具改动了数据目录，可随时使用：

- `ectx index show`：查看当前索引条目与正向引用摘要。
- `ectx index verify`：比对 `index.json` 与事实源预设文件是否一致，漂移时返回非零退出码。
- `ectx index rebuild`：从事实源无损重建 `index.json`。

---

## 四、便携数据目录与安全守则

数据目录按以下优先级解析，且**绝不静默回退**：

1. 全局参数 `--data-dir <DIR>`
2. 环境变量 `ECTX_DATA_DIR`
3. 便携默认：`<可执行文件同目录>/ectx-data`（绝不依赖当前工作目录 CWD）

若显式指定了空值或指向普通文件的路径，立即报错退出（退出码 `3`）。

---

## 五、语义化退出码

| 退出码 | 语义 | 典型机器错误码 |
| --- | --- | --- |
| `0` | 成功 | — |
| `1` | 内部错误 | `INTERNAL_ERROR` |
| `2` | 参数、校验或占位符语法错误 | `INVALID_ARGUMENT`、`VALIDATION_FAILED`、`PLACEHOLDER_SYNTAX_ERROR` |
| `3` | 配置、数据目录或存储/索引损坏 | `DATA_DIR_INVALID`、`CONFIG_INVALID`、`STORE_CORRUPT`、`INDEX_OUT_OF_SYNC` |
| `4` | 外部命令失败、超时或输出超限 | `COMMAND_FAILED`、`COMMAND_TIMEOUT`、`COMMAND_NOT_FOUND`、`OUTPUT_TOO_LARGE` |
| `5` | 目标不存在或引用断裂 | `PRESET_NOT_FOUND`、`DANGLING_REFERENCE`、`GUIDE_NOT_FOUND` |
| `6` | 并发版本冲突、循环引用或仍被引用 | `VERSION_CONFLICT`、`CYCLE_DETECTED`、`PRESET_IN_USE` |
