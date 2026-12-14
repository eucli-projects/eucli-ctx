> 归属：[文档总索引](./README.md)

# ECP v1 上游接入协议（`protocol`）

**Eucli Context Protocol v1（ECP v1）** 是 `ectx` 定义的统一上游接入契约。任何信息源（常驻服务、知识库 App、本地 CLI 或薄适配脚本）只需实现本协议的 `probe` 与 `fetch` 两项能力，即可零侵入接入 `ectx`。

---

## 一、通用约定

1. **协议版本固定为整型 `1`**：请求与响应顶层均须携带 `"protocolVersion": 1`；版本号不匹配时 `ectx` 立即判定为 `UPSTREAM_PROTOCOL_ERROR` 并报错退出。
2. **统一编解码**：UTF-8 JSON。
3. **参数不透明**：请求中的 `params` 为任意 JSON 对象，其键名与含义完全由上游自身定义，`ectx` 仅负责从预设透传（并在发送前完成 `{{var}}` 变量插值）。
4. **错误必须显式返回**：业务失败时，上游应返回 `ok: false` 与结构化 `error` 对象；禁止返回空成功响应掩盖故障。

---

## 二、两种传输绑定

### 2.1 `http` 传输（适合常驻服务 / 知识库 App）

上游注册一个基准地址 `endpoint`（如 `http://127.0.0.1:18420` 或 `https://example.com/api`，尾部 `/` 自动归一），挂载以下两条路径：

| 动作 | 方法与路径 | 说明 |
| --- | --- | --- |
| 探活与能力声明 | `GET <endpoint>/ecp/v1/probe` | 返回上游元信息与可选参数提示 |
| 上下文拉取 | `POST <endpoint>/ecp/v1/fetch` | 接收 JSON 请求体，返回标准上下文片段数组 |

`ectx` 发出的附加请求头：
- `Accept: application/json`（`fetch` 另带 `Content-Type: application/json`）
- `X-ECP-Version: 1`
- `X-ECP-Request-Id: <本次运行追踪标识>`
- `X-ECP-Timeout-Ms: <本步超时毫秒数>`
- 上游配置中显式登记的自定义请求头（如鉴权 `Authorization`）

### 2.2 `exec` 传输（适合本地 CLI / 脚本适配器）

上游注册可执行程序 `command` 及可选 `args`、`env`、`workDir`。

- **输入**：`ectx` 启动进程后，向其 `stdin` 写入**单个 JSON 对象**并关闭 `stdin`（请求体在标准字段基础上多一个 `"action": "probe" | "fetch"`）。
- **输出**：上游向 `stdout` 输出**单个 JSON 对象**（结构与 HTTP 响应完全一致）并退出。
- **诊断**：`stderr` 仅供日志与排错，不参与协议解析；非零退出且 `stdout` 无合法 ECP 错误信封时，`stderr` 摘要会附带在错误信息中。
- **超时清理**：超时或取消时，`ectx` 强制终止整棵子进程树，防止残留孤儿进程。

---

## 三、标准请求与响应信封

### 3.1 `probe` 请求（仅 `exec` 需要 stdin 请求体）

```json
{
  "protocolVersion": 1,
  "action": "probe",
  "requestId": "ectx-20261214023000-a1b2c3",
  "timeoutMs": 5000
}
```

### 3.2 `probe` 成功响应

```json
{
  "protocolVersion": 1,
  "ok": true,
  "provider": {
    "id": "my-kb",
    "name": "My Knowledge Service",
    "version": "1.0.0",
    "description": "Serves curated documents by ID"
  },
  "capabilities": {
    "supportsParams": true,
    "supportsBudget": true,
    "paramHints": [
      { "name": "repo", "type": "string", "required": true, "description": "Repository identifier" },
      { "name": "noteIds", "type": "string[]", "required": false, "description": "Target note IDs" }
    ]
  }
}
```

### 3.3 `fetch` 请求

```json
{
  "protocolVersion": 1,
  "action": "fetch",
  "requestId": "ectx-20261214023000-a1b2c3",
  "preset": "dev-init",
  "sourceId": "core-specs",
  "timeoutMs": 30000,
  "params": {
    "repo": "开发规范仓库",
    "noteIds": ["20261205204103396"]
  },
  "budget": {
    "maxChars": 0
  }
}
```

- HTTP 模式下 `action` 字段可省略或保留（`ectx` 始终写出以便同一反序列化结构复用）。
- `budget.maxChars` 为 `0` 表示调用方未设字符上限；非零时表示当前剩余字符预算参考值。

### 3.4 `fetch` 成功响应

```json
{
  "protocolVersion": 1,
  "ok": true,
  "items": [
    {
      "id": "20261205204103396",
      "title": "文档体系总规范",
      "source": "开发规范仓库 / Notes/2026-12/20261205204103396",
      "format": "markdown",
      "content": "# 正文内容...",
      "version": "1796694266044",
      "meta": {}
    }
  ],
  "warnings": ["可选提示文本（string[]）"]
}
```

字段约束：
- `items`（必填数组）：命中结果列表（可为空数组 `[]`，但不得缺失或为 `null`）。
- 片段 `content`（必填字符串）：上下文正文。
- 片段 `id`、`title`、`source`、`format`、`version`、`meta` 均为可选增强字段（`format` 缺省按 `text` 处理）。
- `warnings`（可选字符串数组 `string[]`）：上游附加提示。

### 3.5 标准错误响应（`probe` 与 `fetch` 通用）

```json
{
  "protocolVersion": 1,
  "ok": false,
  "error": {
    "code": "NOTE_NOT_FOUND",
    "message": "note 999 does not exist",
    "retryable": false
  }
}
```

---

## 四、超时与体量边界

- **分尺超时**：`ectx` 分别控制 `connectTimeoutMs`（HTTP 建连握手）、`probeTimeoutMs`（探活）与 `fetchTimeoutMs`（单步拉取），并将本步剩余超时通过 `timeoutMs` / `X-ECP-Timeout-Ms` 透传给上游。
- **响应体量上限**：单次上游响应字节数受 `maxResponseBytes` 约束（默认 10 MiB），超限立即拦截报 `UPSTREAM_PROTOCOL_ERROR`。

## 五、上游接入自检清单

1. 用 `ectx upstream set` 注册你的上游。
2. 运行 `ectx upstream probe <上游ID> --json`，确认返回 `ok: true` 及预期 `provider` 信息。
3. 建一条最小预设并运行 `ectx get <预设> --dry-run` 核对计划，再正式执行 `ectx get <预设>` 校验输出与错误路径。
