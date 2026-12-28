# GitHub Release Adapter Pilot — NSRingo (`P2-B5-A6`)

关联议题：`KolaFlow/miniapp-server#144`、`KolaFlow/miniapp-server#132`

本试点在 `internal/catalogsync/release_adapter.go` 中落地 `github-release` 适配器与安全加固，并已接入 `internal/catalogsync/sync.go` 的 `BuildSnapshot`（`switch cfg.Adapter`，见 `internal/catalogsync/sync.go:947-963`）。本 Draft PR 正式提交 `nsringo-tvkit` 单源试点配置切换（`catalog/sources.json` 由 `github-repo` 切换至 `github-release`，并同步更新 `catalog/provenance.json` 核验说明）；`catalog/dist/*` 与 `catalog/aliases.json` 保持不动，待合并后由 `catalog-sync.yml` 生成新分片并跟进别名 PR。

## 1. 试点选型与 NSRingo 资产盘点

选定 **`NSRingo/TVKit` (`v4.0.0`, `2026-12-11`)** 作为首个试点仓：发布节奏清晰、含多个独立 `.sgmodule` 资产，且历史已在 `catalog/sources.json` 中存在对应来源（`nsringo-tvkit`）。

已核验的 4 个 NSRingo 仓库最新正式 Release 资产如下：

| 仓库 | 最新正式 Tag | 发布日期 | `.sgmodule` 资产 | 大小 (Bytes) | 当前 `catalog/sources.json` 状态 |
| --- | --- | --- | --- | ---: | --- |
| `NSRingo/TVKit` | `v4.0.0` | `2026-12-11` | `iRingo.TVKit.Rewrite.sgmodule`、`iRingo.TVKit.sgmodule` | `1,160`、`4,655` | 本 Draft PR 切换为 `github-release`（`nsringo-tvkit`） |
| `NSRingo/Siri` | `v4.2.7` | `2024-12-24` | `iRingo.Search.sgmodule`、`iRingo.Siri.sgmodule`、`iRingo.Spotlight.sgmodule` | `3,958`、`7,104`、`4,570` | 已接入（`nsringo-siri`，`github-repo`） |
| `NSRingo/News` | `v3.2.1` | `2024-12-10` | `iRingo.News.sgmodule` | `2,758` | 已接入（`nsringo-news`，`github-repo`） |
| `NSRingo/TestFlight` | `v3.4.0` | `2024-12-24` | `iRingo.TestFlight.sgmodule` | `2,985` | 未接入 |

## 2. 适配器设计要点

实现位置：`internal/catalogsync/release_adapter.go`（纯标准库，复用 `sha256Hex` / `sha256HexRe` / `githubAPIUA` / `SourceConfig`）。

### 2.1 稳定更新通道（不锁死 Tag）
- 用户安装与更新地址统一生成为：
  ```text
  https://github.com/<owner>/<repo>/releases/latest/download/<asset>
  ```
- **不**将用户侧安装 URL 固定到 `/releases/download/<tag>/<asset>`，避免上游发版后 Surge 无法感知新版本。
- `tagName`、`releasePublishedAt`、`assetDigest`（`sha256:<64-hex>`）与 `browserDownloadUrl` 仅作为元数据保留，用于变更检测、审计与回滚核验。

### 2.2 草稿与预发布过滤
- 优先请求 `/repos/<owner>/<repo>/releases/latest`。
- 若 `/releases/latest` 返回 `404` 或（防御性检查）响应中 `draft == true` / `prerelease == true`，回退至 `/repos/<owner>/<repo>/releases?per_page=30`，严格过滤 `draft: true` 与 `prerelease: true` 后选取首个具备有效 `tag_name` 的正式 Release。
- 若无可用正式 Release，返回显式错误 `ErrNoStableRelease`（不 panic）。
- 仅保留后缀为 `.sgmodule`（大小写不敏感）的资产，按 `name` 字典序稳定排序；无 `.sgmodule` 资产时返回 `ErrNoSGModuleAssets`。

### 2.3 Digest 校验与下载安全加固
- 支持 GitHub Release API 返回的 `digest` 字段（`sha256:<64-hex>`）；为空时允许（兼容早期未返回 `digest` 的 Release），非空但格式非法时立即返回 `ErrMalformedDigest`。
- `FetchAndVerifyAsset` 强制使用 **HTTPS** 与默认下载域名白名单（`github.com`、`objects.githubusercontent.com`、`release-assets.githubusercontent.com`）；测试可通过 `ReleaseClient.AllowedDownloadHosts` 覆盖白名单而不弱化生产默认值。
- `CheckRedirect` 守卫阻断 HTTPS→HTTP 降级、非白名单域名跳转、超过 `MaxReleaseRedirects = 5` 跳的重定向，并在每一跳强制剥离 `Authorization` 请求头以防凭据泄露。
- 下载体上限 `MaxReleaseAssetBytes = 4 MiB`，校验实际 SHA-256，与上游声明不一致时返回 `ErrDigestMismatch`。
- `BuildStableReleaseInstallURL` 拒绝空串、`.`、`..`、路径分隔符与换行符，并对资产名进行 `url.PathEscape` 编码。

