# GitHub Release Adapter Pilot — NSRingo (`P2-B5-A6`)

关联议题：`KolaFlow/miniapp-server#144`、`KolaFlow/miniapp-server#132`

本试点在 `internal/catalogsync/release_adapter.go` 中落地最小化的 `github-release` 适配器与单测（不改变现有 `github-repo` 同步链路，也暂不改动 `catalog/sources.json`）。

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

### 2.3 Digest 校验与完整性保护
- 支持 GitHub Release API 返回的 `digest` 字段（`sha256:<64-hex>`）；为空时允许（兼容早期未返回 `digest` 的 Release），非空但格式非法时立即返回 `ErrMalformedDigest`。
- `FetchAndVerifyAsset` 下载资产（上限 `MaxReleaseAssetBytes = 4 MiB`）并计算实际 SHA-256，与上游声明不一致时返回 `ErrDigestMismatch`。

### 2.4 单源故障隔离与回滚策略
- `SyncReleaseSources` 仅处理 `enabled == true && adapter == "github-release"` 的来源，逐源记录 `ReleaseSyncResult{SourceID, Repo, Release, Err}`，单个源失败（网络错误、404、5xx、空仓、校验失败）不会中断其他健康源。
- 后续接入 `BuildSnapshot` 后，沿用既有快照回滚语义：新源失败进入 `isolatedSources`，已有源失败或资产 digest 校验不通过则回退复用上一版健康分片并记录 `fallbackSources`。
- 若需回滚已发布的 `github-release` 迁移：将 `catalog/sources.json` 中对应条目的 `adapter` 恢复为 `github-repo`（配合 `catalog/aliases.json` 保持历史模块 ID 可解析）。

## 3. 与 `catalog/aliases.json`（`P2-B5-A2`）的衔接

从 `github-repo` 切换至 `github-release` 后，模块来源路径会从仓库目录树（`sourceModuleId` 基于相对路径）变为 Release 资产文件名（如 `iRingo.TVKit.sgmodule`）。为避免破坏用户已收藏/已安装记录与历史引用：
- 切换前需在 `catalog/aliases.json`（`P2-B5-A2`）中登记旧 `github-repo` 模块 ID 到新 `github-release` 规范 ID 的精确映射。
- 既有 `miniapp-server/contracts/catalog/legacy-id-aliases.json` 仅作历史兼容；正式切换须待 `P2-B5-A2` 落盘后再按批迁移。

## 4. 刻意暂缓项与后续待办

1. **契约生成器限制（阻塞 `catalog/sources.json` 接入）**
   - 本 PR **刻意不修改 `catalog/sources.json`**，不添加任何 `adapter: "github-release"` 条目。
   - 阻塞点位于 `KolaFlow/miniapp-server/scripts/catalog/gen_sources_contract.py` 第 53 行：
     ```python
     if entry.get("sourceType") != "third_party" or entry.get("adapter") != "github-repo" or sid in (internal_ids | RESERVED_IDS):
     ```
   - 后续须先放宽 `gen_sources_contract.py`（及 `miniapp-server/tests/python/test_gen_sources_contract.py` 与服务端摄取校验）以允许 `adapter` 取值为 `{"github-repo", "github-release"}`，再将 `nsringo-tvkit` 等试点条目切换或新增至 `catalog/sources.json`，并将 `ResolveLatestRelease` 接入 `BuildSnapshot` 分支。
2. **第二批候选仓库**
   - `Biliverse/Global`（当前主分支仅 `unreleased/` 下 2 个 `.sgmodule`，适合评估 Release 资产通道）
   - `Enhanced` 系列等以 Release 产物作为正式分发面的仓库
   - `NSRingo/Siri`、`NSRingo/News`、`NSRingo/TestFlight`（待 `TVKit` 试点验证通过后批量迁移/补录）
3. **尚未验证项（显式声明）**
   - **真机 Surge 安装未验证**：尚未在 iOS/macOS Surge 真机上实测通过 `https://github.com/NSRingo/TVKit/releases/latest/download/iRingo.TVKit.sgmodule` 完成首次安装与配置解析。
   - **上游发版更新感知未验证**：尚未实测上游发布新 Release 后 Surge 客户端自动拉取新版本及 302 跳转缓存行为。
