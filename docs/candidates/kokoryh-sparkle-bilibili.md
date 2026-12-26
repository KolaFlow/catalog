# 候选证据包：`kokoryh/Sparkle`（单模块 `bilibili.sgmodule`）

> 候选等级：**A（优先）** · 状态：**证据包已齐，待负责人确认后开收录 PR** · 关联：[KolaFlow/miniapp-server#143](https://github.com/KolaFlow/miniapp-server/issues/143) · [KolaFlow/miniapp-server#132](https://github.com/KolaFlow/miniapp-server/issues/132) · [Discussion #137](https://github.com/KolaFlow/miniapp-server/discussions/137) · 模板：[`../candidate-evidence-template.md`](../candidate-evidence-template.md)
>
> **范围边界（硬约束）**：仅拟收录单模块 **`release/surge/module/bilibili.sgmodule`**，**不整仓收录** `release/surge/module/` 下其余 18 个模块（如 `boxjs.sgmodule`、`substore.sgmodule`、`youtube.sgmodule`、`dev.sgmodule` 等）。本 PR 为纯文档证据包，**未修改** [`catalog/sources.json`](../../catalog/sources.json) 或 [`catalog/provenance.json`](../../catalog/provenance.json)。

---

## 1. 基本信息与出处（Provenance）

| 项目 | 已核实值 |
| --- | --- |
| 仓库 | [`kokoryh/Sparkle`](https://github.com/kokoryh/Sparkle)（非 fork、未归档、128 stars、最近推送 `2026-12-26T01:04:39Z`） |
| 默认分支 | `master` |
| 拟收录路径 | `release/surge/module/bilibili.sgmodule`（共 19 个 Surge 文件中仅白名单此 1 件） |
| 文件大小 / Blob SHA | `8,633` B / `ef416cc330d63786bdb6a24782cf543a92429ac7`（前缀 `ef416cc3`） |
| 最新提交（该文件） | `07da6586d795fff21ba0ae8e027d7dc3615a24b7`（`2026-12-24T13:02:51Z`，`chore(bilibili): update the cdn host options`） |
| 上一提交（方向证据） | `ac5cc2abc7a5d48714cdeeb3426747b262204a4d`（`2026-12-18T13:44:26Z`，`feat(bilibili): add a toggle to block trending searches; sync surge module content to the loon plugin #15`） |
| 原始直链 | https://github.com/kokoryh/Sparkle/blob/master/release/surge/module/bilibili.sgmodule |
| Raw 直链 | https://raw.githubusercontent.com/kokoryh/Sparkle/master/release/surge/module/bilibili.sgmodule |
| `provenanceStatus` | `verified-author` |

- **原创与方向证据**：提交记录明确表明由作者维护 Surge 原生模块并正向同步至 Loon 插件（Surge → Loon），不属于跨工具移植；在 `#132` 复审中，`neeko8/Surge` 与 `Kefat/Scripts` 的相关 B 站条目均指向本仓库，收归本仓即回到原作者直源。
- **未纳入的同目录其他 18 个文件**：`12306`、`bilibili-manga`、`block-ad`、`block`、`boxjs`、`dev`、`ehentai`、`extra`、`general`、`hanime`、`missav`、`mtproto`、`redirect`、`safari-search`、`scheduled-tasks`、`substore`、`weibo-intl`、`youtube`（需逐件核对重复、范围与独立价值，不得随白名单自动带入）。

---

## 2. 格式与头部元数据（Format）

- `formatOrigin`：`native-surge`
- 已声明头部：
  - `#!name=哔哩哔哩增强`
  - `#!desc=拜托，没有广告的哔哩哔哩真的超酷的`
  - `#!category=Enhancement`
  - `#!arguments`（12 项参数：`动态最常访问`、`屏蔽热搜`、`创作中心`、`过滤置顶评论广告`、`优化评论区加载`、`空降助手`、`空降助手域名`、`空降助手策略`、`优化CDN`、`自定义CDN`、`屏蔽P2P`、`日志等级`）
  - `#!arguments-desc`（参数说明与 CDN 节点备选列表）
- **缺失头部**：无 `#!author`、无 `#!version`、无 `#!date`（同步器需依赖 git commit 日期回填 `sourceCommittedAt`，不伪造版本号）。
- 区块统计：
  - `[Rule]`：9 条（阻断 `dns.google`、`api/app.biliapi.com|net`、`chat.bilibili.com` 下 stun/tracker/p2p、以及端口 `4480`/`4483`/`9102`）
  - `[Map Local]`：9 条（JSON 6 条 + gRPC base64 3 条）
  - `[Body Rewrite]`：5 条（均为 `http-response-jq`）
  - `[Script]`：8 条（全部为 `engine=webview`）
  - `[MITM]`：1 行 `hostname`（6 个域名）

---

## 3. 与现有 Catalog 条目的功能差异（Diff vs Existing）

- **字节指纹查重**：`ef416cc330d63786bdb6a24782cf543a92429ac7` 未在当前 [`catalog/provenance-ledger.json`](../../catalog/provenance-ledger.json)（1,779 条 / 1,762 个唯一 blob）命中重复。
- **与 `app2smile` / `Biliverse` 核心直源对比**（数据取自 [`catalog-app2smile.json`](../../catalog/dist/catalog-app2smile.json)、[`catalog-biliverse-adblock.json`](../../catalog/dist/catalog-biliverse-adblock.json)、[`catalog-biliverse-global.json`](../../catalog/dist/catalog-biliverse-global.json)）：

| 对比模块（`moduleId`） | `blobSha`（前 8 位） | 上游提交日期 | MITM 域名数 / 列表特征 | 脚本 / 架构差异 | 互斥与定位建议 |
| --- | --- | --- | --- | --- | --- |
| **本候选** `kokoryh/Sparkle` `bilibili.sgmodule` | `ef416cc3` | `2026-12-24` | 6 个：`grpc.biliapi.net`、`app.bilibili.com`、`api.bilibili.com`、`api.live.bilibili.com`、`www.bilibili.com`、`line3-h5-mobile-api.biligame.com` | 本地 `engine=webview` JS（Protobuf/JSON/WebPage）+ `http-response-jq` + `Map Local` + 规则阻断 P2P；支持 12 项参数、空降助手（SponsorBlock）、CDN 优化、DIY 装扮、过滤置顶评论广告 | **推荐新增**（活跃维护的综合增强直源）；与 `app2smile`、`Biliverse/ADBlock` 同类互斥，不建议同时开启 |
| `app2smile:module--bilibili`（bilibili去广告8.13） | `68c666a8` | `2023-08-13` | 2 个：`app.bilibili.com`、`grpc.biliapi.net` | 仅 2 条 JS（`bilibili-json.js`、`bilibili-proto.js`），无参数、无规则、无空降助手/CDN/装扮；聚焦开屏、推荐、动态、播放页基础去广告 | 保留原有直源；与本候选功能覆盖差异显著（轻量化、较旧基线） |
| `app2smile:module--bilibili-test`（bilibilitest） | `152a1658` | `2024-11-02` | 同来源测试版 | 测试用途 | 不作主流对照 |
| `biliverse-adblock:modules--bilibili.adblock.workers`（ADBlock Rewrite） | `97a5baf2` | `2026-08-29` | 9 个（含 `manga`、`api.vc`、`app/api/grpc.biliapi.net`、`grpc.bilibili.com`），含 `h2 = true` | **无本地 `[Script]`**，通过 `[URL Rewrite]` 将 JSON/gRPC 接口重定向至外部 Workers（`app.nanocat.cloud` / `grpc.nanocat.cloud`），另含漫画去广告 | 保留原有直源；架构完全不同（外部 Workers 重写 vs 本地 WebView 脚本），与本候选互斥 |
| `biliverse-global:unreleased--modules--biliintl.global`（及 `beta`） | `62b0d6da` / `7f208390` | `2026-08-29` | 国际版（BiliIntl） | 面向哔哩哔哩国际版线路及全区搜索（当前为 `unreleased/`） | 目标应用不同，不冲突 |

- **其余存量 B 站条目备注**：Catalog 内另有 `maasea:bilibili.helper`、`fmz200`、`gys619`、`justyura`、`lucalin233`、`nuvora`、`mechencc`、`cyberenchanter`、`ppproxy` 等相关条目（部分为纯 PCDN/CDN 规则、漫画、或混合源聚合），不在本次去重替换范围；`Sparkle` 作为活跃的单一原作者综合增强直源具有清晰独立价值。

---

## 4. MITM、外部脚本依赖与风险标签

### 4.1 `[MITM]` Hostname 清单（6 个，无通配符）

- `grpc.biliapi.net`
- `app.bilibili.com`
- `api.bilibili.com`
- `api.live.bilibili.com`
- `www.bilibili.com`
- `line3-h5-mobile-api.biligame.com`

### 4.2 外部脚本与默认端点依赖

| 条目名称（`[Script]`） | 类型 / 引擎 | 脚本依赖 URL | 所属仓 / 许可 / 维护状态 |
| --- | --- | --- | --- |
| `{{{优化评论区加载}}}`、`{{{空降助手}}}` | `http-request` / `engine=webview` / `binary-body-mode=1` | `https://raw.githubusercontent.com/kokoryh/Sparkle/refs/heads/master/dist/bilibili.protobuf.request.js` | 同仓（`kokoryh/Sparkle`，`GPL-3.0`，`master` 可变分支） |
| `bilibili.json`、`bilibili.live` | `http-response` / `engine=webview` | `https://raw.githubusercontent.com/kokoryh/Sparkle/refs/heads/master/dist/bilibili.json.js` | 同仓（`kokoryh/Sparkle`，`GPL-3.0`，`master` 可变分支） |
| `bilibili.webpage` | `http-response` / `engine=webview` | `https://raw.githubusercontent.com/kokoryh/Sparkle/refs/heads/master/dist/webpage.bilibili.js` | 同仓（`kokoryh/Sparkle`，`GPL-3.0`，`master` 可变分支） |
| `bilibili.protobuf`、`{{{优化CDN}}}` | `http-response` / `engine=webview` / `binary-body-mode=1` | `https://raw.githubusercontent.com/kokoryh/Sparkle/refs/heads/master/dist/bilibili.protobuf.response.js` | 同仓（`kokoryh/Sparkle`，`GPL-3.0`，`master` 可变分支） |
| `bilibili.skin` | `http-response` / `engine=webview` | `https://raw.githubusercontent.com/kokoryh/Script/master/js/bili-suit-diy.js` | **跨仓同作者依赖**（[`kokoryh/Script`](https://github.com/kokoryh/Script)，非 fork、未归档、SPDX `NONE`、最近推送 `2026-08-09T03:25:43Z`，`master` 可变分支） |

- **默认第三方接口参数**：`空降助手域名` 默认为 `bsb.prts.cc`（默认策略 `DIRECT`）；`自定义CDN` 默认为 `upos-sz-mirrorcos.bilivideo.com`。

### 4.3 风险标签与运行期注意事项

- **`riskTags`（对齐 `catalog/provenance.json`）**：`["mitm", "script"]`
- **预期 `dist` `riskFlags`**：`["mitm_decrypt", "remote_script", "external_source"]`
- **静态审计提示**（未执行远程 JS、未采集凭据、未做真机安装验证）：
  - 全部 8 条脚本均声明 `engine=webview`、`requires-body=1`、`max-size=-1`（其中 protobuf 类含 `binary-body-mode=1`），需注意客户端内存与性能影响。
  - `[Rule]` 包含 `DOMAIN,dns.google,REJECT,pre-matching,extended-matching`，在启用该模块期间会影响依赖 `dns.google` 的流量。
  - 全部脚本 URL 指向 `master` 可变分支（含跨仓 `kokoryh/Script`），上游更新会直接影响客户端运行时行为。
  - 未见 Cookie/Token/凭据抓取或解锁权益声明（`cookie` / `credential` / `unlock` 暂不打标）。

---

## 5. 许可标注（仅标注，不作门槛）

```json
"license": {
  "spdx": "GPL-3.0",
  "source": "https://github.com/kokoryh/Sparkle/blob/master/LICENSE",
  "note": "上游主仓声明 GPL-3.0；跨仓脚本依赖 kokoryh/Script 未声明 SPDX（NONE）。按 2026-12-26 负责人决议仅标注不作门槛；仅索引公开元数据与原作者直链，不镜像模块或脚本原文。"
}
```

---

## 6. 基数对账与后续收录 PR 建议

- **当前基线（`catalog@b92ec89`，数据快照 `snap-63f6cd4a526b`）**：`79` 源 / `1,779` 条（账本基线 `cee7a37`）
- **预计收录后增量**：`+1` 源 / `+1` 条 → **`80` 源 / `1,780` 条**（仅在负责人确认并另开收录 PR 后生效）
- **`#123` 零人工验收样本关系**：当前默认样本为已合并的 `catalog#6`（`52lxcloud-scriptkit`）；若负责人改选本模块作为 `#123` 新增验收样本，则以本模块单源 PR 单独绑定，二者不同时作为验收变量（详见 [`./b5-a5-11-sources-decisions.md`](./b5-a5-11-sources-decisions.md)）。
- **建议后续收录 PR 配置片段**（本 PR 不写入）：

```json
{
  "sourceId": "kokoryh-sparkle",
  "sourceType": "third_party",
  "adapter": "github-repo",
  "name": "kokoryh · Sparkle",
  "enabled": true,
  "owner": "kokoryh",
  "repo": "kokoryh/Sparkle",
  "branch": "master",
  "paths": ["release/surge/module/bilibili.sgmodule"],
  "license": "GPL-3.0",
  "refreshHours": 24,
  "minModules": 1,
  "homepage": "https://github.com/kokoryh/Sparkle/blob/master/release/surge/module/bilibili.sgmodule",
  "notes": "单模块白名单收录（P2-B5-A5），不整仓引入其余 18 个模块；依赖同作者 kokoryh/Script/master/js/bili-suit-diy.js。"
}
```

对应 `catalog/provenance.json` 条目：`provenanceStatus: "verified-author"`、`formatOrigin: "native-surge"`、`riskTags: ["mitm", "script"]`、`license` 见第 5 节。
