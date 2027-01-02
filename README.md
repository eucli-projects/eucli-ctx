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
- **改动验收与造数**：统一走 [eucli-run.json](eucli-run.json) 动作（本机快速闭环跑 `go -C .dev-tools run ./cmd/run-actions --root .. verify-fast`，重型 `verify-instances` / `verify-all` 默认经 `ci-route` 走云端 CI，离线用 `*-local`；演练与异常样本用 [测试数据生成器](.dev-tools/cmd/eucli-testdata/README.md)）。

## 完整总目录

### 一、使用、设计与开发文档（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [体系概览](docs/overview.md) | “唯一预设”心智模型、平级命名空间、零上游改造成本与自定义顶层导读机制 | 首次接触 `ectx` 或理解整体架构时 |
| [预设形态与写入规范](docs/presets.md) | 文本型与程序型预设、命令行/文件/JSON 写入通道、乐观锁与防误删保护 | 登记外部命令、撰写文本预设或通过 JSON 更新时 |
| [占位符嵌套与引用图](docs/nesting.md) | 占位符语法与转义、无限嵌套、双关口防回环、菱形缓存与正反向依赖树 | 编排多层嵌套预设、排查环路或评估改动影响面时 |
| [日常检索与钩子用法](docs/usage.md) | 跨类型检索、派生 JSON 索引校验重建、便携数据目录、语义退出码与 AI 钩子 | 日常检索运维、接入自动化脚本或配置 AI 启动钩子时 |
| [构建与验证](docs/development.md) | 本地可复现编译、静态门禁、单元/属性/E2E 测试与双平台云端 CI 协作流 | 修改源码、扩展能力或执行交付自验时 |

### 二、仓库清单与开发支撑底座（[开发工具总索引](.dev-tools/README.md)）

| 工具 / 清单 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [动作编排清单 (`eucli-run.json`)](eucli-run.json) | 底层验证原子与跨平台分层组合编排（`verify-fast` / `verify-instances` / `verify-all` / `*-local` / `ci-*`） | 执行本地构建、测试或云端 CI 路由验收时 |
| [发布通道清单 (`eucli-cli.json`)](eucli-cli.json) | `eucli-cli` 跨平台打包与版本校验清单 | 本地打包或核对发版产物清单时 |
| [模板版本印记 (`eucli-templates.json`)](eucli-templates.json) | 登记本仓对齐的上游模板基座与三段式版本号 | 核对上游模板版本或按差量同步模板升级时 |
| [共享支撑底座 (`common/`)](.dev-tools/common/README.md) | 零依赖公共支撑：自隔离会话、进程树回收、哨兵目录、零污染守卫、造数引擎与 CI 路由 | 维护或扩展仓库级验证原子时 |
| [跨平台动作执行器 (`run-actions`)](.dev-tools/cmd/run-actions/README.md) | 按 `eucli-run.json` 顺序编排薄封装动作并带循环调用栈保护 | 维护分层验证入口时 |
| [云端 CI 路由器 (`ci-route`)](.dev-tools/cmd/ci-route/README.md) | 将 `verify-all` / `verify-instances` 默认路由云端 CI（跑完自动归档日志）并保留 `*-local` 兜底 | 排查云端验证路由或离线兜底时 |
| [云端日志滚动档案 (`ci-logs`)](.dev-tools/cmd/ci-logs/README.md) | 增量拉取最近 100 次云端测试与发版完整日志、作业耗时与汇总索引，自适应单仓/多分支空间落点并自带局部忽略 | 定期复盘云端耗时瓶颈、偶发抖动与历史失败根因时 |
| [测试数据生成器 (`eucli-testdata`)](.dev-tools/cmd/eucli-testdata/README.md) | `eucli-ctx` v2 确定性外部目录测试数据生成器（`list` / `generate` / `clean`） | 准备隔离演练、压测或异常故障数据时 |

### 三、独立验证原子（均可独立直调且自带负向反证）

