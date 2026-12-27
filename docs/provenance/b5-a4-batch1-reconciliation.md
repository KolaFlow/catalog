# P2-B5-A4 首批混合源治理与 `converted-hold` 对账报告

> 关联议题：[`KolaFlow/miniapp-server#142`](https://github.com/KolaFlow/miniapp-server/issues/142)、[`#145`](https://github.com/KolaFlow/miniapp-server/issues/145)、[`#132`](https://github.com/KolaFlow/miniapp-server/issues/132)
> 数据基线：`KolaFlow/catalog@2727b65`（`80` 源 / `1,780` 模块）；对照 A1 冻结账本基线 `cee7a378`（`79` 源 / `1,779` 模块）
> 策略原则：依据 2026-12-26 负责人决议，开源许可仅作 JSON 标注、不作收录/下线/冻结门槛；**禁止仅凭仓名或扩展名推断转换**，每一条 `converted-hold` 均绑定已核验的 HTTPS 原格式证据链接（Loon `.plugin`/`.lpx`、Quantumult X `.conf`/`.snippet`/`[rewrite_local]` 或 Stash `.stoverride`）；未运行任何第三方脚本。

## 1. 状态计数对账表

所有数字均通过 `scripts/build_provenance_ledger.py` 从 `catalog/sources.json`、`catalog/provenance.json` 与 `catalog/dist/` 确定性复算，未改动冻结基线 `catalog/provenance-ledger.json`（保留供 A1/A2 单测校验）。

| `provenanceStatus` | A1 冻结基线（`cee7a378`, `79 / 1,779`） | B5-A4 前实时基线（`2727b65`, `80 / 1,780`） | B5-A4 首批后实时基线（`2727b65`, `80 / 1,780`） | 相对 B5-A4 前变化 |
| --- | ---: | ---: | ---: | ---: |
| `verified-author` | 41 源 / 223 条（12.54%） | 42 源 / 224 条（12.58%） | 42 源 / 224 条（12.58%） | 0 源 / 0 条 |
| `unknown` | 18 源 / 330 条（18.55%） | 18 源 / 330 条（18.54%） | 18 源 / 318 条（17.87%） | 0 源 / -12 条 |
| `converted-hold` | 0 源 / 0 条（0.00%） | 0 源 / 0 条（0.00%） | 0 源 / **34 条（1.91%）** | 0 源 / **+34 条** |
| `aggregate` | 20 源 / 1,226 条（68.92%） | 20 源 / 1,226 条（68.88%） | 20 源 / 1,204 条（67.64%） | 0 源 / -22 条 |
| **合计** | **79 源 / 1,779 条** | **80 源 / 1,780 条** | **80 源 / 1,780 条** | **0 源 / 0 条** |

**变化勾稽说明**：
- A1（`79 / 1,779`）→ B5-A4 前实时（`80 / 1,780`）：新增 `kokoryh-sparkle`（+1 源 / +1 条 `verified-author`，`KolaFlow/catalog#19`）。
- B5-A4 前 → B5-A4 首批后：
  - `unknown` `-12`：`zhiaon-modules` 移出 10 条（8 条 `converted-hold`、2 条 `aggregate`）+ `black-magic-lab` 移出 2 条（`aggregate`）。
  - `aggregate` `-22`：移出 26 条至 `converted-hold`（`blackspacee` 23、`nuvora-f44c84` 2、`githubdulong-script` 1），同时从 `unknown` 移入 4 条（`zhiaon-modules` 2、`black-magic-lab` 2），净变 `-26 + 4 = -22`。
  - `converted-hold` `+34`：`blackspacee` 23 + `zhiaon-modules` 8 + `nuvora-f44c84` 2 + `githubdulong-script` 1。
- 其它账本不变量：`uniqueBlobs = 1,763`、`duplicateDisplayCount = 17`、`exactDuplicateGroupCount = 12`、`staleSourcesCount = 22`；34 条 `converted-hold` 与 `catalog/aliases.json` 中 17 条活跃别名 **0 冲突**。

### 1.1 首批 8 个目标源覆盖率（100% 逐项核验，共 `394` 条）

| `sourceId` | 模块数 | 源级默认 `provenanceStatus` / `formatOrigin` | 核验后有效分布 | `moduleOverrides` 数 |
| --- | ---: | --- | --- | ---: |
| `blackspacee` | 89 | `aggregate` / `unknown` | `aggregate`: 66，`converted-hold`: 23 | 40（23 hold + 17 agg） |
| `bit-kitchen` | 53 | `unknown` / `native-surge`（已更新） | `unknown`: 53 | 0 |
| `zhiaon-modules` | 49 | `unknown` / `native-surge` | `unknown`: 39，`converted-hold`: 8，`aggregate`: 2 | 10（8 hold + 2 agg） |
| `zqzess` | 45 | `aggregate` / `unknown` | `aggregate`: 45 | 8（8 agg） |
| `githubdulong-script` | 43 | `aggregate` / `unknown` | `aggregate`: 42，`converted-hold`: 1 | 4（1 hold + 3 agg） |
| `nuvora-f44c84` | 40 | `aggregate` / `unknown` | `aggregate`: 38，`converted-hold`: 2 | 6（2 hold + 4 agg） |
| `rabbit-spec` | 39 | `aggregate` / `unknown` | `aggregate`: 39 | 11（11 agg） |
| `black-magic-lab` | 36 | `unknown` / `native-surge`（已更新） | `unknown`: 34，`aggregate`: 2 | 2（2 agg） |
| **合计** | **394** | — | `converted-hold`: **34**，`aggregate`: **234**，`unknown`: **126** | **81**（34 hold + 47 agg） |

> 注：`234 = 66 + 2 + 45 + 42 + 38 + 39 + 2`，`126 = 53 + 39 + 34`，`34 + 234 + 126 = 394`。

## 2. `converted-hold` 导出命令与清单（34 条）

可复现导出命令（输出目录建议用 `/tmp` 避免污染仓库工作树）：

```bash
python3 scripts/build_provenance_ledger.py \
  --out /tmp/ledger.json \
  --export-converted-hold /tmp/converted-hold.json
```

| `moduleId` | `sourceId` | 原格式 | `riskTags` | 原格式证据链接（HTTPS） | 判定依据 |
| --- | --- | --- | --- | --- | --- |
| `blackspacee:module--adblock--555ad` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/ddgksf2013/Scripts/blob/master/555Ad.js](https://github.com/ddgksf2013/Scripts/blob/master/555Ad.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 @ddgksf2013） |
| `blackspacee:module--adblock--aiqicha` | `blackspacee` | Loon | `mitm` | [github.com/luestr/ProxyResource/blob/main/README.md](https://github.com/luestr/ProxyResource/blob/main/README.md) | 模块含 #!loon_version=3.2.1(749) 且 #!homepage 指向可莉 Loon 资源仓，属 Loon 移植模块 |
| `blackspacee:module--adblock--blockad` | `blackspacee` | Loon | `mitm` | [gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin](https://gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin) | 模块 #!homepage 指向可莉 Loon 插件目录且 #!author=可莉🅥，属 Loon 插件移植模块 |
| `blackspacee:module--adblock--cainiao` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/ddgksf2013/Rewrite/blob/master/AdBlock/CainiaoAds.conf](https://github.com/ddgksf2013/Rewrite/blob/master/AdBlock/CainiaoAds.conf) | 模块 #!homepage 指向 ddgksf2013 QX 重写配置（现上游路径为 AdBlock/CainiaoAds.conf），属 QX 移植模块 |
| `blackspacee:module--adblock--doubanwebsite` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/ddgksf2013/Rewrite/blob/master/Html/Douban.conf](https://github.com/ddgksf2013/Rewrite/blob/master/Html/Douban.conf) | 模块 #!homepage 指向 ddgksf2013/Rewrite QX 配置 Html/Douban.conf，属 QX 移植模块 |
| `blackspacee:module--adblock--mini_program_ddgksf2013` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/ddgksf2013/Rewrite/blob/master/AdBlock/Applet.conf](https://github.com/ddgksf2013/Rewrite/blob/master/AdBlock/Applet.conf) | 模块 #!homepage 指向 ddgksf2013/Rewrite QX 配置 AdBlock/Applet.conf，属 QX 移植模块 |
| `blackspacee:module--adblock--mini_program_fmz200` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/fmz200/wool_scripts/blob/main/QuantumultX/rewrite/cleanup.snippet](https://github.com/fmz200/wool_scripts/blob/main/QuantumultX/rewrite/cleanup.snippet) | 模块 #!homepage 指向 fmz200/wool_scripts QX 片段 cleanup.snippet，属 QX 移植模块 |
| `blackspacee:module--adblock--mini_program_keli` | `blackspacee` | Loon | `mitm,script` | [gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin](https://gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin) | 模块 #!homepage 指向可莉 Loon 插件目录且 #!author=可莉🅥，属 Loon 插件移植模块 |
| `blackspacee:module--adblock--remove_ads_by_keli` | `blackspacee` | Loon | `mitm` | [gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin](https://gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin) | 模块 #!homepage 指向可莉 Loon 插件目录且 #!author=可莉🅥，属 Loon 插件移植模块 |
| `blackspacee:module--adblock--webadblock` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/ddgksf2013/Rewrite](https://github.com/ddgksf2013/Rewrite)、[github.com/ddgksf2013/Scripts/blob/master/adguard.js](https://github.com/ddgksf2013/Scripts/blob/master/adguard.js) | 模块 #!homepage 指向 ddgksf2013/Rewrite QX 配置 Html/WebAdBlock.conf 并引用其脚本 adguard.js，属 QX 移植模块 |
| `blackspacee:module--adblock--xianyu` | `blackspacee` | Loon | `mitm,script` | [github.com/luestr/ProxyResource/blob/main/README.md](https://github.com/luestr/ProxyResource/blob/main/README.md) | 模块含 #!loon_version=3.2.1(749) 且 #!homepage 指向可莉 Loon 资源仓，属 Loon 移植模块 |
| `blackspacee:module--function--endlessgoogle` | `blackspacee` | Loon | `mitm,script` | [github.com/BlackSpacee/Loon/blob/main/Plugin/Function/EndlessGoogle.plugin](https://github.com/BlackSpacee/Loon/blob/main/Plugin/Function/EndlessGoogle.plugin) | 脚本引用同作者 BlackSpacee/Loon 仓且上游存在同名 Loon .plugin，属 Loon 移植模块 |
| `blackspacee:module--function--fileball_mount` | `blackspacee` | Loon | `script` | [gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin](https://gitlab.com/lodepuly/vpn_tool/-/tree/master/Tool/Loon/Plugin)、[github.com/luestr/ProxyResource/blob/main/Resource/Markdown/Fileball/README.md](https://github.com/luestr/ProxyResource/blob/main/Resource/Markdown/Fileball/README.md) | 模块 #!homepage 指向可莉 Loon 插件目录且 #!openUrl 指向 ProxyResource Fileball 文档，属 Loon 插件移植模块 |
| `blackspacee:module--function--qx-resource-preview` | `blackspacee` | Quantumult X | `mitm,script` | [github.com/chengkongyiban/shadowrocket/blob/main/scripts/qx-resource-preview.js](https://github.com/chengkongyiban/shadowrocket/blob/main/scripts/qx-resource-preview.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 @chengkongyiban） |
| `blackspacee:module--function--vvebo_repair` | `blackspacee` | Stash | `mitm,script` | [github.com/suiyuran/stash/blob/main/override/fix-vvebo.stoverride](https://github.com/suiyuran/stash/blob/main/override/fix-vvebo.stoverride) | 上游 suiyuran/stash 仅提供 Stash override/fix-vvebo.stoverride，属 Stash 移植模块 |
| `blackspacee:module--unlockvip--baimiao` | `blackspacee` | Quantumult X | `mitm,script,unlock` | [github.com/yqc007/QuantumultX/blob/master/BaiMiaoGoldVipCrack.js](https://github.com/yqc007/QuantumultX/blob/master/BaiMiaoGoldVipCrack.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 Hausd0rff） |
| `blackspacee:module--unlockvip--gaoding` | `blackspacee` | Loon | `mitm,script,unlock` | [github.com/BlackSpacee/Loon/blob/main/Plugin/UnlockVip/Gaoding.plugin](https://github.com/BlackSpacee/Loon/blob/main/Plugin/UnlockVip/Gaoding.plugin) | 脚本引用 BlackSpacee/Loon 仓且上游存在同名 Loon .plugin，属 Loon 移植模块 |
| `blackspacee:module--unlockvip--keep` | `blackspacee` | Quantumult X | `mitm,script,unlock` | [github.com/89996462/Quantumult-X/blob/main/ycdz/keep.js](https://github.com/89996462/Quantumult-X/blob/main/ycdz/keep.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 89996462） |
| `blackspacee:module--unlockvip--picesw` | `blackspacee` | Quantumult X | `mitm,script,unlock` | [github.com/89996462/Quantumult-X/blob/main/ycdz/Picsew.js](https://github.com/89996462/Quantumult-X/blob/main/ycdz/Picsew.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 89996462） |
| `blackspacee:module--unlockvip--pixelanceai` | `blackspacee` | Quantumult X | `mitm,script,unlock` | [github.com/89996462/Quantumult-X/blob/main/ycdz/Pixelance.js](https://github.com/89996462/Quantumult-X/blob/main/ycdz/Pixelance.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 89996462） |
| `blackspacee:module--unlockvip--spotify` | `blackspacee` | Loon | `mitm,script,unlock` | [github.com/app2smile/rules/blob/master/plugin/spotify.plugin](https://github.com/app2smile/rules/blob/master/plugin/spotify.plugin) | 模块 #!openUrl 指向 app2smile/rules/plugin/spotify.plugin 且上游无 spotify.sgmodule，属 Loon 插件移植模块（已回链原作者 app2smile） |
| `blackspacee:module--unlockvip--xunlei` | `blackspacee` | Quantumult X | `mitm,script,unlock` | [github.com/89996462/Quantumult-X/blob/main/ycdz/xunlei.js](https://github.com/89996462/Quantumult-X/blob/main/ycdz/xunlei.js) | 经核验上游脚本头含 Quantumult X url script-response-body 声明，属 QX 移植模块（原作者 89996462） |
| `blackspacee:module--unlockvip--zuotangall` | `blackspacee` | Quantumult X | `mitm,script,unlock` | [github.com/89996462/Quantumult-X/blob/main/ycdz/zt.js](https://github.com/89996462/Quantumult-X/blob/main/ycdz/zt.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 89996462） |
| `githubdulong-script:surge--jdapp_to_union` | `githubdulong-script` | Quantumult X | `mitm,script` | [github.com/id77/QuantumultX/blob/master/Script/jdapp_to_union.js](https://github.com/id77/QuantumultX/blob/master/Script/jdapp_to_union.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 id77） |
| `nuvora-f44c84:modules--miguvideo-adblock-lite` | `nuvora-f44c84` | Quantumult X | `无` | [github.com/fmz200/wool_scripts/blob/main/QuantumultX/rewrite/rewrite.snippet](https://github.com/fmz200/wool_scripts/blob/main/QuantumultX/rewrite/rewrite.snippet) | 模块头明确注明 Rules adapted from fmz200/wool_scripts QuantumultX/rewrite/rewrite.snippet |
| `nuvora-f44c84:modules--umetrip-adblock-lite` | `nuvora-f44c84` | Loon | `mitm,script` | [github.com/xingjiu29/Umetrip/blob/d794d34b3718c24692befe0f7a4b139a2070aa81/umetrip.plugin](https://github.com/xingjiu29/Umetrip/blob/d794d34b3718c24692befe0f7a4b139a2070aa81/umetrip.plugin) | 模块头明确注明 Surge format conversion of xingjiu29/Umetrip umetrip.plugin（固定提交 d794d34b） |
| `zhiaon-modules:caiyun-weather` | `zhiaon-modules` | Loon | `mitm,script,unlock` | [github.com/6otho/Loon_tool/blob/main/Plugin/cytq_ad_vip.plugin](https://github.com/6otho/Loon_tool/blob/main/Plugin/cytq_ad_vip.plugin) | 模块内注记等价 Loon 的 reject-dict 且 #!homepage 指向 6otho/Loon_tool，上游原件为 cytq_ad_vip.plugin |
| `zhiaon-modules:ikuuu` | `zhiaon-modules` | Loon | `cookie,credential,mitm,script` | [github.com/Yjwj205/loon-modules/blob/main/ikuuu-checkin.plugin](https://github.com/Yjwj205/loon-modules/blob/main/ikuuu-checkin.plugin) | 模块 #!homepage 指向 Yjwj205/loon-modules，上游原件为 Loon 插件 ikuuu-checkin.plugin |
| `zhiaon-modules:pingme-auto` | `zhiaon-modules` | Loon | `cookie,credential,mitm,script,unlock` | [github.com/6otho/Loon_tool/blob/main/Plugin/PingMe.lpx](https://github.com/6otho/Loon_tool/blob/main/Plugin/PingMe.lpx) | 模块说明明确注明「由 Loon 插件转换」，上游原件为 6otho/Loon_tool PingMe.lpx |
| `zhiaon-modules:spotify-enhance` | `zhiaon-modules` | Loon | `credential,mitm,script,unlock` | [github.com/6otho/Loon_tool/blob/main/Plugin/Spotify_vip_ad.plugin](https://github.com/6otho/Loon_tool/blob/main/Plugin/Spotify_vip_ad.plugin)、[github.com/6otho/Loon_tool/blob/main/Plugin/spotify.lpx](https://github.com/6otho/Loon_tool/blob/main/Plugin/spotify.lpx) | 模块说明明确注明「由 Loon 插件合并转换」且 #!homepage 指向 6otho/Loon_tool（Spotify_vip_ad.plugin + spotify.lpx） |
| `zhiaon-modules:wetalk-auto` | `zhiaon-modules` | Loon | `cookie,credential,mitm,script,unlock` | [github.com/6otho/Loon_tool/blob/main/Plugin/WeTalk.lpx](https://github.com/6otho/Loon_tool/blob/main/Plugin/WeTalk.lpx) | 模块说明明确注明「由 Loon 插件转换」且 #!homepage 指向 6otho/Loon_tool，上游原件为 WeTalk.lpx |
| `zhiaon-modules:xiaoheihe-checkin` | `zhiaon-modules` | Loon | `cookie,credential,mitm,script` | [github.com/6otho/Loon_tool/blob/main/Plugin/xiaoheihe.plugin](https://github.com/6otho/Loon_tool/blob/main/Plugin/xiaoheihe.plugin) | 模块说明明确注明「由 Loon 插件转换」且 #!homepage 指向 6otho/Loon_tool heybox.js，上游原件为 xiaoheihe.plugin |
| `zhiaon-modules:xiaohongshu-adblock` | `zhiaon-modules` | Loon | `mitm,script` | [github.com/6otho/Loon_tool/blob/main/Plugin/xiaohongshu.plugin](https://github.com/6otho/Loon_tool/blob/main/Plugin/xiaohongshu.plugin) | 模块内注记「原插件标注为实验功能」，对应上游 Loon 插件 6otho/Loon_tool Plugin/xiaohongshu.plugin |
| `zhiaon-modules:youtube-adblock` | `zhiaon-modules` | Loon | `mitm,script` | [github.com/devchristian1337/loon-plugins/blob/main/Plugins/YouTube.lpx](https://github.com/devchristian1337/loon-plugins/blob/main/Plugins/YouTube.lpx) | 模块说明明确注明原插件经 Loon 条件语法实现且 #!homepage 指向 devchristian1337/loon-plugins，原件为 YouTube.lpx |

## 3. 原作者回链与改名仓核查（47 条 `aggregate` 覆盖）

本批对引用已有直源或第三方原生 Surge 仓的 47 条副本/混合条目补充了 `moduleOverrides` 回链标注，**未新增任何重复源**：

- `blackspacee`（17 条 `native-surge`）：回链 `xream/scripts`（8：`panel--crypto`、`panel--interface-info`、`panel--ipinfo_xream`、`panel--kill_active`、`panel--netisp`、`panel--network-speed`、`panel--network-x`、`panel--troubleshoot`）、`NobyDa/Script`（4）、`Maasea/sgmodule`（2）、`app2smile/rules`（1）、`ClydeTime/Surge`（1）、`zqzess/rule_for_quantumultX`（1）。
- `rabbit-spec`（11 条 `native-surge`）：回链 `xream/scripts`（3）、`sub-store-org/Sub-Store`（4）、`app2smile/rules`（2）、`NobyDa/Script`（2）。
- `zqzess`（8 条 `native-surge`）：混合引用 `NobyDa/Script`、`app2smile/rules`、`chavyleung/scripts`、`yichahucha/surge` 等直源的原生 Surge 模块已显式回链。
- `nuvora-f44c84`（4 条 `native-surge`）：4 条 iRingo 镜像回链 `NSRingo/LocationServices`、`NSRingo/Siri`、`NSRingo/TestFlight`（`#144`）、`NSRingo/WeatherKit`。
- `githubdulong-script`（3 条 `native-surge`）：回链 `langkhach270389/Surge-LK`、`VirgilClyne/Cloudflare`、`NSRingo/TestFlight` + `chavyleung/scripts`。
- `zhiaon-modules`（2 条 `unknown`）：`adguard-safari-unlock`（上游 `chxm1023/Rewrite` 主分支清空无法核验原格式）与 `network-info`（同时涉及 `6otho/Loon_tool` 与 `net-lsp-x` xream 面板接口）。
- `black-magic-lab`（2 条 `native-surge`）：回链 `Neurogram-R/Surge` 与 `tasi788/Whosis-Sayings`。

**上游改名仓核查（0 重复注册）**：
- `Biliverse/ADBlock`（原 `BiliUniverse/ADBlock`）→ 唯一条目 `biliverse-adblock`
- `Biliverse/Global`（原 `BiliUniverse/Global`）→ 唯一条目 `biliverse-global`
- `NSRingo/MapKit`（原 `NSRingo/GeoServices`）→ 唯一条目 `nsringo-mapkit`

## 4. 保守留置与未标记为 `converted-hold` 的说明

以下条目在本批中**不标记为 `converted-hold`**，避免仅凭仓名、作者名或不可达链接误判：

1. **上游仓库 404 / 主分支清空（无法读取原格式证据）**：如 `blackspacee` 中引用 `chxm1023/Rewrite`（主分支 `ddm1023` 仅保留 `README.md` 跳转）、`RuCu6/QuanX`（404）、`Yu9191/Rewrite`（404）、`ddgksf2013/MoYu`（404）、`ddgksf2013/Cuttlefish`（404），以及 `zhiaon-modules:adguard-safari-unlock`。
2. **上游脚本头明示多端兼容或未单独声明非 Surge 格式**：如 `Peng-YM/QuanX`（仓库声明面向 QX/Loon/Surge/Shadowrocket）、`ClydeTime/Quantumult/Script/Task/BiliBili.js`（脚本头声明 `脚本兼容: QuantumultX, Surge, Loon`）、`wf021325/qx/js/jd_price.js`（注释写明源于 `githubdulong/Script/master/jd_price2.sgmodule`）、`Marol62926/MarScrpt`（仅 `.js` 无 QX/Loon 配置头）。
3. **仓名含 QX 但模块为原生 Surge 或混合自建**：`zqzess/rule_for_quantumultX` 中 37 条自建/规则 Surge 模块与 8 条混合直源模块未凭仓名标为移植。
4. **原生 Surge 自托管 / 独立 JQ 改写**：`bit-kitchen`（53 条纯 Surge 规则/URL Rewrite）、`black-magic-lab`（34 条自托管 `kinta.ma/surge/scripts/*`）、`nuvora-f44c84` 中其余参考公开接口线索的独立 JQ 精简模块。
5. **待续批次**：
   - `#142` Batch 2：其余较小规模混合/聚合源（`ty7817`、`mechencc`、`mickeu`、`androidcn`、`yxjxx`、`ppproxy`、`gys619`、`bunizao`、`ibl3nd`、`aioneas-surge`、`deezertidal`、`anyehttp`、`elnfnoosm`、`tickmao` 等）。
   - `#141`（P2-B5-A3）：`fmz200` 728 条分批逐项治理（不在本单重复）。
