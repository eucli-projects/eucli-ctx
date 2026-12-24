> 归属：[仓库总入口](../README.md)

# 开发工具总索引

本目录收纳 `eucli-ctx`（`ectx`）的开发期验证工具与测试数据生成器。全部工具为独立 Go 模块（仅使用标准库、零第三方依赖），不进入产品运行时，也不与根 `go.mod` 共享编译产物。

## 定位与禁区

- **定位**：按测试主题拆分为独立原子工具，覆盖静态门禁、密钥防泄露扫描、测试数据生成与沙箱消费验证、双次构建可复现性核验。
- **禁区**：不实现产品业务逻辑；不修改仓库源码；不执行任何 Git 写操作；不接触宿主机真实便携数据目录或 `ECTX_DATA_DIR`。

## 工具导航

| 工具 | 干嘛的 | 什么时候用 |
| --- | --- | --- |
| `verify-static-lint`（[cmd/verify-static-lint/main.go](./cmd/verify-static-lint/main.go)） | 版本与发布清单一致性、`gofmt`、`go vet`、`golangci-lint`（根仓与开发套件）及 `edm check --mode source --strict` 文档与一跳直达体检（自测含两跳与死链负向反证） | 提交前或交付自验时 |
| `verify-secret-scan`（[cmd/verify-secret-scan/main.go](./cmd/verify-secret-scan/main.go)） | 以仓根 `.gitleaks.toml` 执行工作区、暂存区与全量 Git 历史密钥扫描（自测含隔离临时目录负向反证） | 提交前、推送前或定期安全自检时 |
| `eucli-testdata`（[cmd/eucli-testdata/main.go](./cmd/eucli-testdata/main.go)） | 测试数据即代码生成器：必备基底 + 主题原子 + 自由叠层预设，固定种子确定性产出，外部目录注入 | 需要演练数据、批量随机预设图、降级/损坏样本时 |
| `verify-testdata`（[cmd/verify-testdata/main.go](./cmd/verify-testdata/main.go)） | 在系统临时沙箱验证同种子确定性、追加与重置防护，并以真实 `ectx` 二进制消费生成样本且核验零污染 | 验证数据生成器与端到端样本契约时 |
| `verify-repro-build`（[cmd/verify-repro-build/main.go](./cmd/verify-repro-build/main.go)） | 在两处独立临时目录双次构建正式二进制，核对 SHA-256 逐字节一致与版本号匹配 | 发版前或修改构建参数后核验可复现性时 |
| `ci-route`（[cmd/ci-route/main.go](./cmd/ci-route/main.go)） | 重型验证默认云端 CI 路由器：核验分支已推送后自动接管/触发 GitHub Actions CI（低频 30 秒等待），离线可用 `*-local` | 理解 `verify-all` / `verify-e2e` 默认路由云端 CI 的逻辑时 |

## 核心调用方式

日常分层编排统一收口在根目录 [eucli-run.json](../eucli-run.json)（轻量 `verify-static` / `verify-unit` / `verify-fast` 默认本机执行；重型 `verify-e2e` / `verify-all` 默认经 `ci-route` 路由到云端 CI，离线本机兜底用 `verify-e2e-local` / `verify-all-local`），Linux 下可通过 `./.dev-tools/run-action.sh <action>` 直接按同一清单执行。各原子也可直接单调（均支持 `--help`）：

```text
go -C .dev-tools run ./cmd/verify-static-lint --root ..
go -C .dev-tools run ./cmd/verify-secret-scan --root .. --mode all
go -C .dev-tools run ./cmd/eucli-testdata list
go -C .dev-tools run ./cmd/eucli-testdata generate --out <外部目录> --preset showcase --seed 20261214
go -C .dev-tools run ./cmd/verify-testdata --root ..
go -C .dev-tools run ./cmd/verify-repro-build --root ..
```

## 读写范围与产物落点

- 静态检查与密钥扫描对源码仓纯只读；负向反证样本只在系统临时目录现场合成并在测试结束立即销毁。
- `eucli-testdata` 只写入 `--out` 显式指定的外部目录，拒绝源码仓内部、盘符根、系统目录及与 `ECTX_DATA_DIR` 重叠的路径；`--reset` 仅清理带 `.eucli-testdata.json` 标记的目录。
- `verify-testdata` 与 `verify-repro-build` 仅在系统临时目录落盘，运行结束自动清理并核对仓根 `git status` 前后快照一致。

## 构建与自测

```text
go -C .dev-tools test -count=1 ./...
```
