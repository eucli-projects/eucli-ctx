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

## 场景速查

- **摸清能力与日常拉取**：先看 `ectx portal`（顶层导读）或 `ectx guide`（离线内嵌指南），查项用 `ectx search`，执行前先跑 `ectx get <ID> --dry-run` 预演外部命令。
- **登记预设与排查嵌套**：统一通过 `ectx preset set` / `patch` 写入，编排多层占位符先用 `ectx preset tree` / `callers` / `validate` 核对依赖图与影响面。
- **改动验收与造数**：统一走 [eucli-run.json](eucli-run.json) 动作（轻检本机跑 `verify-static` / `verify-unit` / `verify-fast`，重型 `verify-e2e` / `verify-all` 默认经 `ci-route` 走云端 CI，离线用 `*-local`；演练与异常样本用 [开发工具总索引](.dev-tools/README.md) 中的 `eucli-testdata`）。

## 完整总目录

### 一、使用、设计与开发文档（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [体系概览](docs/overview.md) | “唯一预设”心智模型、平级命名空间、零上游改造成本与自定义顶层导读机制 | 首次接触 `ectx` 或理解整体架构时 |
| [预设形态与写入规范](docs/presets.md) | 文本型与程序型预设、命令行/文件/JSON 写入通道、乐观锁与防误删保护 | 登记外部命令、撰写文本预设或通过 JSON 更新时 |
| [占位符嵌套与引用图](docs/nesting.md) | 占位符语法与转义、无限嵌套、双关口防回环、菱形缓存与正反向依赖树 | 编排多层嵌套预设、排查环路或评估改动影响面时 |
| [日常检索与钩子用法](docs/usage.md) | 跨类型检索、派生 JSON 索引校验重建、便携数据目录、语义退出码与 AI 钩子 | 日常检索运维、接入自动化脚本或配置 AI 启动钩子时 |
| [构建与验证](docs/development.md) | 本地可复现编译、静态门禁、单元/属性/E2E 测试与双平台云端 CI 协作流 | 修改源码、扩展能力或执行交付自验时 |

### 二、开发工具与仓库清单

| 工具 / 清单 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [开发工具总索引](.dev-tools/README.md) | 独立 Go 工具模块索引：`verify-static-lint`、`verify-secret-scan`、`eucli-testdata`、`verify-testdata`、`verify-repro-build` 与 `ci-route` | 执行静态门禁、生成演练数据、跑沙箱/可复现验证或自测工具链时 |
| [动作编排清单 (`eucli-run.json`)](eucli-run.json) | 底层验证原子与分层组合编排（`verify-fast` / `verify-all` / `*-local` / `ci-*`） | 执行本地构建、测试或云端 CI 路由验收时 |
| [发布通道清单 (`eucli-cli.json`)](eucli-cli.json) | `eucli-cli` 跨平台打包与版本校验清单 | 本地打包或核对发版产物清单时 |

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（或命令行执行 `gh workflow run release.yml -f dry_run=true` 预演、`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），构建产物后发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。

<!-- edm-dep: eucli-run.json @ b5e80efd99d9 -->
