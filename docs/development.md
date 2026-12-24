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
| 端到端与沙箱（默认云端 CI） | `verify-e2e` / `verify-e2e-local` | `verify-e2e` 默认经 `.dev-tools/cmd/ci-route` 路由到双平台云端 CI；离线本机跑黑盒 CLI E2E、测试数据沙箱与可复现构建请用 `verify-e2e-local` |
| 快速闭环（本机秒跑） | `verify-fast` | `verify-static` + `verify-unit` |
| 全量交付验收（默认云端 CI） | `verify-all` / `verify-all-local` | `verify-all` 默认经 `ci-route` 接管/触发云端双平台 CI（未推送时明确拦截提示）；离线本机全量运行请用 `verify-all-local` |

## 常用直调命令

- **正式可复现编译（Windows）**：`go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/ectx.exe ./cmd/ectx`
- **正式可复现编译（Linux）**：`CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/ectx ./cmd/ectx`
- **Linux 统一动作执行器**：`./.dev-tools/run-action.sh verify-fast`（离线全量 `./.dev-tools/run-action.sh verify-all-local`；已推送分支直接 `verify-all` 路由云端 CI）
- **单元测试与黑盒 E2E**：`go test -count=1 ./...`
- **性能基准采样**：`go test -run NONE -bench . -benchmem ./tests/...`
- **文档一跳与严格体检（直调）**：`edm check --strict .`（对应 `eucli-run.json` 的 `doc-check` 动作；`verify-static-lint` 亦默认执行 `edm check --mode source --strict`）
- **测试数据生成清单**：`go -C .dev-tools run ./cmd/eucli-testdata list`

## 跨平台与云端 CI

- 本工具支持 Windows（`windows-x86_64`）与 Linux（`linux-x86_64` / `linux-aarch64`）三平台运行与构建；数据目录文件锁与外部命令进程组终止在非 Windows 上采用 `flock` 与进程组信号隔离。
- 仓库通过 [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)（配置 `paths-ignore: ['**/*.md']`，纯文档改动跳过重型 CI）在 GitHub Actions 运行 `ubuntu-latest` + `windows-latest` 双平台全量验证（含 `golangci-lint`、`gitleaks`、SHA-256 校验安装的最新版 `edm`、Go 竞态单测、属性测试、E2E、测试数据沙箱与可复现构建），并在通过后构建三平台正式二进制；独立文档门禁 [`.github/workflows/doc-check.yml`](../.github/workflows/doc-check.yml) 调用 `eucli-projects/eucli-doc-manager/.github/workflows/reusable-doc-check.yml@main` 守护每次推送与 PR。
- 查看云端 CI 请使用低频命令：`eucli-run run eucli-ctx ci-status` 或 `eucli-run run eucli-ctx ci-watch -- <run-id>`。

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](../.github/workflows/release.yml)（例如 `gh workflow run release.yml -f dry_run=true` 预演，`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），成品发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。
