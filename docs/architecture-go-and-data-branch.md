# KolaFlow Catalog Go 引擎重构与 `main` / `data` 分支分离架构

> 关联总控：[#43](https://github.com/KolaFlow/catalog/issues/43)（工作线 A [#45](https://github.com/KolaFlow/catalog/issues/45)、工作线 B [#44](https://github.com/KolaFlow/catalog/issues/44)、P0 专项 [#46](https://github.com/KolaFlow/catalog/issues/46)）

## 1. 总体架构

```text
                      ┌─────────────────────────────────────┐
                      │         main (源码与人工维护)         │
                      │ cmd/ internal/ catalog/{sources,    │
                      │ authors,taxonomy,aliases,provenance,│
                      │ icon-overrides,legacy-id-aliases}   │
                      └──────────────────┬──────────────────┘
                                         │
                                         ▼
                        ┌────────────────────────────────┐
                        │  Catalog Go Engine (feeds CLI) │
                        │  · 零第三方依赖 (Go 1.27.5)      │
                        │  · ETag / 304 增量同步 + 连接池 │
                        │  · 受控 Worker Pool             │
                        │  · Semantic Diff 确定性指纹     │
                        └────────────────┬───────────────┘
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

## 2. Go 核心包职责（零第三方依赖）

| Go 包 | 职责 | 替代脚本 | CLI 子命令 |
|---|---|---|---|
| `internal/semdiff` | 确定性 JSON 规范化、易变字段剔除、SHA-256 语义指纹 | — | `feeds semdiff` |
| `internal/contract` | B1 公开直读契约生成与严格校验（7 个产物） | `scripts/build_public_contract.py` (709 行) | `feeds build-contract` |
| `internal/manifest` | 不可变 `producer-manifest.json` 与轻量指针 `public-release.json` | `scripts/publish_manifest.py` (101 行) | `feeds publish-manifest` |
| `internal/health` | `sync`/`link-check`/`ruleset` 健康合并、单调守卫与 `--semantic-skip` | `scripts/update_health.py` (494 行) | `feeds update-health` |
| `internal/drift` | 上游分支/路径漂移查重开单（防重定向、脱敏日志） | `scripts/report_source_drift.py` (133 行) | `feeds report-drift` |
| `internal/ledger` | 溯源账本与 `converted-hold` 确定性清单 | `scripts/build_provenance_ledger.py` (306 行) | `feeds build-ledger` |
| `internal/publisher` | 统一 `Publisher` 接口（`GitPublisher` / `PagesPublisher` / `ReleasePublisher`） | — | `feeds publish` |
| `internal/catalogsync` | 新增 `ETagCache`、HTTP 连接池复用与 304 增量命中 | 既有升级 | `catalog-sync --etag-cache-file` |
| `internal/rulesetsync` | 受控并发 Worker Pool（默认 8）+ 语义无变化保留时间戳 | 既有升级 | `ruleset-sync --workers --prev-out` |
| `internal/mtprotodc` | `SemanticEqual`（忽略 `date`/`expires`）与 `dc/meta.json` 生成 | 内联 Python | `feeds dc-meta` |
| `internal/workflowtest` | 校验全部 Workflows 纯 Go、零推 `main`、语义门禁完备 | `tests/test_*.py` | `go test ./internal/workflowtest` |

## 3. P0 Semantic Diff 与时间语义分离

本架构严格区分四类时间：
1. **检查时间（observation）**：`lastCheckedAt`、`checkedAt` — 仅用于运行日志/Actions Summary，不驱动 Git 提交。
2. **同步时间（sync）**：`lastSuccessAt`、`generatedAt` — 仅在对应分区产生有效状态变化时更新。
3. **运行元数据（runtime）**：`date`、`expires`（Telegram `help.getConfig`）、`published_at`、`run` — 排除出语义哈希。
4. **实际数据更新时间（data）**：`sourceCommittedAt`、`updatedAt`、`snapshotVersion`、`semanticDigest` — 仅当业务语义变化时推进。

无实质语义变化时：
- 不修改 `catalog/health.json`、`rulesets/dist/ruleset-index.json`、`dc/mtproto-dc-config.json`、`dc/meta.json`。
- 不推进 `snapshotVersion`、`producer-manifest.json`、`public-release.json`。
- 不向 `data` 或 `main` 提交。
- 不触发跨仓 `repository_dispatch`。

## 4. 未来 GitHub Pages / Release Assets 演进路径

核心数据处理引擎与发布后端已完全解耦：
- **阶段 1（当前）**：`GitPublisher`（`--target git --branch data --bootstrap-orphan=true`）。
- **阶段 2（后续）**：启用 `PagesPublisher`（当前已实现 `--target pages --dry-run` 生成 `pages-manifest.json`），将 Actions Artifacts 直接部署到 GitHub Pages，核心引擎零改动。
- **阶段 3（后续）**：启用 `ReleasePublisher`（当前已实现 `--target release --dry-run` 生成 `release-manifest.json`），按 `snapshotVersion` 归档历史版本快照以支持秒级回滚。
