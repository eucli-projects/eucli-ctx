> 归属：[仓库总入口](../README.md)

# `.dev-tools`：开发工具与治理隔离区

本目录为独立的纯标准库 Go 模块（零第三方依赖），与产品源码及正式发版链路物理隔离。产品代码禁止导入本目录；同级 `cmd/*` 工具禁止互相导入，公共能力全部沉淀在 [common/](common/README.md)。

## 定位与禁区

- **定位**：按测试主题拆分为独立验证原子与 `eucli-ctx` 确定性测试数据生成器，覆盖静态门禁、文档与密钥扫描、跨清单单一事实源、多栈 Lint 与硬编码超时基线、测试体系元自检、自隔离/进程树、沙箱数据消费、可复现构建与性能基准。
- **禁区**：不实现产品业务逻辑；不修改仓库源码；不执行任何 Git 写操作；不接触宿主机真实便携数据目录或 `ECTX_DATA_DIR`。

## 目录导航

| 模块 / 命令 | 干嘛的 | 什么时候用 |
| --- | --- | --- |
| [common/](common/README.md) | 零依赖公共底座（自隔离、进程树、造数引擎、CI 路由、动作调度与预览原语） | 新增或扩展验证原子与业务造数主题时 |
| [cmd/run-actions/](cmd/run-actions/README.md) | 跨平台读取 `eucli-run.json` 顺序编排薄封装动作 | 本地或云端 CI 触发组合验证入口时 |
| [cmd/ci-route/](cmd/ci-route/README.md) | 将重型验证默认路由到云端 CI（结束后自动归档日志）并保留离线本地兜底 | 触发 `verify-all` / `verify-instances` 时 |
| [cmd/ci-logs/](cmd/ci-logs/README.md) | 云端测试与发版运行日志本机 100 次滚动归档工具（`ci-logs-sync`） | 增量补拉最近 100 次云端日志与汇总索引用于定期复盘时 |
| [cmd/eucli-testdata/](cmd/eucli-testdata/README.md) | `eucli-ctx` v2 确定性造数工具（`list` / `generate` / `clean`） | 外部目录注入确定性隔离数据与故障样本时 |
| [cmd/verify-doc-check/](cmd/verify-doc-check/README.md) | `edm` 严格一跳文档体检原子与双项负向反证 | 验证文档树零死链与一跳直达时 |
| [cmd/verify-secret-scan/](cmd/verify-secret-scan/README.md) | `gitleaks` 三模式脱敏密钥扫描原子与陷阱反证 | 验证工作区、暂存区与全历史零凭据泄露时 |
| [cmd/verify-static-lint/](cmd/verify-static-lint/README.md) | `gofmt` + `go build` + `go vet` + `golangci-lint` 静态代码检查原子 | 验证根仓与 `.dev-tools` 编译、类型与 Lint 基线时 |
| [cmd/verify-ssot/](cmd/verify-ssot/README.md) | 跨清单版本与 `eucli-cli.json` 一致性基线及单一事实源按仓定制引导原子 | 校验多清单版本单一事实源与发布清单一致性时 |
| [cmd/verify-lint-baseline/](cmd/verify-lint-baseline/README.md) | 递归多栈（Rust/TS/Python）严格 Lint 配置基线（`LINT-09/10/11`）与定制引导原子 | 核对多栈严格 Lint 配置与多子包扩展覆盖时 |
| [cmd/verify-timeout-baseline/](cmd/verify-timeout-baseline/README.md) | 全仓 Go 与 JS/TS 一刀切硬编码超时基线（`AP-01`）与定制引导原子 | 拦截裸写硬编码超时字面量并核查超时与活性管理时 |
| [cmd/verify-test-system/](cmd/verify-test-system/README.md) | 测试与治理体系合规元自检原子（含 `SIZE-01` 与 `CI-01`/`CI-02`） | 校验仓库测试体系自身是否遵守全部硬规范时 |
| [cmd/verify-isolation/](cmd/verify-isolation/README.md) | 自隔离会话、并发、锁/端口冲突与进程树清零验收原子 | 校验隔离底座与零污染承诺时 |
| [cmd/verify-testdata/](cmd/verify-testdata/README.md) | 造数确定性指纹、追加保旧、路径守卫、清理与真实 `ectx` 消费验收原子 | 校验测试数据生成器全生命周期与端到端样本契约时 |
| [cmd/verify-repro-build/](cmd/verify-repro-build/README.md) | 双目录独立缓存逐字节 SHA-256 可复现构建验收原子 | 校验 `ectx` 构建参数可复现性与工作区零污染时 |
| [cmd/verify-benchmark/](cmd/verify-benchmark/README.md) | 预热多轮中位数/P95 与基线回归性能验收原子 | 验证绝对耗时上限或防止性能静默退化时 |

## 按仓定制占位入口

以下适用于本纯离线 Go CLI 仓库的按仓定制入口默认未实现，通过 `verify-placeholders` 接入 `verify-instances-local`；运行即打印适用条件、补全方向与丢弃说明（均支持 `--json`）：

| 占位入口 | 对应场景 |
| --- | --- |
| [cmd/verify-data-migration/](cmd/verify-data-migration/README.md) | 数据迁移与故障恢复安全（v2 持久化结构跨版升级、回滚与局部损坏防护） |
| [cmd/verify-subprocess-safety/](cmd/verify-subprocess-safety/README.md) | 子进程限流与进程树安全终止（外部命令预设的洪峰截断与整树回收） |
| [cmd/verify-path-centralization/](cmd/verify-path-centralization/README.md) | 路径与文件名函数化归口（去硬拼接） |

## 常用直调与自测

日常分层编排统一收口在根目录 [eucli-run.json](../eucli-run.json)（快速闭环：`go -C .dev-tools run ./cmd/run-actions --root .. verify-fast`；离线全量：`verify-all-local`；云端路由：`verify-all` / `verify-instances`）。工具模块自身单元测试：

```text
go -C .dev-tools test -count=1 ./...
```
