# GitHub Release Adapter Pilot — NSRingo (`P2-B5-A6`)

关联议题：`KolaFlow/miniapp-server#144`、`KolaFlow/miniapp-server#132`

本试点在 `internal/catalogsync/release_adapter.go` 中落地 `github-release` 适配器与安全加固，并已接入 `internal/catalogsync/sync.go` 的 `BuildSnapshot`（原 `internal/catalogsync/sync.go:942` 过滤门控，现位于 `internal/catalogsync/sync.go:947-963`）；目前仍暂不改动 `catalog/sources.json`。

## 1. 试点选型与 NSRingo 资产盘点

选定 **`NSRingo/TVKit` (`v4.0.0`, `2026-12-11`)** 作为首个试点仓：发布节奏清晰、含多个独立 `.sgmodule` 资产，且历史已在 `catalog/sources.json` 中存在对应来源（`nsringo-tvkit`）。

已核验的 4 个 NSRingo 仓库最新正式 Release 资产如下：

| 仓库 | 最新正式 Tag | 发布日期 | `.sgmodule` 资产 | 大小 (Bytes) | 当前 `catalog/sources.json` 状态 |
| --- | --- | --- | --- | ---: | --- |
| `NSRingo/TVKit` | `v4.0.0` | `2026-12-11` | `iRingo.TVKit.Rewrite.sgmodule`、`iRingo.TVKit.sgmodule` | `1,160`、`4,655` | 已接入（`nsringo-tvkit`，`github-repo`） |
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

从 `github-repo` 切换至 `github-release` 后，模块来源路径会从仓库目录树（`sourceModuleId` 基于相对路径）变为 Release 资产文件名（如 `iRingo.TVKit.sgmodule`）。为避免破坏用户已收藏/已安装记录与历史引用：
- 切换前需在 `catalog/aliases.json`（`P2-B5-A2`）中登记旧 `github-repo` 模块 ID 到新 `github-release` 规范 ID 的精确映射。
- 既有 `miniapp-server/contracts/catalog/legacy-id-aliases.json` 仅作历史兼容；正式切换须待 `P2-B5-A2` 落盘后再按批迁移。

## 4. 下游交叉引用与暂缓项

1. **已接线位置**
   - `internal/catalogsync/sync.go:942`（现已接线为 `switch cfg.Adapter`，见 `internal/catalogsync/sync.go:947-963`）
2. **下游消费者阻塞点（刻意暂缓修改 `catalog/sources.json`）**
   - 本 PR **刻意不修改 `catalog/sources.json`**，不添加任何 `adapter: "github-release"` 条目，避免与并行来源改动冲突或提前触发下游校验失败。
   - `miniapp-server/scripts/catalog/gen_sources_contract.py:53`：仅允许 `adapter == "github-repo"`：
     ```python
     if entry.get("sourceType") != "third_party" or entry.get("adapter") != "github-repo" or sid in (internal_ids | RESERVED_IDS):
     ```
   - `miniapp-server/scripts/integration/catalog_package.py:37`：严格校验 `source['adapter'] == 'github-repo'` 与 `raw.githubusercontent.com` 源站。
   - `miniapp-server/deploy/cf-worker/worker.js:1507-1512`：上游拉取配置使用 `redirect: 'manual'` 且要求 `upstream.status === 200`，会直接拒绝 `/releases/latest/download/<asset>` 返回的 `302` 重定向。
   - `miniapp/miniapp/catalog-core.js:173`：前端可信 URL 正则仅匹配 `https://raw.githubusercontent.com/...`。
   - 后续须先放宽上述 4 处契约/打包/Worker/前端校验（及对应测试），再将 `nsringo-tvkit` 等试点条目切换或新增至 `catalog/sources.json`。
3. **第二批候选仓库**
   - `Biliverse/Global`（当前主分支仅 `unreleased/` 下 2 个 `.sgmodule`，适合评估 Release 资产通道）
   - `Enhanced` 系列等以 Release 产物作为正式分发面的仓库
   - `NSRingo/Siri`、`NSRingo/News`、`NSRingo/TestFlight`（待 `TVKit` 试点验证通过后批量迁移/补录）
4. **尚未验证项（显式声明）**
   - **真机 Surge 安装未验证**：尚未在 iOS/macOS Surge 真机上实测通过 `https://github.com/NSRingo/TVKit/releases/latest/download/iRingo.TVKit.sgmodule` 完成首次安装与配置解析。
   - **上游发版更新感知未验证**：尚未实测上游发布新 Release 后 Surge 客户端自动拉取新版本及 302 跳转缓存行为。
