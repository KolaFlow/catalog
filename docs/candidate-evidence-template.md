# 新增候选来源 / 模块证据包模板

> 关联：[KolaFlow/miniapp-server#143](https://github.com/KolaFlow/miniapp-server/issues/143) · [KolaFlow/miniapp-server#132](https://github.com/KolaFlow/miniapp-server/issues/132) · [Discussion #137](https://github.com/KolaFlow/miniapp-server/discussions/137)
>
> **用途**：在向 [`catalog/sources.json`](../catalog/sources.json) 新增任何来源或扩大白名单之前，先提交本证据包供负责人复核。未补齐证据包不直接开收录 PR。
>
> **许可政策（2026-12-26 负责人决议）**：上游开源许可证与作者声明**仅作 JSON 标注**（`license.{spdx, source, note}`），**不作**收录、冻结、下线或合并门槛。本仓仅索引公开元数据与原作者直链，不镜像未经许可的模块原文、不运行第三方脚本、不采集用户凭据。

---

## 0. 适用字段口径（对齐现有 schema）

字段定义以 [`internal/catalogsync/provenance.go`](../internal/catalogsync/provenance.go) 与 [`catalog/provenance.json`](../catalog/provenance.json)（`schemaVersion: 1`）为准：

| 字段 | 枚举 / 约束 | 说明 |
| --- | --- | --- |
| `provenanceStatus` | `verified-author` \| `unknown` \| `converted-hold` \| `aggregate` | 来源出处状态，独立于格式与许可 |
| `formatOrigin` | `native-surge` \| `converted` \| `unknown` | 格式出身；现阶段仅准入 `native-surge`，跨工具移植标 `converted` / `converted-hold` 暂不录入 |
| `license.spdx` | 非空字符串（如 `MIT`、`GPL-3.0`、`Apache-2.0`、`NONE`） | 须与 `sources.json` 的 `license` 字段一致 |
| `license.source` | 字符串（许可证文件或仓库 URL） | 标注来源地址 |
| `license.note` | 字符串 | 补充作者限制声明（地域、非商业、学习交流等），仅标注不作门槛 |
| `riskTags` | 升序去重数组，枚举：`cookie`、`credential`、`mitm`、`script`、`unlock` | 与 `dist` 层 `riskFlags`（如 `mitm_decrypt`、`remote_script`、`external_source`）互补 |
| `decisionBasis` | 非空字符串 | 简明准入/排队/暂缓依据 |

路径白名单遵循 [`internal/catalogsync/sync.go`](../internal/catalogsync/sync.go) 的 `pathAllowed` 语义（支持精确路径、目录前缀或 glob；混合仓默认收紧到具体文件或子目录）。

---

## 1. 证据包填写模板（复制到 `docs/candidates/<slug>.md`）

```markdown
# 候选证据包：<owner>/<repo>（<单模块路径或范围>）

> 候选等级：A / B · 状态：待审 / 待负责人确认 / 排队 · 关联：#143 / #132

## 1. 基本信息与出处（Provenance）
- 仓库：`owner/repo`（非 fork / 非归档 / 默认分支 `<branch>` / Stars `<n>` / 最近推送 `<ISO8601>`）
- 收录范围：单模块 `<exact/path.sgmodule>` 或精确子目录 `<dir>`（说明为何不整仓收录）
- 最新提交 SHA：`<40-char git sha>`（`<date>`，`<commit message>`）
- 文件大小与 blob SHA：`<bytes>` B，`<40-char blob sha>`
- 原始直链：`https://github.com/<owner>/<repo>/blob/<branch>/<path>`
- 原创/方向证据：（列出作者署名、提交历史、若并行发布 Loon/QX 需证明 Surge → 其他端正向同步）
- `provenanceStatus`：`verified-author` / `unknown` / `converted-hold` / `aggregate`

## 2. 格式与头部元数据（Format）
- `formatOrigin`：`native-surge` / `converted` / `unknown`
- 头部字段：`#!name`、`#!desc`、`#!category`、`#!arguments`、`#!author`、`#!version`、`#!date`（缺失项显式列出）
- 声明区块统计：`[Rule]`、`[Map Local]`、`[Body Rewrite]`、`[URL Rewrite]`、`[Script]`、`[MITM]` 等条数

## 3. 与现有 Catalog 条目的功能差异（Diff vs Existing）
- 全量 blob SHA 查重：是否在 `catalog/dist/module-blobs.json` 命中相同指纹
- 同应用 / 同功能对照表：

| 对比对象（`moduleId`） | `blobSha`（前 8 位） | 最近提交日期 | 核心实现与域名 | 功能差异 / 互斥建议 |
| --- | --- | --- | --- | --- |
| `<sourceId>:<slug>` | `<sha8>` | `<date>` | `<脚本/Worker/规则>` | `<差异与是否建议互斥/保留>` |

- 独立价值结论：（为何值得新增，还是应保留现有直源）

## 4. MITM、外部脚本依赖与风险标签（Risk & Dependencies）
- `[MITM] hostname` 清单：列出全部域名及是否含通配符 / `h2 = true`
- 外部脚本 / 端点依赖：列出每个 `script-path` 及默认第三方后端域名、所属仓库许可状态与分支可变性
- 运行期副作用提示：（如 `engine=webview`、`max-size=-1`、`requires-body=1`、`binary-body-mode=1`、全局 DNS/REJECT 规则、Cookie/Token 抓取、修改本地配置等）
- `riskTags`（升序去重）：`["mitm", "script"]` 等
- 对应 `dist` `riskFlags` 预期：`mitm_decrypt` / `remote_script` / `external_source` / `cookie_capture` / `unlock_hack` 等

## 5. 许可标注（License — 仅标注，不作门槛）
```json
"license": {
  "spdx": "<SPDX or NONE>",
  "source": "<url>",
  "note": "<上游声明与跨仓依赖备注；按 2026-12-26 决议仅标注不作门槛>"
}
```

## 6. 基数对账字段（Baseline Reconciliation）
- 当前 `main` 基线提交：`<commit>`（数据快照 `<snapshotVersion>`）
- 变动前基数：`<sources>` 源 / `<modules>` 条（来自 `catalog/dist/status.json` 与 `catalog/provenance-ledger.json`）
- 本次预计增量：`+<n_sources>` 源 / `+<n_modules>` 条 → 预计 `<sources+n>` 源 / `<modules+m>` 条
- `#123` 零人工验收样本绑定：是 / 否（说明当前默认样本与排队关系；同一轮仅绑定一个样本源）
- 预期 `sources.json` 配置片段（**证据包阶段不写入 `sources.json`**）：
  - `paths`: `["<exact/path.sgmodule>"]`
  - `exclude`: `[]`（如有需要显式列出）
```

---

## 2. 候选分级与 B 级排队队列

> 基线说明：A 级优先候选 [`kokoryh/Sparkle` 单模块](./candidates/kokoryh-sparkle-bilibili.md) 已完成证据包，待负责人确认后开收录 PR。`#132` 原 11 待审源完整回链见 [`b5-a5-11-sources-decisions.md`](./candidates/b5-a5-11-sources-decisions.md)。
>
> 以下 B 级队列来源于 [Discussion #137](https://github.com/KolaFlow/miniapp-server/discussions/137) 第 3.1 节，按模板逐件补齐证据后再排队收录，**不机械凑量**。

| 等级 | 上游仓库 | 分支 / 许可标注 | 候选精确路径 | 现有对照 / 需补证项 | 状态 |
| --- | --- | --- | --- | --- | --- |
| A（优先） | `kokoryh/Sparkle` | `master` / `GPL-3.0` | `release/surge/module/bilibili.sgmodule`（1/19） | 见 [Sparkle 证据包](./candidates/kokoryh-sparkle-bilibili.md)；仅收单模块，其余 18 件不自动纳入 | 证据包已齐，待确认 |
| B（优先二验） | `conversun/SurgeRule` | `main` / `NONE` | `module/jpark.sgmodule`（1/9） | 窄范围静态原生规则、无 Catalog 同名；补实际效果与功能证据包（其他 8 件不自动入） | 排队待补证据 |
| B（优先二验） | `Walvez/surge-startup-ads` | `main` / `NONE` | `modules/YiKaoBang.sgmodule`（1/7） | 自有脚本原生候选，补域范围与体验证据；`dist/StartUpAds_Selected.sgmodule` 与 `modules/FakeiOSAds.sgmodule` 为 QX 派生，暂不录入；金融权限项不放行 | 排队待补证据 |
| B（功能备选） | `Squarelan/Proxy-Configuration` | `main` / `GPL-3.0` | `Surge/Swiftgram.sgmodule`、`Surge/Turrit.sgmodule`（2/5） | 对比现有 `mickeu:tg-306fe0b9`（已支持两客户端）；差异在于无需远程 JS 的窄范围静态 rewrite，确认无误伤后再按互斥族选收 | 排队待对比 |
| B（功能备选） | `OrionG-hub/Script-Lib` | `master` / `NONE` | `module/ippure/surge/IPPure.sgmodule`（1/6） | 全量审计发现已有 `vfelix7:surge--module--ippure_surge`、`vfelix7:surge--module--ip_purity_surge` 提供核心能力；需证额外用户价值后才收录。`google307` 归 `sukkaw-surge:modules--google_cn_307`；Amap/WeChat 属跨工具移植暂不录；`iReloc` 待风险确认 | 排队待对比 |
| B（待原创核验） | `Kefat/Scripts` | `main` / `NONE` | `surge/百度贴吧去广告.sgmodule`（1/16） | 需核实 `proto`/脚本出处并对比 `app2smile:module--tieba`；同目录另一贴吧文件引用 `app2smile` 不双收；其余含 QX/旧版/第三方复用不整仓导入 | 排队待溯源 |
| B（待安全/归属） | `neeko8/Surge` | `main` / `NONE` | `JarvisAI` / `APIFULI` / `云时代` / `虎牙`（待精确路径） | 逐条核原创与敏感令牌风险；`NodeSeek` 多账号改版去重；`bilibili` 回归 `kokoryh/Sparkle` 直源 | 排队待溯源 |
| B（待技术支持） | `NSRingo/TestFlight`、`Biliverse/Enhanced` | 正式 Release / `Apache-2.0` | `iRingo.TestFlight.sgmodule`、`Biliverse.Enhanced.sgmodule` | 源码树无稳定发布件，需先通过 Release adapter（[#144](https://github.com/KolaFlow/miniapp-server/issues/144)）验证资产下载、指纹与既有派生条目迁移 | 依赖 Release 适配 |
| B（待安全核验） | `001ProMax/Surge` | `main` / `NONE` | `Module/`（待逐件核验，3/4） | `RuleMatchingTime` 与现有 `BlackSpacee` 同作者/同能力变体不双收；其余 3 件待风险与差异证据 | 排队待补证据 |
| B（待依赖核查） | `MaYIHEI/paperclip` | `main` / 分段许可（`MIT` 仅覆盖自身结构） | `surge/`（2 件） | 含第三方脚本及 Cookie 抓取合集，非已证纯原创；暂缓逐依赖与安全复核，不收 `sanqi` 分拆版本 | 排队待依赖核查 |
