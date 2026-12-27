> 归属：[文档总索引](./README.md)

# 构建与验证（`development`）

本仓库采用纯标准库 Go 实现，零第三方依赖，离线即可完成编译、静态治理与全量验证。全部底层验证原子与跨平台纯 Go 薄封装编排统一收口在 [eucli-run.json](../eucli-run.json)，开发期验证与治理底座（对齐 [eucli-templates.json](../eucli-templates.json) 中登记的上游模板版本）见 [.dev-tools/README.md](../.dev-tools/README.md)。

## 环境要求

- Go 1.24 及以上
- 静态门禁依赖本机 `golangci-lint`（v2）、`gitleaks`（v8+）与 `edm`

## 分层验证入口

| 层次 | 动作名 | 覆盖内容 |
| --- | --- | --- |
| 静态门禁 | `verify-static` | `gofmt` / `go build` / `go vet` / `golangci-lint`（根仓与 `.dev-tools`）、`gitleaks` 全模式脱敏扫描、`edm` 一跳文档体检、跨清单与 `eucli-cli.json` 单一事实源基线、多栈 Lint 与防硬编码超时基线及测试体系元自检 |
| 单元与契约 | `verify-unit` | 核心包单元测试、版本与发布清单契约测试、随机 DAG 属性与占位符模糊不变量测试及 `.dev-tools` 工具自测（含密钥、文档与 Lint 隔离负向反证） |
| 快速闭环（本机秒跑） | `verify-fast` | `verify-static` + `verify-unit` |
| 实机与沙箱（默认云端 CI） | `verify-instances` / `verify-instances-local` | `verify-instances` 默认经 `.dev-tools/cmd/ci-route` 路由到双平台云端 CI；离线本机跑黑盒 CLI E2E、隔离探针、测试数据沙箱消费、可复现构建、性能基准与按仓定制占位提醒请用 `verify-instances-local` |
| 全量交付验收（默认云端 CI） | `verify-all` / `verify-all-local` | `verify-all` 默认经 `ci-route` 接管/触发云端双平台 CI（未推送时明确拦截提示）；离线本机全量运行请用 `verify-all-local` |

## 常用直调命令

- **正式可复现编译（Windows）**：`go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/ectx.exe ./cmd/ectx`
- **正式可复现编译（Linux）**：`CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/ectx ./cmd/ectx`
- **跨平台统一动作执行器**：`go -C .dev-tools run ./cmd/run-actions --root .. verify-fast`（离线全量 `verify-all-local`；已推送分支直接 `verify-all` 路由云端 CI）
- **单元测试与黑盒 E2E**：`go test -count=1 ./...`
- **性能基准采样**：`go test -run NONE -bench . -benchmem ./tests/...`
- **文档一跳与严格体检（直调）**：`edm check --mode source --strict .`（对应 `eucli-run.json` 的 `doc-check` 与 `atom-doc-check`）
- **测试数据生成清单**：`go -C .dev-tools run ./cmd/eucli-testdata list`

## 跨平台与云端 CI

- 本工具支持 Windows（`windows-x86_64`）与 Linux（`linux-x86_64` / `linux-aarch64`）三平台运行与构建；数据目录文件锁与外部命令进程组终止在非 Windows 上采用 `flock` 与进程组信号隔离。
- 仓库通过 [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)（通过 `paths` 忽略非内嵌纯文档变更，同时放行内嵌进二进制的 `docs/*.md`）在 GitHub Actions 运行 `ubuntu-latest` + `windows-latest` 双平台全量验证（统一经 `run-actions verify-all-local` 执行，含 `golangci-lint`、SHA-256 校验安装的 `gitleaks` 与最新版 `edm`、Linux Go 竞态单测，以及通过后的三平台正式二进制构建）；独立文档门禁 [`.github/workflows/doc-check.yml`](../.github/workflows/doc-check.yml) 调用 `eucli-projects/eucli-doc-manager/.github/workflows/reusable-doc-check.yml@main` 守护每次推送与 PR。
- 查看云端 CI 请使用低频命令：`eucli-run run eucli-ctx ci-status` 或 `eucli-run run eucli-ctx ci-watch -- <run-id>`。

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](../.github/workflows/release.yml)（例如 `gh workflow run release.yml -f dry_run=true` 预演，`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），成品发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。
