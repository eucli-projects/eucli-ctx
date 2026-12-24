# eucli-ctx

面向 AI 与自动化流程的极简统一预设上下文聚合命令行工具（可执行程序与命令简称：`ectx`）。

## 定位

**负责**

- 将一切上下文获取收敛为唯一的平级“**预设**”实体：本地撰写型文本预设（`text`）与零协议外部程序预设（`command`）。
- 支持文本预设中的占位符无限嵌套、双关口防回环（写入静态查环 + 运行前全链路预检）、双向依赖树查看与跨类型全文/命令检索。
- 提供可自由维护的自定义顶层导读（`portal`）、纯标准库 JSON 事实源与自动同步派生索引，以及结构化 `--json` 与语义化退出码。

**绝不负责**

- 要求任何外部 App 或上游服务改造代码或实现私有协议（外部命令只需原样输出标准输出文本）。
- 绑定下游使用场景（由 AI 主动按需执行，或作为会话启动钩子自动注入，均由调用方决定）。
- 改写当前工作目录（CWD）或任何外部业务项目文件。

## 导航

| 文档 / 清单 | 干嘛的 | 什么时候必读 |
| --- | --- | --- |
| [docs/README.md](./docs/README.md) | 对外文档总索引：核心理念、预设写入规范、占位符嵌套与双向图、检索索引与构建验证 | 首次使用 `ectx`、编写嵌套预设、维护顶层导读或参与开发验证时 |
| [.dev-tools/README.md](./.dev-tools/README.md) | 开发工具与验证原子总索引：静态门禁、密钥扫描、测试数据生成器、沙箱消费与可复现构建验证 | 执行静态门禁、生成测试数据、跑全量验证或自测工具链时 |
| [eucli-cli.json](./eucli-cli.json) | `eucli-cli` 发布通道清单 | 本地打包或接入发布流水线时 |
| [eucli-run.json](./eucli-run.json) | 原子验证动作与分层组合编排（`verify-fast` / `verify-all`） | 执行本地构建或自动化验收时 |

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（或命令行执行 `gh workflow run release.yml -f dry_run=true` 预演、`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），构建产物后发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。