### 2.4 单源故障隔离、`BuildSnapshot` 接线与回滚策略
- `BuildReleaseRecords` 复用 `ParseSGModule` 提取模块头信息/章节/风险标记，将 `rawUrl` 设为稳定安装通道 `https://github.com/<owner>/<repo>/releases/latest/download/<asset>`，`canonicalUrl` 指向 Release 页面，`sourceRef` 记为 Release `tagName`，`blobSha` 记为规范化 `sha256:<64-hex>` 摘要。
- `internal/catalogsync/sync.go:942` 原仅放行 `github-repo`，现已通过 `switch cfg.Adapter`（`internal/catalogsync/sync.go:947-963`）接入 `AdapterGitHubRelease` 并调用 `fetchReleaseSource`，复用既有的单源故障隔离与回滚语义：新源失败进入 `isolatedSources`，已有源失败或资产 digest 校验不通过则回退复用上一版健康分片并记录 `fallbackSources`。
- `SyncReleaseSources` 仍可独立按源探测 `enabled == true && adapter == "github-release"`，单个源失败不会中断其他健康源。
- 若需回滚已发布的 `github-release` 迁移：将 `catalog/sources.json` 中对应条目的 `adapter` 恢复为 `github-repo`（配合 `catalog/aliases.json` 保持历史模块 ID 可解析）。

## 3. 与 `catalog/aliases.json`（`P2-B5-A2`）的衔接

从 `github-repo` 切换至 `github-release` 后，`MakeSourceModuleID`（`internal/catalogsync/sync.go:180-200`）生成的模块 ID 会从归档目录路径变为 Release 资产文件名：

| 旧 `github-repo` 模块 ID（现 `catalog/dist/catalog-nsringo-tvkit.json`） | 上游来源路径 | 切换后 `github-release` 目标 ID |
| --- | --- | --- |
| `nsringo-tvkit:archive--modules--apple_tv` | `archive/modules/Apple_TV.sgmodule` | `nsringo-tvkit:iringo.tvkit`（待 `catalog-sync` 确认） |
| `nsringo-tvkit:archive--modules--apple_tv.beta` | `archive/modules/Apple_TV.beta.sgmodule` | 需人工确认（归档 BETA 分支，无对应独立 v4.0.0 资产） |
| `nsringo-tvkit:archive--modules--apple_tv_en` | `archive/modules/Apple_TV_EN.sgmodule` | 需人工确认（归档 EN 分支，无对应独立 v4.0.0 资产） |
| （新增独立重写模块） | Release 资产 `iRingo.TVKit.Rewrite.sgmodule` | `nsringo-tvkit:iringo.tvkit.rewrite` |

### 为何本 PR 暂不写入 `catalog/aliases.json`（防 CI 破坏说明）
- `internal/catalogsync/aliases.go` 的 `ValidateAliases`（第 `263-270`、`336-352` 行）强制要求：
  1. `entry.OldID` 与 `entry.CanonicalID` 均已存在于 `moduleBlobs` 且 `blobSha` 完全一致；
  2. `baseline.exactDuplicateGroupCount == len(groups)`、`baseline.foldedAliasCount == len(aliases)`。
- `internal/catalogsync/aliases_test.go` 的 `TestRealCatalogAliasesValid`（第 `39-57`、`95-102` 行）硬性校验 `groups == 12`、`aliases == 17` 及固定基线计数，并在分片增长分支要求每条 `a.CanonicalID` 已存在于实时 `catalog/dist/`。
- 因此，在 `catalog-sync.yml` 首次以 `github-release` 发布 `nsringo-tvkit:iringo.tvkit` 与 `nsringo-tvkit:iringo.tvkit.rewrite` 之前提前写入别名会直接阻断 `go test`。
- 后续顺序：
  1. 合并本试点配置 PR 并等待 `catalog-sync.yml` 生成包含新 ID 的 `catalog/dist/catalog-nsringo-tvkit.json`；
  2. 核对旧 `archive--modules--apple_tv*` 与新 `iringo.tvkit*` 的语义对应关系与摘要后，单开 PR 更新 `catalog/aliases.json`（或对无对应新资产的旧归档条目评估墓碑/迁移策略）并同步更新 `aliases_test.go` 基线约束；
  3. 注：下游 `miniapp-server/scripts/catalog/data_candidate.py` 的 `resolve_module_aliases` 会在目标 ID 未出现在 `authorized_ids` 时静默跳过；`BLOB_SHA` 已通过 `KolaFlow/miniapp-server#173` 兼容 `sha256:<64-hex>` 格式。

## 4. 下游交叉引用与验证状态

1. **已接线 / 已兼容（均已合并至 `main`）**
   - `internal/catalogsync/sync.go:947-963`：已通过 `switch cfg.Adapter` 接入 `AdapterGitHubRelease`。
   - `miniapp-server/scripts/catalog/gen_sources_contract.py:53` 与 `miniapp-server/contracts/schemas/sources.schema.json:27`：均已放行 `adapter: "github-release"`。
   - `miniapp-server/scripts/integration/catalog_package.py`：已放行 `github-release`。
   - `KolaFlow/miniapp#66`：`catalog-core.js` 保留 71 字符 `sha256:` 前缀的 `blobSha`，并在指纹徽章展示中剥离 `sha256:` 前缀。
   - `KolaFlow/miniapp-server#173`：`data_candidate.py` 的 `BLOB_SHA` 已接受 `sha256:<64-hex>`，并已同步更新 `.gitleaks.toml` 白名单。
2. **第二批候选仓库**
   - `Biliverse/Global`（当前主分支仅 `unreleased/` 下 2 个 `.sgmodule`，适合评估 Release 资产通道）
   - `Enhanced` 系列等以 Release 产物作为正式分发面的仓库
   - `NSRingo/Siri`、`NSRingo/News`、`NSRingo/TestFlight`（待 `TVKit` 试点验证通过后批量迁移/补录）
3. **尚未验证项（待 Phase 2.5 QA）**
   - **真机 Surge 安装未验证**：尚未在 iOS/macOS Surge 真机上实测通过 `https://github.com/NSRingo/TVKit/releases/latest/download/iRingo.TVKit.sgmodule` 完成首次安装与配置解析。
   - **上游发版更新感知未验证**：尚未实测上游发布新 Release 后 Surge 客户端自动拉取新版本及 302 跳转缓存行为。