| 验证原子 | 干嘛的 | 覆盖边界 |
| --- | --- | --- |
| [静态文档体检 (`verify-doc-check`)](.dev-tools/cmd/verify-doc-check/README.md) | `edm` 严格一跳文档门禁与双项负向反证 | 死链、野文档、一跳深度与依赖锚点 |
| [静态密钥扫描 (`verify-secret-scan`)](.dev-tools/cmd/verify-secret-scan/README.md) | `gitleaks` 三模式脱敏扫描与陷阱负向反证 | 工作区、暂存区、全历史与官方规则继承 |
| [静态代码检查 (`verify-static-lint`)](.dev-tools/cmd/verify-static-lint/README.md) | `gofmt`、`go build`、`go vet` 与 `golangci-lint` | 根 CLI 模块与 `.dev-tools` 双模块基线门禁 |
| [单一事实源基线 (`verify-ssot`)](.dev-tools/cmd/verify-ssot/README.md) | 通用基线 + 模板提示：核对现存根清单版本与 `eucli-cli.json` 发布清单一致性并输出五类单一事实源核查方向 | 跨清单版本漂移、发布清单随包校验与 `template_baseline` 定制引导 |
| [多栈 Lint 配置基线 (`verify-lint-baseline`)](.dev-tools/cmd/verify-lint-baseline/README.md) | 通用基线 + 模板提示：递归扫描并核对现存 Rust/TS/Python 严格 Lint 配置基线（`LINT-09/10/11`）并输出多栈扩展清单 | 嵌套子项目与 Cargo workspace 继承覆盖、无对应栈自动跳过与 `template_baseline` 定制引导 |
| [硬编码超时反模式基线 (`verify-timeout-baseline`)](.dev-tools/cmd/verify-timeout-baseline/README.md) | 通用基线 + 模板提示：全仓扫描非测试 Go 与 JS/TS 裸写硬编码超时（`AP-01`）并输出定制清单 | Go `http.Client.Timeout` / `context.WithTimeout`、JS/TS `AbortSignal.timeout` 拦截与 `template_baseline` 定制引导 |
| [测试体系元自检 (`verify-test-system`)](.dev-tools/cmd/verify-test-system/README.md) | 校验测试治理体系自身全部技术栈无关硬规范 | 隔离、原子、`.golangci.yml`/密钥/Git/CI 并发与防重触发（`CI-01`/`CI-02`）、文件行数（`SIZE-01`）、一跳文档与洁净度 |
| [隔离与进程树自检 (`verify-isolation`)](.dev-tools/cmd/verify-isolation/README.md) | 真实探针黑盒验证五项隔离与进程树不变量 | 并发、锁/端口冲突、优先级、孙进程清零与零污染 |
| [测试数据端到端验收 (`verify-testdata`)](.dev-tools/cmd/verify-testdata/README.md) | 校验造数确定性指纹、追加保旧、路径守卫、清理与真实 `ectx` 全场景消费 | 全生命周期、真实二进制消费与源码树零污染 |
| [可复现构建验收 (`verify-repro-build`)](.dev-tools/cmd/verify-repro-build/README.md) | 双目录独立缓存验证正式 `ectx` 二进制 SHA-256 逐字节一致 | 校验 `./cmd/ectx` 可复现构建、`--version` 探针与零污染 |
| [性能基准验收 (`verify-benchmark`)](.dev-tools/cmd/verify-benchmark/README.md) | 预热加多轮采样的中位数/P95 性能门禁原子 | 内置自基准与外部命令基准、绝对阈值与基线 JSON 回归退化双重门禁 |

### 四、按仓定制占位入口（运行即提示补全或删除）

| 占位入口 | 对应场景 | 处理方式 |
| --- | --- | --- |
| [数据迁移与恢复 (`verify-data-migration`)](.dev-tools/cmd/verify-data-migration/README.md) | 本地 v2 持久化跨版本升级、旧版兼容、回滚与局部损坏防护 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [子进程安全与进程树 (`verify-subprocess-safety`)](.dev-tools/cmd/verify-subprocess-safety/README.md) | 外部命令预设派生子进程的限流、防洪与整棵进程树清理 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [路径与文件名函数化归口 (`verify-path-centralization`)](.dev-tools/cmd/verify-path-centralization/README.md) | 业务配置、数据、缓存、日志等路径与文件名收敛到入口函数派生（去硬拼接） | 运行查看指引；适用时就地替换，不适用直接删除 |

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（或命令行执行 `gh workflow run release.yml -f dry_run=true` 预演、`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），构建产物后发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。

<!-- edm-dep: eucli-run.json @ 12c7cdff16a5 -->
