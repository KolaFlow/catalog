# KolaFlow Catalog Go 重构、技术栈与 `main` / `data` 分支分离架构

> 关联总控：[#43](https://github.com/KolaFlow/catalog/issues/43)（工作线 A [#45](https://github.com/KolaFlow/catalog/issues/45)、工作线 B [#44](https://github.com/KolaFlow/catalog/issues/44)、P0 专项 [#46](https://github.com/KolaFlow/catalog/issues/46)）

## 1. 最终技术栈与依赖锁定清单

| 功能 | 选型 | 锁定版本 | 许可证 | 使用边界 |
|---|---|---|---|---|
| 核心语言 | Go | `1.27.5` | BSD-3-Clause | 唯一核心工程语言 |
| CLI 框架 | `github.com/spf13/cobra` | `v1.10.2` | Apache-2.0 | `cmd/catalog` 统一 10 子命令（保留 `cmd/feeds` 兼容入口） |
| GitHub REST API | `github.com/google/go-github/v72` | `v72.0.0` | BSD-3-Clause | `internal/drift` 及 `internal/httpx.NewGitHubClient`；GraphQL 批查保留 `net/http` |
| 并发任务管理 | `golang.org/x/sync/errgroup` | `v0.25.0` | BSD-3-Clause | `catalogsync` 88 源外层受控并发 |
| 请求限流 | `golang.org/x/time/rate` | `v0.16.0` | BSD-3-Clause | `internal/httpx` 共享令牌桶限流 |
| 数据契约校验 | `github.com/santhosh-tekuri/jsonschema/v6` | `v6.0.3` | Apache-2.0 | 仅用于顶层配置/发布契约（不进 1,787 行热路径） |
| 结构化日志 / 指纹 / JSON | Go 标准库 | `1.27.5` | BSD-3-Clause | `log/slog`、`crypto/sha256`、`encoding/json`、`net/http` |
| 任务管理 | Taskfile | `v3` | MIT | `Taskfile.yml` 统一本地入口 |
| 质量与安全 | `golangci-lint` / `govulncheck` / `actionlint` / `zizmor` | CI 驱动 | — | 仅在 `push`/`pull_request` 执行，零定时轮询开销 |
| 发布解耦 | `internal/publisher` | — | — | `GitPublisher`（Orphan `data`）+ 预留 `PagesPublisher` / `ReleasePublisher` |

> 本阶段**不引入**：Rust（仅外部 DC 生成器预编译缓存）、SQLite/Redis/PostgreSQL、GJSON/Koanf/Viper、GoReleaser、n8n/Temporal/Kafka、额外付费服务。

## 2. 总体架构

```text
                      ┌─────────────────────────────────────┐
                      │         main (源码与人工维护)         │
                      │ cmd/catalog  cmd/feeds  internal/   │
                      │ catalog/{sources,authors,taxonomy,  │
                      │ aliases,provenance,icon-overrides}  │
                      └──────────────────┬──────────────────┘
                                         │
                                         ▼
              ┌───────────────────────────────────────────────────┐
              │       Catalog Go Engine (`catalog` Cobra CLI)     │
              │  · GraphQL tree OID 批查短路 (未变更源 0 REST)     │
              │  · errgroup 外层并发 + rate.Limiter + HTTP 连接池  │
              │  · ETag / Last-Modified 304 条件请求缓存           │
              │  · Semantic Diff + SHA-256 确定性指纹              │
              │  · JSON Schema Draft 2020-12 顶层契约校验          │
              └──────────────────────────┬────────────────────────┘
                                         │
                                         ▼
                                  dist/ Artifacts
                                         │
                                         ▼
                              ┌────────────────────┐
                              │     Publisher      │
                              └─────────┬──────────┘
                         ┌──────────────┼──────────────┐
                         ▼              ▼              ▼
                  GitPublisher   PagesPublisher  ReleasePublisher
                  (本阶段实现)     (后续阶段预留)    (后续阶段预留)
                         │
                         ▼
               orphan `data` branch
          (仅实质变更时提交，main 0 Commit)
```

## 3. 统一 Cobra CLI（`cmd/catalog`）

- `catalog sync`：增量同步（默认启用 GraphQL tree-OID 短路 + `errgroup` + `rate` + ETag；`--full` 强制全量重建）
- `catalog reconcile`：变动追踪、模块要点、图标与状态对账
- `catalog deduplicate`：精确重复 blob 检测与溯源账本 / `converted-hold` 导出
- `catalog validate`：快照完整性、B1 契约字节校验与嵌入式 JSON Schema 校验
- `catalog health`：健康通道合并（`--semantic-skip`）、外链探测与 `go-github` 漂移开单
- `catalog rulesets`：并发规则集元数据索引与基线漂移检查
- `catalog mtproto`：MTProto DC 规整、语义元数据生成（忽略 `date`/`expires`）与源健康检查
- `catalog build`：生成 B1 公开契约、Manifest、版本指针与作者档案
- `catalog diff`：语义哈希比较与 `semantic-digest` 输出
- `catalog publish`：统一发布入口（`git` / `pages --dry-run` / `release --dry-run`）

## 4. 未来 GitHub Pages / Release Assets 演进路径

- **阶段 1（当前）**：`GitPublisher`（`--target git --branch data --bootstrap-orphan=true`）。
- **阶段 2（后续）**：启用 `PagesPublisher`（已支持 `--target pages --dry-run` 生成 `pages-manifest.json`）。
- **阶段 3（后续）**：启用 `ReleasePublisher`（已支持 `--target release --dry-run` 生成 `release-manifest.json`）。
