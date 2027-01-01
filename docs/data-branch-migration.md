# `main` / `data` Orphan 分支分离迁移与回滚手册

> 本阶段**不重写 `main` 历史、不强推 `main`、不直接切换生产消费端**。

## 1. 数据分类矩阵

| 路径 | 类别 | 目标分支 | 说明 |
|---|---|---|---|
| `cmd/`, `internal/`, `go.mod` | 源码 | `main` | Go 引擎源码 |
| `.github/` | 工作流与配置 | `main` | CI 与自动化任务 |
| `catalog/sources.json`, `catalog/authors.json`, `catalog/taxonomy.json`, `catalog/aliases.json`, `catalog/provenance.json`, `catalog/icon-overrides.json`, `catalog/legacy-id-aliases.json` | 人工维护数据 | `main` | 唯一输入真值 |
| `rulesets/sources.json`, `rulesets/baseline.json` | 人工维护配置 | `main` | 规则集清单与基线 |
| `docs/`, `README.md`, `LICENSE` | 文档 | `main` | 架构与契约文档 |
| `catalog/dist/**` | 自动生成制品 | `data` (orphan) | 分片索引、B1 公开契约、Manifest、版本指针 |
| `catalog/health.json` | 自动生成观测 | `data` (orphan) | 仅语义状态变化时提交 |
| `dc/mtproto-dc-config.json`, `dc/meta.json` | 自动生成数据 | `data` (orphan) | 仅端点集合变化时提交 |
| `rulesets/dist/ruleset-index.json` | 自动生成数据 | `data` (orphan) | 仅元数据语义变化时提交 |
| `surge-logs/beta.md`, `surge-logs/beta-index.json` | 自动生成留档 | `data` (orphan) | 仅新增消息时提交 |
| `blob-cache.json`, `etag-cache.json`, `prev-module-meta.json` | 临时增量缓存 | Actions Cache | 不进入任何 Git 分支 |

## 2. 零中断三步切换方案

### Step 1：启用 `data` 分支双写过渡（本 PR 合并后自动完成）
- `catalog-sync.yml`、`link-check.yml`、`ruleset-health.yml`、`mtproto-dc-publish.yml`、`surge-beta.yml` 首次运行时，若 `origin/data` 不存在，`GitPublisher --bootstrap-orphan=true` 自动创建 Orphan `data` 分支并写入完整制品。
- 过渡期内 `main` 上保留合并前的冻结快照，确保既有 `raw.githubusercontent.com/KolaFlow/catalog/main/...` 消费端零中断。
- 从首次运行起，所有自动数据更新对 `main` 的 Commit 立即降为 **0**。

### Step 2：消费端平滑切换至 `data` 分支（另立跨仓 PR，需所有者批准）
1. **`KolaFlow/miniapp`**：将 `raw.githubusercontent.com/KolaFlow/catalog/main/` 切换为 `/data/`。
2. **`KolaFlow/miniapp-server`**：
   - 将 `catalog-plane.mjs` 与 Worker `PUBLIC_CATALOG_DIST_URL` 指向 `data` 分支。
   - **重要提示（`registryCommit` 跨分支校验）**：`producer-manifest.json` 中的 `registryCommit` 记录的是 `main` 分支的输入注册表提交 SHA；当产物位于 `data` 分支时，`validate_producer` 须在 `main` 分支核验 `registryCommit` 的祖先关系与注册表文件哈希。
3. **`KolaFlow/ops`**：将 MTProto `dc-config-url` 指向 `https://raw.githubusercontent.com/KolaFlow/catalog/data/dc/mtproto-dc-config.json`。

### Step 3：清理 `main` 冻结数据（Step 2 稳定运行后）
- 通过常规 PR 从 `main` 删除 `catalog/dist/`、`catalog/health.json`、`dc/mtproto-dc-config.json`、`dc/meta.json`、`rulesets/dist/ruleset-index.json`、`surge-logs/`（不重写历史）。

## 3. `data` 分支权限建议

建议为 `data` 分支新增 Repository Ruleset：
- 禁止删除（`deletion`）。
- 禁止非快进强推（`non_fast_forward`）。
- 仅允许 `github-actions[bot]` 与仓库管理员推送。

## 4. 回滚方案

- **数据回滚**：在 `data` 分支执行普通 `git revert <bad-data-commit>` 并正常推送（无需动 `main`）。
- **工作流回滚**：在 `main` 分支执行普通 `git revert` 对应 PR 合并提交；`main` 冻结副本仍完好，消费端可在数秒内恢复。
- **跨仓回滚**：将消费端 URL 从 `/data/` 切回 `/main/`（Step 3 前零风险）。
