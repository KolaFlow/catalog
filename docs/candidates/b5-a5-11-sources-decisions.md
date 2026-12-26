# P2-B5-A5：`catalog#6` / `#9` 基数对账与 `#132` 11 待审源处置表

> 关联：[KolaFlow/miniapp-server#143](https://github.com/KolaFlow/miniapp-server/issues/143) · [KolaFlow/miniapp-server#132](https://github.com/KolaFlow/miniapp-server/issues/132) · [Discussion #137](https://github.com/KolaFlow/miniapp-server/discussions/137) · 模板：[`../candidate-evidence-template.md`](../candidate-evidence-template.md) · Sparkle 证据包：[`./kokoryh-sparkle-bilibili.md`](./kokoryh-sparkle-bilibili.md)
>
> **许可政策（2026-12-26 负责人决议）**：上游开源许可证与作者声明**仅作 JSON 标注**（`license.{spdx, source, note}`），不作收录、冻结、下线或合并门槛。以下 11 个待审源的暂缓/拒绝理由**均基于出处、重复、格式、安全风险或技术适配能力，不以许可为由**。

---

## 1. `catalog#6` 与 `catalog#9` 合并顺序与基数对账

两份在途 PR 均已于 `2026-12-25`（UTC）完成合并，且已在 P2-B5-A1（[`#13`](https://github.com/KolaFlow/catalog/pull/13)）中完成 `catalog/provenance.json` 与 `catalog/provenance-ledger.json` 标注回填：

| 顺序 | PR / 事件 | 提交 SHA（短） | 时间（UTC） | `sources.json` 源数 | `status.json`（源 / 条） | 变化摘要 | 快照 ID |
| ---: | --- | --- | --- | ---: | --- | --- | --- |
| 0 | `#132` 固定基线 | `65d231c` | `2026-12-24 17:20:41` | 77 | 77 / 1,772 | `+2 / -0 / ~887` | `snap-a865a0e62bf1` |
| 1 | `#137` 审计基线 | `e22e787` | `2026-12-25 17:02:45` | 77 | 77 / 1,773 | `+0 / -0 / ~4` | `snap-a72d54cdece4` |
| 2 | **`catalog#6` 合并**（`52Lxcloud/ScriptKit`） | `91d7b10` | `2026-12-25 17:55:00` | **78** | 77 / 1,773（待同步） | 注册 `52lxcloud-scriptkit`（`paths: ["Surge"]`，`MIT`） | `snap-a72d54cdece4` |
| 3 | `#6` 自动对账同步 | `21a11f7` | `2026-12-25 17:55:50` | 78 | **78 / 1,779** | **`+6 / -0 / ~0`**（Akile、Flarum、V2EX、NodeSeek、九号出行、极核签到） | `snap-e7f0610b8363` |
| 4 | **`catalog#9` 合并**（`xingjiu29/1688`） | `71f3a65` | `2026-12-25 17:59:12` | **79** | 78 / 1,779（待同步） | 注册 `xingjiu29-1688`（`NONE` + 地域限制备注） | `snap-e7f0610b8363` |
| 5 | `#9` 自动对账同步 | `0148d76` | `2026-12-25 17:59:57` | 79 | **79 / 1,780** | **`+1 / -0 / ~0`**（`xingjiu29-1688:1688`） | `snap-fb4ab791f602` |
| 6 | 最新数据对账（当前账本基线） | `cee7a37` | `2026-12-26 10:24:13` | 79 | **79 / 1,779** | `+0 / -1 / ~4`（上游移除 `blankmagic:module--block--advertisingplus`） | `snap-63f6cd4a526b` |
| 7 | **P2-B5-A1 合并**（当前 `main`） | `b92ec89` | `2026-12-26 15:33:57` | **79** | **79 / 1,779** | 新增 `provenance.json` / `provenance-ledger.json`（不增减源/条） | `snap-63f6cd4a526b` |

### 1.1 两源当前标注核对（来源：[`catalog/provenance.json`](../../catalog/provenance.json)）

- **`52lxcloud-scriptkit`**（6 条）：`provenanceStatus: "verified-author"`、`formatOrigin: "native-surge"`、`license.spdx: "MIT"`（`note` 已保留 README 仅供学习交流 / 禁止商业及非法用途声明）、`riskTags: ["cookie", "credential", "mitm", "script"]`。
- **`xingjiu29-1688`**（1 条）：`provenanceStatus: "verified-author"`、`formatOrigin: "native-surge"`、`license.spdx: "NONE"`（`note` 已保留原作者「请勿在中国大陆境内传播」声明）、`riskTags: ["mitm", "script"]`。

### 1.2 当前账本质量快照（[`catalog/provenance-ledger.json`](../../catalog/provenance-ledger.json)）

- 账本基线提交：`cee7a378a167c78d1e0b52f9bcbf2992a927e16535817977b93e1992e72c4a31`（`staleReferenceDate: 2026-12-26`）
- 总计：**79 源 / 1,779 条**（唯一 blob `1,762`；精确重复 `12` 组 / 可折叠冗余展示 `17` 条；超期源 `22`）
- 出处分布：`verified-author` 41 源 / 223 条（12.54%）、`unknown` 18 源 / 330 条（18.55%）、`aggregate` 20 源 / 1,226 条（68.92%）、`converted-hold` 0 源 / 0 条（0.00%）
- SPDX 分布（条数）：`GPL-3.0` 830、`NONE` 713、`MIT` 154、`Apache-2.0` 71、`AGPL-3.0` 11

### 1.3 与 `#123` 零人工验收样本的衔接

- 按 `#137` / `#143` 默认口径，**`catalog#6`（`52lxcloud-scriptkit`）作为 `#123` 零人工验收的默认样本候选**；`kokoryh/Sparkle` 单模块证据包已就绪并排队（若负责人改选 Sparkle，则同一轮验收只绑定该单源，不同时混入两个新源变量）。
- 仅在 `catalog` 侧变更来源注册，不改动下游后端或前端代码以适配单个上游。

---

## 2. `#132` 原 11 个待审上游源逐条处置表

> 依据：[Dot 独立复审（#132 comment 8071790056）](https://github.com/KolaFlow/miniapp-server/issues/132#issuecomment-8071790056) 及 [Discussion #137](https://github.com/KolaFlow/miniapp-server/discussions/137)。`#132` 初盘站点索引共 368 条，复审仓库当前默认分支共 **376 个 `.sgmodule` 文件**（外加 `NSRingo/TestFlight` 正式 Release 附件 1 个）；与基线对比均无字节完全相同 blob，但大量属于同源改版、第三方脚本复用或跨工具移植。

| # | 上游仓库 | 站内索引 / 复审文件数 | 当前处置 | 核心依据（**非许可理由**） | 后续路径 |
| ---: | --- | ---: | --- | --- | --- |
| 1 | `Servant9527/Surge` | 283 / 283 | **拒绝整仓 / 暂不录入** | **出处/格式**：大规模无署名搬运镜像（267/283 使用可莉图标资源，可追溯 `luestr/ProxyResource` 等 Loon 生态移植）；`Script-Hub`、`Sub-Store`、`WeatherKit`、`fmz200` 等原仓已收录 | 仅在未来确证个别原作者直源时单独提证据包 |
| 2 | `sanqi37777/Surge-Modules` | 32 / 34 | **拒绝整仓 / 暂不录入** | **出处/格式**：`Docs/sources-20261211.json` 证实多为第三方与跨工具适配（Loon/QX/Python/青龙转换）；`Sub-Store` 等已入库，`MaYIHEI/paperclip` 有作者直发仓 | `network-radar`、`emby-direct` 需先逐件证原创后再按模板排队 |
| 3 | `Kefat/Scripts` | 12 / 16（Surge 目录 15） | **暂缓（仅保留 1 件 B 级单模块候选）** | **重复/出处/格式**：另一贴吧文件复用 `app2smile`，`ipaTool` 同 `githubdulong`，`JD` 引 `fmz200`，`BiliBili` 指 `kokoryh/Sparkle`；多件为 QX 复用或停更旧版。仅 `surge/百度贴吧去广告.sgmodule` 有自有 `TB/settings/proto` 候选，但 `proto` 来源待核 | B 级排队，见 [`../candidate-evidence-template.md`](../candidate-evidence-template.md) |
| 4 | `ConsHorGod/Surge` | 9 / 10 | **拒绝整仓 / 暂不录入** | **重复/安全**：`Twitter` / `Telegram` 归一策略组后与已收录 `ty7817` 有效配置 87/87、78/78 行匹配；`IPv6`/隐藏 VPN 已有同功能；`Reddit` 拼接他人；MITM 排除模块实际关闭证书校验，与描述不符 | 不再跟进 |
| 5 | `Patato-H/rules` | 6 / 6 | **暂不录入（跨工具移植）** | **格式**：6/6 均指向 `ZenmoFeiShi/Qx` 脚本，原仓无 `.sgmodule`，提交记录明示 QX 兼容，属 `QX → Surge` 移植 | 归入未来跨工具候选池附录，不进原生 Catalog |
| 6 | `WenJunDuan/Rlues` | 6 / 6 | **暂缓 / 不整仓收录** | **重复/格式/安全**：`Fries.DNS/General`、`LocationService`、`News` 指向已收录 `VirgilClyne/GetSomeFries`、`NSRingo/MapKit`、`NSRingo/News`（4 件去重）；`Task` 引用 `ClydeTime/Quantumult` 属跨工具适配；`Claude.CookieCleaner` 涉登录 Cookie 清理与宽范围 MITM，需安全审查 | `Claude.CookieCleaner` 维持安全暂缓，无明确需求不启 |
| 7 | `neeko8/Surge` | 6 / 7 | **暂缓（不整仓收录）** | **重复/出处/风险**：`NodeSeek` 多账号为已有直源改版（去重）；`bilibili` 指向 `kokoryh/Sparkle` 固定版（回归原作者直源）；`JarvisAI`、`APIFULI`、`云时代`两版、`虎牙`涉敏感令牌与原创归属待核 | B 级排队逐条补证 |
| 8 | `Masamisuki/Tool` | 5 / 4 | **暂不录入** | **重复/出处**：`YouTube` 为 `gholts`/已收录 `Maasea` 派生，`京东`同 `mickeu` 脚本（去重）；自用去广告合集缺独立出处；`虎扑`与已收录 `MeChenCC` 存在接口重合待核 | 不整仓收录 |
| 9 | `Hellow2026/Network` | 4 / 4 | **暂缓** | **重复/安全**：2 个 WireGuard 回环变体同功能（Self 含默认共享密钥风险、WG 会写当前配置）；`Local Device Loopback` 与已收录 `mickeu:localdeviceloopback` 功能重合；`Monitor` 需敏感 API 权限并存在设备管理副作用 | 无新增必要，维持暂缓 |
| 10 | `OrionG-hub/Script-Lib` | 4 / 6 | **B 级功能备选（不整仓收录）** | **重复/格式**：经全量审计发现核心能力 `IPPure` 已有 `vfelix7:surge--module--ippure_surge` 与 `vfelix7:surge--module--ip_purity_surge`；`google307` 与 `sukkaw-surge:modules--google_cn_307` 同用途去重；`Amap`/`WeChat` 同步脚本明示 QX/Loon 来源（跨工具移植暂不录）；`Telegram302` 原始仓未证；`iReloc` 待风险确认 | 仅在证明相对 `vfelix7` 的额外用户价值后单收 `IPPure.sgmodule` |
| 11 | `NSRingo/TestFlight` | 1 / 0（源码树；Release 1） | **待技术适配后直源迁移** | **技术限制（非原创/非许可拒绝）**：源码分支无 `.sgmodule`，仅通过 GitHub Release（最新 `v3.4.0`）发布 `iRingo.TestFlight.sgmodule`（2,985 B）；现有 `nuvora-f44c84` 派生版本需待直源接入后去重迁移 | 归入 [`#144`（B5-A6 Release 适配单源实证）](https://github.com/KolaFlow/miniapp-server/issues/144) |

---

## 3. 收口结论

- **`#132` 11 个待审源**：当前 **0 仓整仓放行**；**1 仓**（`NSRingo/TestFlight`）转入 `#144` Release 适配；**3 仓**（`OrionG-hub/Script-Lib`、`Kefat/Scripts`、`neeko8/Surge`）保留单模块 B 级候选；**其余 7 仓**因重复、跨工具移植、搬运聚合或安全风险暂缓/拒绝。
- **优先新增单模块**：溯源回流的原作者直源 **`kokoryh/Sparkle` `release/surge/module/bilibili.sgmodule`**（见 [`./kokoryh-sparkle-bilibili.md`](./kokoryh-sparkle-bilibili.md)）已完成证据包，待负责人确认后再开单模块收录 PR。
- **本次 PR 不改动** `catalog/sources.json`、`catalog/provenance.json` 或任何生成产物。
