> 归属：[文档总索引](./README.md)

# 构建与验证（`development`）

本仓库采用纯标准库 Go 实现，零第三方依赖，离线即可完成编译、静态治理与全量验证。全部底层验证原子与上层薄封装编排统一收口在 [eucli-run.json](../eucli-run.json)，开发期验证套件见 [.dev-tools/README.md](../.dev-tools/README.md)。

## 环境要求

- Go 1.24 及以上（当前开发基线为 Go 1.27）
- 静态门禁依赖本机 `golangci-lint`（v2）、`gitleaks`（v8+）与 `edm`

## 分层验证入口

| 层次 | 动作名 | 覆盖内容 |
| --- | --- | --- |
| 静态门禁 | `verify-static` | 版本与发布清单一致、`gofmt`、`go vet`、`golangci-lint`（根仓与 `.dev-tools`）、`edm` 文档体检及 `gitleaks` 全模式密钥扫描 |
| 单元与属性 | `verify-unit` | 核心包单元测试、随机 DAG 属性与占位符模糊不变量测试及 `.dev-tools` 工具自测（含密钥扫描隔离负向反证） |
| 端到端与沙箱 | `verify-e2e` | 黑盒 CLI 全流程端到端测试、测试数据生成器确定性与沙箱消费验证、双次构建 SHA-256 可复现性验证 |
| 快速闭环 | `verify-fast` | `verify-static` + `verify-unit` |
| 全量交付验收 | `verify-all` | `verify-static` + `verify-unit` + `verify-e2e` |

## 常用直调命令

- **正式可复现编译**：`go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/ectx.exe ./cmd/ectx`
- **单元测试与黑盒 E2E**：`go test -count=1 ./...`
- **性能基准采样**：`go test -run NONE -bench . -benchmem ./tests/...`
- **测试数据生成清单**：`go -C .dev-tools run ./cmd/eucli-testdata list`
