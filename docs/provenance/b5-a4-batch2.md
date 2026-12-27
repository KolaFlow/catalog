# P2-B5-A4 第二批混合源治理与 `converted-hold` 对账报告

> 关联议题：[`KolaFlow/miniapp-server#142`](https://github.com/KolaFlow/miniapp-server/issues/142)、[`#145`](https://github.com/KolaFlow/miniapp-server/issues/145)、[`#132`](https://github.com/KolaFlow/miniapp-server/issues/132)
> 数据基线：`KolaFlow/catalog@cba1b86`（`80` 源 / `1,780` 模块）；对照首批 [`KolaFlow/catalog#22`](https://github.com/KolaFlow/catalog/pull/22) 与 A1 冻结账本 `cee7a378`（`79` 源 / `1,779` 模块）。说明：14 个第二批源的固定提交核验采集自 `66b0cc0`；随后 `cba1b86` 仅更新 `zhiaon-modules:nodeseek-checkin` 版本及 `blackspacee` / `zhiaon-modules` / `deezertidal` 的 `sourceRef`，`catalog-deezertidal.json` 内容与 blob SHA 未变（本文证据链接均固定到实际校验 SHA-1 的提交）。
> 策略原则：依据 2026-12-26 负责人决议，开源许可仅作 JSON 标注、不作收录/下线/冻结门槛；**禁止仅凭仓名或扩展名推断转换**，每条 `converted-hold` 均绑定已核验 HTTPS 原格式证据链接（Loon / Quantumult X / Stash），只读文本、未执行任何第三方脚本。

## 1. 状态计数对账表

所有数字均通过 `scripts/build_provenance_ledger.py` 从 `catalog/sources.json`、`catalog/provenance.json` 与 `catalog/dist/` 确定性复算，**未改动**冻结基线 `catalog/provenance-ledger.json`（保留供 A1/A2 单测校验）。

| `provenanceStatus` | A1 冻结基线（`cee7a378`, `79 / 1,779`） | B5-A4 首批后（`2727b65`, `80 / 1,780`） | B5-A4 第二批后（`cba1b86`, `80 / 1,780`） | 相对首批变化 |
| --- | ---: | ---: | ---: | ---: |
| `verified-author` | 41 源 / 223 条（12.54%） | 42 源 / 224 条（12.58%） | 42 源 / 224 条（12.58%） | 0 源 / 0 条 |
| `unknown` | 18 源 / 330 条（18.55%） | 18 源 / 318 条（17.87%） | 18 源 / 320 条（17.98%） | 0 源 / +2 条 |
| `converted-hold` | 0 源 / 0 条（0.00%） | 0 源 / 33 条（1.85%） | 0 源 / **55 条（3.09%）** | 0 源 / **+22 条** |
| `aggregate` | 20 源 / 1,226 条（68.92%） | 20 源 / 1,205 条（67.70%） | 20 源 / 1,181 条（66.35%） | 0 源 / -24 条 |
| **合计** | **79 源 / 1,779 条** | **80 源 / 1,780 条** | **80 源 / 1,780 条** | **0 源 / 0 条** |

**变化勾稽说明**：
- 本批 14 个源共 `242` 条，此前均处于源级默认 `aggregate`。
- `converted-hold` `+22`：`gys619` 13 + `mechencc` 4 + `androidcn` 2 + `mickeu` 1 + `deezertidal` 1 + `yxjxx` 1。
- `unknown` `+2`：`gys619:modules--startup`、`gys619:modules--unicom_remove_ads`（固定文件仅含 `#!error=404: Not Found` 错误标记，无有效规则）。
- `aggregate` `-24`：`1,205 - 22 - 2 = 1,181`（其中本批新增 20 条原作者/原生 Surge 仓 `aggregate/native-surge` 回链覆盖项）。
- `moduleOverrides` 总数：`81`（首批） + `44`（本批：22 `converted-hold` + 2 `unknown` + 20 `aggregate`） = **`125`**。
- 其它不变量：`55` 条 `converted-hold` 与 `catalog/aliases.json` 中 `17` 条活跃别名 **0 冲突**；Go 侧 `validateEvidenceURLs` 同步补充 `strconv.ParseUint(port, 10, 16)` 端口上限校验与 Python 对齐。

### 1.1 第二批 14 个目标源覆盖率（100% 逐项核验，共 `242` 条）

| `sourceId` | 模块数 | 核验后有效分布 | 新增 `moduleOverrides` 数 |
| --- | ---: | --- | ---: |
| `aioneas-surge` | 10 | `aggregate`: 10 | 0 |
| `androidcn` | 24 | `aggregate`: 22，`converted-hold`: 2 | 2（2 hold） |
| `anyehttp` | 17 | `aggregate`: 17 | 0 |
| `bunizao` | 15 | `aggregate`: 15 | 1（1 agg） |
| `deezertidal` | 17 | `aggregate`: 16，`converted-hold`: 1 | 7（1 hold + 6 agg） |
| `elnfnoosm` | 5 | `aggregate`: 5 | 0 |
| `gys619` | 19 | `aggregate`: 4，`converted-hold`: 13，`unknown`: 2 | 15（13 hold + 2 unk） |
| `ibl3nd` | 11 | `aggregate`: 11 | 0 |
| `mechencc` | 26 | `aggregate`: 22，`converted-hold`: 4 | 4（4 hold） |
| `mickeu` | 26 | `aggregate`: 25，`converted-hold`: 1 | 6（1 hold + 5 agg） |
| `ppproxy` | 20 | `aggregate`: 20 | 0 |
| `tickmao` | 2 | `aggregate`: 2 | 1（1 agg） |
| `ty7817` | 26 | `aggregate`: 26 | 0 |
| `yxjxx` | 24 | `aggregate`: 23，`converted-hold`: 1 | 8（1 hold + 7 agg） |
| **合计** | **242** | `aggregate`: **218**，`converted-hold`: **22**，`unknown`: **2** | **44**（22 hold + 2 unk + 20 agg） |

## 2. `converted-hold` 导出与本批新增清单（+22，累计 55 条）

可复现导出命令（单独传 `--export-converted-hold` 或指定 `--output /tmp/...` 不会覆盖冻结基线 `catalog/provenance-ledger.json`）：

```bash
python3 scripts/build_provenance_ledger.py --export-converted-hold /tmp/converted-hold.json --output /tmp/ledger.json
```

导出后 `converted-hold` 总计 **55 条**（首批 33 + 本批 22），与 17 条活跃别名 **0 冲突**。

| `moduleId` | `sourceId` | 原格式 | `riskTags` | 原格式证据链接（HTTPS） | 判定依据 |
| --- | --- | --- | --- | --- | --- |
| `androidcn:vvebo` | `androidcn` | Stash | `mitm,script` | [github.com/androidcn/userscripts/blob/1c87a234ba](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/VVebo.sgmodule#L8)、[github.com/suiyuran/stash/blob/main/override/fix](https://github.com/suiyuran/stash/blob/main/override/fix-vvebo.stoverride) | 引用 suiyuran/stash 脚本，上游仅提供 Stash override/fix-vvebo.stoverride，属 Stash 移植模块 |
| `androidcn:vvebo_gitlab` | `androidcn` | Stash | `mitm,script` | [github.com/androidcn/userscripts/blob/1c87a234ba](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/VVebo_gitlab.sgmodule#L8)、[github.com/suiyuran/stash/blob/main/override/fix](https://github.com/suiyuran/stash/blob/main/override/fix-vvebo.stoverride) | 同作者 suiyuran 的 fix-vvebo 脚本镜像至 GitLab，上游原件为 suiyuran/stash override/fix-vvebo.stoverride |
| `deezertidal:modules--cubox` | `deezertidal` | Quantumult X | `mitm,script,unlock` | [github.com/deezertidal/shadowrocket-rules/blob/0](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/cubox.sgmodule#L8)、[github.com/89996462/Quantumult-X/blob/main/ycdz/](https://github.com/89996462/Quantumult-X/blob/main/ycdz/cubox.js) | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 89996462） |
| `gys619:adblock--blockads` | `gys619` | Loon | `mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/adblock/blockAds.sgmodule#L3735)、[github.com/fmz200/wool_scripts/raw/main/Loon/plu](https://github.com/fmz200/wool_scripts/raw/main/Loon/plugin/blockAds.plugin) | 订阅记录明确标注 loon-plugin 转为 surge-module（上游 blockAds.plugin） |
| `gys619:modules--bilibili_remove_ads` | `gys619` | Loon | `mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Bilibili_remove_ads.sgmodule#L69)、[kelee.one/Tool/Loon/Lpx/Bilibili_remove_ads.lpx](https://kelee.one/Tool/Loon/Lpx/Bilibili_remove_ads.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules--block_httpdns` | `gys619` | Loon | `mitm` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Block_HTTPDNS.sgmodule#L179)、[kelee.one/Tool/Loon/Lpx/Block_HTTPDNS.lpx](https://kelee.one/Tool/Loon/Lpx/Block_HTTPDNS.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules--block_httpdns.sgmodule` | `gys619` | Loon | `mitm` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Block_HTTPDNS.sgmodule.sgmodule#L204)、[kelee.one/Tool/Loon/Lpx/Block_HTTPDNS.lpx](https://kelee.one/Tool/Loon/Lpx/Block_HTTPDNS.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules--dlm` | `gys619` | Quantumult X | `credential,mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/dlm.sgmodule#L15)、[gist.githubusercontent.com/Sliverkiss/6b4da0d367](https://gist.githubusercontent.com/Sliverkiss/6b4da0d367d13790a9fd1d928c82bdf8/raw/dlm.js) | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| `gys619:modules--quarkv2` | `gys619` | Quantumult X | `credential,mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/quarkV2.sgmodule#L18)、[gist.githubusercontent.com/Sliverkiss/1589f69e67](https://gist.githubusercontent.com/Sliverkiss/1589f69e675019b0b685a57a89de9ea5/raw/quarkV2.js) | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| `gys619:modules--remove_ads_by_keli` | `gys619` | Loon | `mitm` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Remove_ads_by_keli.sgmodule#L179)、[kelee.one/Tool/Loon/Lpx/Remove_ads_by_keli.lpx](https://kelee.one/Tool/Loon/Lpx/Remove_ads_by_keli.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules--remove_ads_by_keli.sgmodule` | `gys619` | Loon | `mitm` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Remove_ads_by_keli.sgmodule.sgmodule#L179)、[kelee.one/Tool/Loon/Lpx/Remove_ads_by_keli.lpx](https://kelee.one/Tool/Loon/Lpx/Remove_ads_by_keli.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules--startupads` | `gys619` | Quantumult X | `mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/StartUpAds.sgmodule#L1395)、[ddgksf2013.top/rewrite/StartUpAds.conf](https://ddgksf2013.top/rewrite/StartUpAds.conf) | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（附 Quantumult X User-Agent 头） |
| `gys619:modules--xiaomispeaker_remove_ads` | `gys619` | Loon | `mitm` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/XiaomiSpeaker_remove_ads.sgmodule#L23)、[kelee.one/Tool/Loon/Lpx/XiaomiSpeaker_remove_ads](https://kelee.one/Tool/Loon/Lpx/XiaomiSpeaker_remove_ads.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules--xiaomispeaker_remove_ads.sgmodule` | `gys619` | Loon | `mitm` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/XiaomiSpeaker_remove_ads.sgmodule.sgmodule#L23)、[kelee.one/Tool/Loon/Lpx/XiaomiSpeaker_remove_ads](https://kelee.one/Tool/Loon/Lpx/XiaomiSpeaker_remove_ads.lpx) | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| `gys619:modules-46bcca01` | `gys619` | Quantumult X | `credential,mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/%E5%A5%B6%E8%8C%B6%E5%A4%9A%E5%90%88%E4%B8%80%E7%AD%BE%E5%88%B0.sgmodule#L15)、[gist.githubusercontent.com/Sliverkiss/8b4f5487e0](https://gist.githubusercontent.com/Sliverkiss/8b4f5487e0f28786c7dec9c7484dcd5e/raw/teaMilk.js) | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| `gys619:modules-bd2066ed` | `gys619` | Quantumult X | `credential,mitm,script` | [github.com/gys619/surge-tools/blob/b1055f2f0d94d](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/%E8%9C%9C%E9%9B%AA%E5%86%B0%E5%9F%8E%E7%AD%BE%E5%88%B0.sgmodule#L13)、[gist.githubusercontent.com/Sliverkiss/865c82e42a](https://gist.githubusercontent.com/Sliverkiss/865c82e42a5730bb696f6700ebb94cee/raw/mxbc.js) | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| `mechencc:httpdns-.beta-221dec02` | `mechencc` | Loon | `mitm` | [github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/HTTPDNS%E6%8B%A6%E6%88%AA%E5%99%A8.beta.sgmodule#L7)、[github.com/luestr/ProxyResource/blob/main/README](https://github.com/luestr/ProxyResource/blob/main/README.md) | 模块含 #!loon_version=3.2.4(787)、#!desc 指向 Loon DNS 框架且 #!homepage 指向 luestr/ProxyResource，属 Loon 移植模块 |
| `mechencc:httpdns-a0b34b2e` | `mechencc` | Loon | `mitm` | [github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%8B%A6%E6%88%AAHTTPDNS.sgmodule#L2)、[github.com/luestr/ProxyResource/blob/main/README](https://github.com/luestr/ProxyResource/blob/main/README.md) | 模块 #!desc 明确指向 Loon DNS 框架且 #!author 指向 luestr/ProxyResource，属 Loon 移植模块 |
| `mechencc:m-a9ce8e3670` | `mechencc` | Loon | 无 | [github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%8D%B7%E5%81%9C%E8%BD%A6%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule#L6) | 模块含 #!loon_version=3.2.1(745) 及 Loon #!openUrl 指令，属 Loon 移植模块 |
| `mechencc:m-b5c8c04478` | `mechencc` | Quantumult X | `mitm,script` | [github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E8%85%BE%E8%AE%AF%E8%A7%86%E9%A2%91%E5%8E%BB%E5%B9%BF%E5%91%8A%E5%A2%9E%E5%BC%BA.sgmodule#L5)、[raw.githubusercontent.com/ZenmoFeiShi/Qx/refs/he](https://raw.githubusercontent.com/ZenmoFeiShi/Qx/refs/heads/main/TxvideoAD.snippet) | 文件头明确注明 Converted from ZenmoFeiShi/Qx TxvideoAD.snippet（Quantumult X 配置转换） |
| `mickeu:m-a7ed3961b3` | `mickeu` | Quantumult X | `cookie,credential,mitm,script` | [github.com/mickeu/surge/blob/c342c8043b3bf42c222](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E6%8B%BC%E5%A4%9A%E5%A4%9A%E6%89%93%E5%8D%A1.sgmodule#L5)、[github.com/ZenMoFeiShi/Qx/blob/main/pdddk.js](https://github.com/ZenMoFeiShi/Qx/blob/main/pdddk.js) | 模块 #!author 注明 QX 原版 / Surge 移植、第 15 行注明对应 QX 原版三条 rewrite，且上游 pdddk.js 含 [rewrite_local] 与 [task_local] |
| `yxjxx:invalid--notability` | `yxjxx` | Quantumult X | `mitm,script,unlock` | [github.com/yxjxx/Maintaining-Scripts/blob/ff9235](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/invalid/notability.sgmodule#L6)、[github.com/PoetryU/Scientist/blob/master/Scripts](https://github.com/PoetryU/Scientist/blob/master/Scripts/notabilityvip.js) | 经核验上游脚本头注明「圈X: [rewrite_local] Notability订阅解锁」，属 QX 移植模块 |

## 3. 原作者回链与 404 降级说明

### 3.1 原作者/原生 Surge 回链（20 条 `aggregate/native-surge`，未新增重复源）

| `moduleId` | 归源目标 | `license.spdx` | `riskTags` | 说明 |
| --- | --- | --- | --- | --- |
| `bunizao:surge--module--spotifyunlock` | `app2smile/rules` | `MIT` | `mitm,script,unlock` | 引用原作者 app2smile/rules（已收录直源 app2smile），保留副本归源不新增入口 |
| `deezertidal:modules--baiducloud` | `NobyDa/Script` | `GPL-3.0` | `mitm,script,unlock` | 引用原作者 NobyDa/Script Surge/JS/BaiduCloud.js（已收录直源 nobyda），保留副本归源不新增入口 |
| `deezertidal:modules--boxjs` | `chavyleung/scripts` | `GPL-3.0` | `cookie,script` | 引用原作者 chavyleung/scripts（已收录直源 chavyleung-scripts），无 [MITM] 段，保留副本归源不新增入口 |
| `deezertidal:modules--camscanner` | `NobyDa/Script` | `GPL-3.0` | `mitm,script,unlock` | 引用原作者 NobyDa/Script Surge/JS/CamScanner.js（已收录直源 nobyda），保留副本归源不新增入口 |
| `deezertidal:modules--kuwovip` | `NobyDa/Script` | `GPL-3.0` | `mitm,script,unlock` | 引用原作者 NobyDa/Script Surge/JS/Kuwo.js（已收录直源 nobyda），保留副本归源不新增入口 |
| `deezertidal:modules--substore` | `sub-store-org/Sub-Store` | `AGPL-3.0` | `mitm,script` | 引用历史路径 Peng-YM/Sub-Store（现已收录直源 sub-store：sub-store-org/Sub-Store），保留副本归源不新增入口 |
| `deezertidal:modules--youtubead` | `Maasea/sgmodule` | `Apache-2.0` | `mitm,script` | 引用原作者 Maasea/sgmodule（已收录直源 maasea），保留副本归源不新增入口 |
| `mickeu:dns` | `VirgilClyne/GetSomeFries` | `GPL-3.0` | 无 | 引用原作者 VirgilClyne/GetSomeFries（已收录直源 virgilclyne）精简版 DNS 模块，保留副本归源不新增入口 |
| `mickeu:m-045bb4ff12` | `xream/scripts` | `GPL-3.0` | `mitm,script` | 引用原作者 xream/scripts（已收录直源 xream-scripts），保留副本归源不新增入口 |
| `mickeu:m-0720a52bcf` | `xream/scripts` | `GPL-3.0` | `mitm,script` | 引用原作者 xream/scripts（已收录直源 xream-scripts），保留副本归源不新增入口 |
| `mickeu:spotify` | `Reukix/ukix` | `NONE` | `mitm,script,unlock` | 注明移植自 Reukix/ukix 并本地自托管；经核验 Reukix/ukix 为原生 Surge 仓库（含 Rule/、Script/、Surge.conf），非跨格式转换 |
| `mickeu:youtube.enhance` | `Maasea/sgmodule` | `Apache-2.0` | `mitm,script` | 引用原作者 Maasea/sgmodule（已收录直源 maasea）并加 tailnet 放行规则，保留副本归源不新增入口 |
| `tickmao:surge--module--substore` | `sub-store-org/Sub-Store` | `AGPL-3.0` | `mitm,script` | 引用原作者 sub-store-org/Sub-Store Releases（已收录直源 sub-store），保留副本归源不新增入口 |
| `yxjxx:backup--bilibili` | `app2smile/rules` | `MIT` | `mitm,script` | 引用原作者 app2smile/rules（已收录直源 app2smile），保留副本归源不新增入口 |
| `yxjxx:backup--iqiyi` | `NobyDa/Script` | `NONE` | `cookie,mitm,script` | 多上游混合：#!repo 指向 NobyDa/Script，脚本由 blackmatrix7/ios_rule_script 托管并含 Cookie 捕获 |
| `yxjxx:backup--jddailybonus` | `NobyDa/Script` | `NONE` | `cookie,mitm,script` | 多上游混合：#!repo 指向 NobyDa/Script，脚本由 blackmatrix7/ios_rule_script 托管并含 Cookie 捕获 |
| `yxjxx:boxswitcher` | `chavyleung/scripts` | `GPL-3.0` | `script` | 引用原作者 chavyleung/scripts（已收录直源 chavyleung-scripts），纯 cron 脚本无 [MITM]，保留副本归源不新增入口 |
| `yxjxx:flyert` | `chavyleung/scripts` | `GPL-3.0` | `cookie,mitm,script` | 引用原作者 chavyleung/scripts flyertea Cookie 捕获与签到脚本（已收录直源 chavyleung-scripts），保留副本归源不新增入口 |
| `yxjxx:getcookies` | `NobyDa/Script` | `GPL-3.0` | `cookie,mitm,script` | 引用原作者 NobyDa/Script iQIYI Cookie 捕获（已收录直源 nobyda），保留副本归源不新增入口 |
| `yxjxx:iqiyi` | `NobyDa/Script` | `GPL-3.0` | `script` | 引用原作者 NobyDa/Script iQIYI 定时签到脚本（已收录直源 nobyda），无 [MITM]，保留副本归源不新增入口 |

### 3.2 404 空配置降级（2 条 `unknown`，未作下线处理）

| `moduleId` | `sourceId` | 固定提交证据（仅限仓库内文件） | 说明 |
| --- | --- | --- | --- |
| `gys619:modules--startup` | `gys619` | [固定提交文件](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/StartUp.sgmodule#L7) | Quantumult X 转换请求返回 404，固定文件仅含 #!error=404: Not Found 错误标记，原始配置不可核验；保守降至 unknown，未作下线处理 |
| `gys619:modules--unicom_remove_ads` | `gys619` | [固定提交文件](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Unicom_remove_ads.sgmodule#L7) | Loon 转换请求返回 404，固定文件仅含 #!error=404: Not Found 错误标记，原始配置不可核验；保守降至 unknown，未作下线处理 |

## 4. 保守留置与未标记为 `converted-hold` 的说明

以下条目在本批中**不标记为 `converted-hold`**，避免误伤活跃别名或仅凭仓名/不可达链接误判：

1. **`elnfnoosm:surge--module--nobyda`（别名组待协调）**：固定文件第 2–3 行明确注明改写自 `NobyDa/Script/master/QuantumultX/Js.conf`，但该 ID 在 `catalog/aliases.json` 中为活跃别名 `oldId`，指向规范 ID `limbopro-adblock:nobyda`（并与 `limbopro-adblock:surge--rewrite--nobyda` 共用同一 blob）。为避免触发 `converted-hold` 与活跃别名相交阻断，暂保留 `aggregate`，待单独协调三 ID 的别名与出处处置。
2. **`mickeu:spotify`（原生 Surge 源）**：说明文字含「移植自 Reukix/ukix」，经核验 `Reukix/ukix` 为原生 Surge 仓库（含 `Rule/`、`Script/`、`Surge.conf`），非跨格式转换，标为 `aggregate/native-surge` 并回链该仓。
3. **仅署「可莉」但缺 `#!loon_version` / Loon 专属说明**：`mechencc:m-2e26953fd0`、`mechencc:m-4fe87b9a1b`、`mechencc:m-b78775a884` 仅在作者字段引用 `luestr/ProxyResource`，当前公开仓 `Tool/Loon/` 已无 `.plugin`/`.lpx` 原件，按首批准则保守留置 `aggregate`。
4. **多端兼容 / Surge 脚本头 Gist**：`androidcn:dml`、`androidcn:mxbc`、`androidcn:naixue`、`androidcn:xxyx` 引用的 Sliverkiss Gist 均声明多端兼容或内含 Surge `[Script]` 头，按首批 §4 准则保守留置 `aggregate`。
5. **上游链接 404（不可读取原格式证据）**：`deezertidal:modules--kuwo-unlock`（`nameking77/Qx` 返回 404）、`anyehttp:task--xpnc-surge`（`yang7758258/ohhh154` 返回 404）保留 `aggregate`。
6. **不凭仓名/工具本身推断**：`anyehttp/quantumult-x` 与 `deezertidal/shadowrocket-rules` 不凭仓名推断转换；`bunizao:surge--module--qx-surge` 为转换工具自身；`mickeu:m-d4567996fc` 脚本头明确引用 `githubdulong/Script/master/jd_price.js`（与首批 §4 口径一致）；`tickmao:surge--module--boxjs` 为活跃别名旧 ID（与 `chavyleung-scripts` BoxJs 同 blob）。
7. **7 条 `kelee.one` 原链返回 403**：`gys619` 指向 `kelee.one/Tool/Loon/Lpx/*.lpx` 的 7 条记录本次抓取返回 HTTP 403，判定依据为固定提交内明确的 Script-Hub `type=loon-plugin&target=surge-module` 参数及 `#!loon_version`，未声称已读取 `.lpx` 正文。

## 5. 全部 242 条固定提交逐条核验表

表内 `blob` 使用前 12 位，复核时请比较分片中的完整值。全部 242 条均已按 Git blob 格式核对 SHA-1。

| 模块 ID | blob | 判定 | 依据 |
| --- | --- | --- | --- |
| [`aioneas-surge:module--adguard.mobile-ads`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/adguard.mobile-ads.sgmodule) | `ea7702e9c04b` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--amap.ddgksf2013.full-copy`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/amap.ddgksf2013.full-copy.sgmodule) | `4ad83e948714` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--easylist`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/easylist.sgmodule) | `d1d990621540` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--easyprivacy`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/easyprivacy.sgmodule) | `44f645d5ddf2` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--kanlixiang.app`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/kanlixiang.app.sgmodule) | `9702adc73ea8` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--news.redirect.aioneas`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/news.redirect.aioneas.sgmodule) | `a82aa35ee66f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--news.redirect.caixin`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/news.redirect.caixin.sgmodule) | `9801815555f1` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--qqzone.adblock.aioneas`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/qqzone.adblock.aioneas.sgmodule) | `956ff44e3a49` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--ublock.filters`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/ublock.filters.sgmodule) | `10c207b78af1` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`aioneas-surge:module--youtube.aioneas.hide-shorts`](https://github.com/Aioneas/Surge/blob/667b57bb8c41e14e10c0ee37f5d38c54e9c1c2e1/Module/youtube.aioneas.hide-shorts.sgmodule) | `52f77033b2b8` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:ccblife`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/CCBLife.sgmodule) | `abed4cad8a8e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:chatgpt`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/ChatGPT.sgmodule) | `d524cc59c646` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:cloud189_cookie`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/Cloud189_Cookie.sgmodule) | `2a12faf78491` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:dml`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/dml.sgmodule) | `bf442fad0992` | aggregate | 上游 Sliverkiss Gist 声明多端兼容或含 Surge [Script] 头，保守留置 |
| [`androidcn:github429`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/Github429.sgmodule) | `c775075b280e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:goofish`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/goofish.sgmodule) | `a43145e1672a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:hifini`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/hifini.sgmodule) | `03c2afc43ec7` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:hlbdy`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/hlbdy.sgmodule) | `2f4cd4d836a0` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:jdsearch`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/jdSearch.sgmodule) | `cfce9f983e8f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:jparking`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/jparking.sgmodule) | `64174738e27b` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:mxbc`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/mxbc.sgmodule) | `d76086ad55b6` | aggregate | 上游 Sliverkiss Gist 声明多端兼容或含 Surge [Script] 头，保守留置 |
| [`androidcn:naixue`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/naixue.sgmodule) | `cdc37a560a1d` | aggregate | 上游 Sliverkiss Gist 声明多端兼容或含 Surge [Script] 头，保守留置 |
| [`androidcn:reddit`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/reddit.sgmodule) | `dd1f8e327831` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:samsclub`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/samsclub.sgmodule) | `79284e6d4ddd` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:tbsearch`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/tbSearch.sgmodule) | `c4c2599435fd` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:tonghuashun`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/tonghuashun.sgmodule) | `a13c914b5281` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:tuhu`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/tuhu.sgmodule) | `e71c74622483` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:vif`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/VIF.sgmodule) | `6321cfc59f54` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:vvebo`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/VVebo.sgmodule#L8) | `d876f8695e17` | converted-hold | 引用 suiyuran/stash 脚本，上游仅提供 Stash override/fix-vvebo.stoverride，属 Stash 移植模块 |
| [`androidcn:vvebo_gitlab`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/VVebo_gitlab.sgmodule#L8) | `07f6cd6de494` | converted-hold | 同作者 suiyuran 的 fix-vvebo 脚本镜像至 GitLab，上游原件为 suiyuran/stash override/fix-vvebo.stoverride |
| [`androidcn:wanda`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/Wanda.sgmodule) | `a62db3566679` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:wechatantiad`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/WeChatAntiAD.sgmodule) | `ef75be898a6c` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:wechatpay`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/WeChatPay.sgmodule) | `347fc273e0ea` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`androidcn:xxyx`](https://github.com/androidcn/userscripts/blob/1c87a234bac818a73635e56358861d0f5d607eee/xxyx.sgmodule) | `1aec8f1603bc` | aggregate | 上游 Sliverkiss Gist 声明多端兼容或含 Surge [Script] 头，保守留置 |
| [`anyehttp:beta--ghs-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/beta/ghs-surge.sgmodule) | `ff65322d905f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:crack-script--blued`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/Crack-Script/blued.sgmodule) | `ff0a490a02cc` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:crack-script--filmix`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/Crack-Script/Filmix.sgmodule) | `19dc39192862` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:crack-script--vidhub-user-agent`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/Crack-Script/vidhub-user-agent.sgmodule) | `85c0d9103a51` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:h5--ipatool`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/h5/ipatool.sgmodule) | `f1c225332e06` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:headers--wyy-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/headers/wyy-surge.sgmodule) | `cc09f5f8c04f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--10010-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/10010-surge.sgmodule) | `1af14b52635a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--appstore`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/AppStore.sgmodule) | `35e7b572ed4f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--asai-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/asai-surge.sgmodule) | `2dccf29fbc30` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--hlyl-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/hlyl-surge.sgmodule) | `2c2a340df2d5` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--lccd-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/lccd-surge.sgmodule) | `bff6d812388a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--oly-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/oly-surge.sgmodule) | `4074cdd76bfb` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--steampy-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/Steampy-surge.sgmodule) | `ec838dbe5318` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--v2ex-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/v2ex-surge.sgmodule) | `9a0048c7d05b` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--wgttd-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/wgttd-surge.sgmodule) | `2e5104e36acb` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`anyehttp:task--xpnc-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/xpnc-surge.sgmodule) | `9ab7d9fb1e17` | aggregate | 上游脚本链接返回 404，保守留置 aggregate |
| [`anyehttp:task--ziwi-surge`](https://github.com/anyehttp/quantumult-x/blob/5bf08fcef6bd1232202f79a8686a8404a54f5350/task/ziwi-surge.sgmodule) | `68df0c7757a2` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--all-in-one`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/All-in-One.sgmodule) | `b53dd49e627e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--all-in-one-2.x`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/All-in-One-2.x.sgmodule) | `692cc3ea2182` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--amap`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/amap.sgmodule) | `52db02e14770` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--caiyunweather`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/CaiYunWeather.sgmodule) | `8889e7b33af2` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--dns_unbreak`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/DNS_Unbreak.sgmodule) | `a0ff6ec79109` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--funscript`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/FunScript.sgmodule) | `7a5e92519477` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--gitproxy`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/gitproxy.sgmodule) | `4ecbb9dd8c4d` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--qx-surge`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/QX-Surge.sgmodule) | `5c30d7adefbc` | aggregate | 转换工具自身，非跨格式移植模块 |
| [`bunizao:surge--module--reddit`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/reddit.sgmodule) | `c943c60a6700` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--rewriteplus`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/RewritePLUS.sgmodule) | `7e7cd5df3760` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--spotifyunlock`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/SpotifyUnlock.sgmodule) | `98dc8b1dbd4b` | aggregate | 引用原作者 app2smile/rules（已收录直源 app2smile），保留副本归源不新增入口 |
| [`bunizao:surge--module--surgepro`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/SurgePro.sgmodule) | `5dac848463e6` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--t-mobile`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/T-Mobile.sgmodule) | `e43d047f5c3f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--module--tiktok-unlocktw`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/module/Tiktok-UnlockTW.sgmodule) | `301830a1e806` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`bunizao:surge--panel--allpanel`](https://github.com/bunizao/TutuBetterRules/blob/27c42838e1683d9e3eb129ad81d3eb42032dcdb6/Surge/panel/AllPanel.sgmodule) | `beb4e58ede44` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--baiducloud`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/baiducloud.sgmodule) | `a7a8bf762a42` | aggregate | 引用原作者 NobyDa/Script Surge/JS/BaiduCloud.js（已收录直源 nobyda），保留副本归源不新增入口 |
| [`deezertidal:modules--boxjs`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/boxjs.sgmodule) | `29ebfc2f9195` | aggregate | 引用原作者 chavyleung/scripts（已收录直源 chavyleung-scripts），无 [MITM] 段，保留副本归源不新增入口 |
| [`deezertidal:modules--camscanner`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/camscanner.sgmodule) | `bba69cdc1e0d` | aggregate | 引用原作者 NobyDa/Script Surge/JS/CamScanner.js（已收录直源 nobyda），保留副本归源不新增入口 |
| [`deezertidal:modules--cubox`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/cubox.sgmodule#L8) | `7b1c0862bb7d` | converted-hold | 经核验上游脚本头含 Quantumult X [rewrite_local] 格式声明，属 QX 移植模块（原作者 89996462） |
| [`deezertidal:modules--douban`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/douban.sgmodule) | `56ff01a5d78a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--emby`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/emby.sgmodule) | `05931a75e4fc` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--historyprice`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/HistoryPrice.sgmodule) | `92d638179302` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--kuwo-unlock`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/kuwo-unlock.sgmodule) | `124bca7a3d19` | aggregate | 上游脚本链接返回 404，保守留置 aggregate |
| [`deezertidal:modules--kuwovip`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/kuwovip.sgmodule) | `5c33c1789017` | aggregate | 引用原作者 NobyDa/Script Surge/JS/Kuwo.js（已收录直源 nobyda），保留副本归源不新增入口 |
| [`deezertidal:modules--netflix_rating`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/netflix_rating.sgmodule) | `644942099a16` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--qsearch`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/Qsearch.sgmodule) | `080b65ef7a83` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--substore`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/substore.sgmodule) | `4a44e483cb1f` | aggregate | 引用历史路径 Peng-YM/Sub-Store（现已收录直源 sub-store：sub-store-org/Sub-Store），保留副本归源不新增入口 |
| [`deezertidal:modules--weiboblock`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/WeiboBlock.sgmodule) | `0b97a4e4b677` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--wps`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/wps.sgmodule) | `49309c9fcecf` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--youtubead`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/YouTubeAd.sgmodule) | `86b485e76271` | aggregate | 引用原作者 Maasea/sgmodule（已收录直源 maasea），保留副本归源不新增入口 |
| [`deezertidal:modules--zhihublock`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/ZhihuBlock.sgmodule) | `8f0dcf47ea91` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`deezertidal:modules--zhihuopt`](https://github.com/deezertidal/shadowrocket-rules/blob/0c1becce3883872d47550388823cda746795c38c/modules/ZhihuOpt.sgmodule) | `2de8a0710238` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`elnfnoosm:surge--module--adblock4limbo`](https://github.com/elnfnoosm/iOS_network/blob/f384495c337c7936fcde06355cd2e896f79e73d0/Surge/Module/Adblock4limbo.sgmodule) | `e58e6f7a70f9` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`elnfnoosm:surge--module--google`](https://github.com/elnfnoosm/iOS_network/blob/f384495c337c7936fcde06355cd2e896f79e73d0/Surge/Module/Google.sgmodule) | `a467bdf139fc` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`elnfnoosm:surge--module--nobyda`](https://github.com/elnfnoosm/iOS_network/blob/f384495c337c7936fcde06355cd2e896f79e73d0/Surge/Module/NobyDa.sgmodule) | `0afa0dfbbdcd` | aggregate | 注明改写自 QX Js.conf，但属活跃别名旧 ID，待三 ID 协调处置 |
| [`elnfnoosm:surge--module--script-hub.surge`](https://github.com/elnfnoosm/iOS_network/blob/f384495c337c7936fcde06355cd2e896f79e73d0/Surge/Module/script-hub.surge.sgmodule) | `21a5073500f0` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`elnfnoosm:surge--module--youtubeads`](https://github.com/elnfnoosm/iOS_network/blob/f384495c337c7936fcde06355cd2e896f79e73d0/Surge/Module/YouTubeAds.sgmodule) | `4e3760ba91d6` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`gys619:adblock--blockads`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/adblock/blockAds.sgmodule#L3735) | `1859a8dc5cba` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（上游 blockAds.plugin） |
| [`gys619:modules--advertising_mitm`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/advertising_mitm.sgmodule) | `ab29316d1a2b` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`gys619:modules--appremoveads`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/AppRemoveAds.sgmodule) | `910933256c0e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`gys619:modules--bilibili_remove_ads`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Bilibili_remove_ads.sgmodule#L69) | `ffb37b456e77` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules--black-http-dns`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/black-http-dns.sgmodule) | `d2ebaf2a6b01` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`gys619:modules--block_httpdns`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Block_HTTPDNS.sgmodule#L179) | `ca146030fd69` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules--block_httpdns.sgmodule`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Block_HTTPDNS.sgmodule.sgmodule#L204) | `3dae637b959c` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules--dlm`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/dlm.sgmodule#L15) | `e67db86fe25e` | converted-hold | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| [`gys619:modules--generalsettings`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/generalSettings.sgmodule) | `837dd5e2078f` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`gys619:modules--quarkv2`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/quarkV2.sgmodule#L18) | `5bda0b5a694a` | converted-hold | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| [`gys619:modules--remove_ads_by_keli`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Remove_ads_by_keli.sgmodule#L179) | `2bc4d3290d3b` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules--remove_ads_by_keli.sgmodule`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Remove_ads_by_keli.sgmodule.sgmodule#L179) | `b0b174eabecf` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules--startup`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/StartUp.sgmodule#L7) | `442bcf789652` | unknown | Quantumult X 转换请求返回 404，固定文件仅含 #!error=404: Not Found 错误标记，原始配置不可核验；保守降至 unknown，未作下线处理 |
| [`gys619:modules--startupads`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/StartUpAds.sgmodule#L1395) | `905f781e137b` | converted-hold | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（附 Quantumult X User-Agent 头） |
| [`gys619:modules--unicom_remove_ads`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/Unicom_remove_ads.sgmodule#L7) | `5da79112124b` | unknown | Loon 转换请求返回 404，固定文件仅含 #!error=404: Not Found 错误标记，原始配置不可核验；保守降至 unknown，未作下线处理 |
| [`gys619:modules--xiaomispeaker_remove_ads`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/XiaomiSpeaker_remove_ads.sgmodule#L23) | `afc5dc2d5435` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules--xiaomispeaker_remove_ads.sgmodule`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/XiaomiSpeaker_remove_ads.sgmodule.sgmodule#L23) | `464419695fea` | converted-hold | 订阅记录明确标注 loon-plugin 转为 surge-module（原链返回 403，以固定提交订阅参数与 #!loon_version 为据） |
| [`gys619:modules-46bcca01`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/%E5%A5%B6%E8%8C%B6%E5%A4%9A%E5%90%88%E4%B8%80%E7%AD%BE%E5%88%B0.sgmodule#L15) | `3da100b14ed1` | converted-hold | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| [`gys619:modules-bd2066ed`](https://github.com/gys619/surge-tools/blob/b1055f2f0d94d0b4bfc02b68d7f273ad9721ea24/modules/%E8%9C%9C%E9%9B%AA%E5%86%B0%E5%9F%8E%E7%AD%BE%E5%88%B0.sgmodule#L13) | `6d913c14ee5c` | converted-hold | Script-Hub 订阅记录明确标注 qx-rewrite 转为 surge-module（获取 token 凭证） |
| [`ibl3nd:airport_widget`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/airport_widget.sgmodule) | `6c6c96397c6c` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:chatgpt`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/ChatGPT.sgmodule) | `057efefe69cf` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:crypto`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/crypto.sgmodule) | `6610be9fde48` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:holiday_countdown`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/Holiday_Countdown.sgmodule) | `054bad85d933` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:itunes`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/iTunes.sgmodule) | `7a8629c7a938` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:netinfo`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/netinfo.sgmodule) | `d5b3aae588f3` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:netspeed`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/NetSpeed.sgmodule) | `8938cd715619` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:oil-price`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/Oil-Price.sgmodule) | `810dda05bf39` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:subscription-info`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/subscription-info.sgmodule) | `b4f675cc41bc` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:today_almanac`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/today_almanac.sgmodule) | `0b013992459e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ibl3nd:weather`](https://github.com/IBL3ND/module/blob/27e394271c0a4b8f3c34f44fa81677227a9555c0/weather.sgmodule) | `884001ebee3e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:ad-block-8036de46`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/Ad%20block%20%E5%90%88%E9%9B%86.sgmodule) | `9c6f37503721` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:bilibili-99b77fb9`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/Bilibili%20%E6%88%91%E7%9A%84%E9%A1%B5%E9%9D%A2%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `da02472779aa` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:github-429-rewrite-9882aa12`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/GitHub%20429%20Rewrite.sgmodule) | `28cc0842a917` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:google-300d1442`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/Google%E9%87%8D%E5%AE%9A%E5%90%91.sgmodule) | `7319355775ff` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:httpdns-.beta-221dec02`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/HTTPDNS%E6%8B%A6%E6%88%AA%E5%99%A8.beta.sgmodule#L7) | `74375832e64c` | converted-hold | 模块含 #!loon_version=3.2.4(787)、#!desc 指向 Loon DNS 框架且 #!homepage 指向 luestr/ProxyResource，属 Loon 移植模块 |
| [`mechencc:httpdns-a0b34b2e`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%8B%A6%E6%88%AAHTTPDNS.sgmodule#L2) | `c25d2a5ebdb7` | converted-hold | 模块 #!desc 明确指向 Loon DNS 框架且 #!author 指向 luestr/ProxyResource，属 Loon 移植模块 |
| [`mechencc:kelee-one-1c25bbf5`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/Kelee%20one.sgmodule) | `76a6662ca973` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-2e26953fd0`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E5%93%94%E5%93%A9%E5%93%94%E5%93%A9%E6%BC%AB%E7%94%BB%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `69e585369d82` | aggregate | 仅署可莉且无 #!loon_version 或公开 .plugin/.lpx 原件，保守留置 |
| [`mechencc:m-3c41239ece`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E9%BA%A6%E5%BD%93%E5%8A%B3%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `4695eb384339` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-4fe87b9a1b`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%BB%B4%E6%BB%B4%E5%87%BA%E8%A1%8C%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `64fe58752157` | aggregate | 仅署可莉且无 #!loon_version 或公开 .plugin/.lpx 原件，保守留置 |
| [`mechencc:m-5157a786a9`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E5%BE%AE%E4%BF%A1%E4%BC%98%E5%8C%96.sgmodule) | `e40ccd7e89ee` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-52e92a6735`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E7%99%BE%E5%BA%A6%E8%B4%B4%E5%90%A7%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `92daee724e81` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-5b211a1fd6`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E8%99%8E%E6%89%91%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `8cd99450f6cf` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-630e3b292d`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E5%B9%BF%E5%91%8A%E8%BF%87%E6%BB%A4%E6%95%B4%E7%90%86.sgmodule) | `4bc59c8f4c23` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-75c1484307`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E5%A4%A7%E4%BC%97%E7%82%B9%E8%AF%84%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `38b89e967c5c` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-820ca53f3f`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E8%82%AF%E5%BE%B7%E5%9F%BA%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `1dc0c79ff3da` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-8428c7dbf0`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E8%85%BE%E8%AE%AF%E8%A7%86%E9%A2%91%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `0445a7a2fcd4` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-91088cc651`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E7%9F%A5%E4%B9%8E%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `5c47541f7250` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-a9ce8e3670`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%8D%B7%E5%81%9C%E8%BD%A6%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule#L6) | `58e288de0089` | converted-hold | 模块含 #!loon_version=3.2.1(745) 及 Loon #!openUrl 指令，属 Loon 移植模块 |
| [`mechencc:m-b1e5b4a56c`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%B7%98%E5%AE%9D%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `ad917c980d29` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-b59f9b51f8`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E5%96%9C%E9%A9%AC%E6%8B%89%E9%9B%85%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `7d268ce344aa` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:m-b5c8c04478`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E8%85%BE%E8%AE%AF%E8%A7%86%E9%A2%91%E5%8E%BB%E5%B9%BF%E5%91%8A%E5%A2%9E%E5%BC%BA.sgmodule#L5) | `7f6036c98934` | converted-hold | 文件头明确注明 Converted from ZenmoFeiShi/Qx TxvideoAD.snippet（Quantumult X 配置转换） |
| [`mechencc:m-b78775a884`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E6%8A%96%E9%9F%B3%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `7ec3aa25e0b7` | aggregate | 仅署可莉且无 #!loon_version 或公开 .plugin/.lpx 原件，保守留置 |
| [`mechencc:m-faf6cc5a4a`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/%E7%BE%8E%E5%9B%A2%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `7a6f7d8246de` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:missav-c213d987`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/missav%E5%8E%BB%E5%B9%BF%E5%91%8A.sgmodule) | `aecadff156b5` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mechencc:testflight-a350a0de`](https://github.com/MeChenCC/Surge-sgmodule/blob/ac1243ee009d8d26fb0c5de5956a25e3ff7901fa/TestFlight%20%E8%A7%A3%E9%94%81.sgmodule) | `48cbb5b79f48` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:dns`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/DNS.sgmodule) | `ac717ff01ee3` | aggregate | 引用原作者 VirgilClyne/GetSomeFries（已收录直源 virgilclyne）精简版 DNS 模块，保留副本归源不新增入口 |
| [`mickeu:hide-vpn-icon`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/Hide-VPN-Icon.sgmodule) | `f8b48392ca9e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:ip-quality`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/IP-Quality.sgmodule) | `2713394148e4` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:kill-active-mcp-v10`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/kill-active-mcp-v10.sgmodule) | `8ca15b9cb923` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:localdeviceloopback`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/LocalDeviceLoopback.sgmodule) | `551ff1ee0d8e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:m-045bb4ff12`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E6%89%93%E6%96%AD%E8%AF%B7%E6%B1%82.sgmodule) | `f69bcd333fc0` | aggregate | 引用原作者 xream/scripts（已收录直源 xream-scripts），保留副本归源不新增入口 |
| [`mickeu:m-0720a52bcf`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E7%BD%91%E7%BB%9C%E4%BF%A1%E6%81%AF%E5%85%A8%E5%BC%80.sgmodule) | `d1c3e52d1913` | aggregate | 引用原作者 xream/scripts（已收录直源 xream-scripts），保留副本归源不新增入口 |
| [`mickeu:m-28f5022737`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E5%AE%9E%E6%97%B6%E6%B2%B9%E4%BB%B7.sgmodule) | `db7e9fd94d95` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:m-8f124472fe`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E8%AF%81%E4%B9%A6%E5%B1%8F%E8%94%BD.sgmodule) | `a744fa490825` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:m-9704c56072`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E6%9C%BA%E5%9C%BA%E6%B5%81%E9%87%8F%E4%BF%A1%E6%81%AF%E9%9D%A2%E6%9D%BF.sgmodule) | `10fbe6354c9a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:m-a7ed3961b3`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E6%8B%BC%E5%A4%9A%E5%A4%9A%E6%89%93%E5%8D%A1.sgmodule#L5) | `3626ab8e411a` | converted-hold | 模块 #!author 注明 QX 原版 / Surge 移植、第 15 行注明对应 QX 原版三条 rewrite，且上游 pdddk.js 含 [rewrite_local] 与 [task_local] |
| [`mickeu:m-cd688f2aea`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E8%8A%82%E5%81%87%E6%97%A5%E4%BF%A1%E6%81%AF.sgmodule) | `8c88138b3bb0` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:m-d4567996fc`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/%E4%BA%AC%E4%B8%9C%E6%AF%94%E4%BB%B7.sgmodule) | `70debaa45ffc` | aggregate | 脚本头引用 githubdulong/Script/master/jd_price.js（与首批 §4 口径一致） |
| [`mickeu:memorytraffic`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/MemoryTraffic.sgmodule) | `d47de02b3868` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:memorytraffic-nx`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/MemoryTraffic-nx.sgmodule) | `e8eb75c0a092` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:miniwatts-realbattery`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/MiniWatts-RealBattery.sgmodule) | `9ed0aaa16bb7` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:mtproto_proxy`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/MTProto_Proxy.sgmodule) | `60e4c2b61e44` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:pingme-838adf3e`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/PingMe%E6%95%B4%E5%90%88.sgmodule) | `ce3ebfdfbd0b` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:reloc_antisnapback`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/Reloc_AntiSnapback.sgmodule) | `be475088eeb9` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:scripts--autoreconnect--auto-reconnect`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/Scripts/AutoReconnect/auto-reconnect.sgmodule) | `f9d66e0a244d` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:spotify`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/Spotify.sgmodule) | `ea6cad6d0405` | aggregate | 注明移植自 Reukix/ukix 并本地自托管；经核验 Reukix/ukix 为原生 Surge 仓库（含 Rule/、Script/、Surge.conf），非跨格式转换 |
| [`mickeu:surgemonitor`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/SurgeMonitor.sgmodule) | `66c8c2b865f2` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:tg-306fe0b9`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/TG%E9%93%BE%E6%8E%A5%E9%87%8D%E5%AE%9A%E5%90%91.sgmodule) | `b5629f008a42` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:tieba`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/TieBa.sgmodule) | `187177b86727` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:unicom_panel`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/Unicom_Panel.sgmodule) | `63a6b209b347` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`mickeu:youtube.enhance`](https://github.com/mickeu/surge/blob/c342c8043b3bf42c222fbf023e7ef3f73bba3233/YouTube.Enhance.sgmodule) | `e0a94ddddea7` | aggregate | 引用原作者 Maasea/sgmodule（已收录直源 maasea）并加 tailnet 放行规则，保留副本归源不新增入口 |
| [`ppproxy:module--302`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/302.sgmodule) | `6dd4bb71bd18` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--allai`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/AllAI.sgmodule) | `189fafd48812` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--bilibili`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/Bilibili.sgmodule) | `2b4b287e2779` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--block_quic`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/Block_QUIC.sgmodule) | `d86ade468fe8` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--imcaht`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/imCaht.sgmodule) | `8e62310092eb` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--jdhprice`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/JDHprice.sgmodule) | `f8b6d89c524c` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--openai`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/openai.sgmodule) | `fe32019fe817` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--pop`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/pop.sgmodule) | `3fc239e2f389` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--private`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/private.sgmodule) | `a93cb8833d22` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--qinlin`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/Qinlin.sgmodule) | `324f46a82834` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--reddit`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/reddit.sgmodule) | `b026c91aff61` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--skipcheck`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/SkipCheck.sgmodule) | `b331bb8a3ee7` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--smzdm`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/smzdm.sgmodule) | `ed273e079c3e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--spotify`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/Spotify.sgmodule) | `97c7789cfcea` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--stripe`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/stripe.sgmodule) | `6897af9aca43` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--tiktok-kr`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/TikTok-KR.sgmodule) | `3c8bf6fa8fa0` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--ua4edge`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/UA4Edge.sgmodule) | `123741c2aae5` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--urlrewrite4ad`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/URLRewrite4Ad.sgmodule) | `886dfd242bec` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--wechat`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/WeChat.sgmodule) | `4a7f9599d568` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ppproxy:module--youtube`](https://github.com/ppproxy/4surge/blob/0bbfce1f27768cb6bc22d0e04cbaf0eb3c7e5f46/Module/YouTube.sgmodule) | `6a193fbf3c0e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`tickmao:surge--module--boxjs`](https://github.com/tickmao/Rules/blob/b49b80e6107d406b9005a3d1e80ed0b4b8a790d0/Surge/Module/BoxJs.sgmodule) | `b4d0c6c98165` | aggregate | 活跃别名旧 ID，与 chavyleung BoxJs 规范项同 blob |
| [`tickmao:surge--module--substore`](https://github.com/tickmao/Rules/blob/b49b80e6107d406b9005a3d1e80ed0b4b8a790d0/Surge/Module/SubStore.sgmodule) | `f427ff64e7a8` | aggregate | 引用原作者 sub-store-org/Sub-Store Releases（已收录直源 sub-store），保留副本归源不新增入口 |
| [`ty7817:_-69eb2720`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E6%B5%81%E5%AA%92%E4%BD%93%E6%99%BA%E8%83%BD%E9%80%89%E7%82%B9_%E4%BC%98%E5%8C%96%E7%89%88.sgmodule) | `2a84362d3399` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:app-_-d00d8102`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E5%9B%BD%E5%86%85App%E5%8E%BB%E5%B9%BF%E5%91%8A%E7%BB%BC%E5%90%88%E5%8C%85_%E5%A2%9E%E5%BC%BA%E7%89%88.sgmodule) | `e6c39078e037` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:app-_-dbd0b117`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E5%9B%BD%E5%86%85App%E5%8E%BB%E5%B9%BF%E5%91%8A%E7%BB%BC%E5%90%88%E5%8C%85_%E7%A8%B3%E5%AE%9A%E7%89%88.sgmodule) | `276ecba2fddf` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:jkbd-noads`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/jkbd-noads.sgmodule) | `5d304317045a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:m-1b09ee1e6d`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E6%B5%81%E9%87%8F%E7%BB%9F%E8%AE%A1%E9%9D%A2%E6%9D%BF.sgmodule) | `d6e48085eb34` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:m-212ae4cd88`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E8%8A%82%E7%82%B9%E6%B5%8B%E9%80%9F%E6%8E%A8%E8%8D%90.sgmodule) | `500d09780dd0` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:m-7f4de5c353`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E5%9C%B0%E5%8C%BA%E8%8A%82%E7%82%B9%E7%BB%BC%E5%90%88%E6%8E%92%E5%90%8D.sgmodule) | `6b567ec8df0a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:m-ae755edf9e`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E9%9D%A2%E6%9D%BF%E8%84%9A%E6%9C%AC%E4%BF%AE%E5%A4%8D%E5%90%88%E9%9B%86.sgmodule) | `be0c792dd603` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:panel-v3`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/panel-v3.sgmodule) | `71939dbe058e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:pro-593a8569`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E5%85%A8%E5%B1%80%E9%80%9F%E5%BA%A6%E4%BC%98%E5%8C%96Pro.sgmodule) | `8885e6afc1ed` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:pro-8a18d107`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E7%BD%91%E7%BB%9C%E9%80%9F%E5%BA%A6%E4%BC%98%E5%8C%96Pro.sgmodule) | `d7b68476ef83` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:surge-b6098666`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Surge%E8%87%AA%E5%8A%A8%E6%B5%8B%E9%80%9F%E6%89%8B%E5%8A%A8%E5%88%87%E6%8D%A2%E4%BC%98%E5%8C%96.sgmodule) | `d99166850f65` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-6a133b60`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA.sgmodule) | `f530510fabae` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-_-334f553d`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA_%E8%87%AA%E5%8A%A8%E4%BC%98%E5%8C%96%E7%89%88.sgmodule) | `a24d744fdae5` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-_-6118e964`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA_%E7%A8%B3%E5%AE%9A%E7%89%88.sgmodule) | `6e6acc8952f0` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-_-ac97e866`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA_%E5%AA%92%E4%BD%93%E5%8A%A0%E9%80%9F%E7%89%88.sgmodule) | `d133b456b075` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-_-cfd5a951`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA_%E7%BA%AF%E5%87%80%E7%A8%B3%E5%AE%9A%E7%89%88.sgmodule) | `fc3c7dd1b765` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-_-db1f0606`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA_%E9%80%82%E9%85%8D%E7%89%88.sgmodule) | `425799582081` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-_-pro-7ee445f4`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E8%AE%BF%E9%97%AE%E5%A2%9E%E5%BC%BA_%E5%AA%92%E4%BD%93%E5%8A%A0%E9%80%9FPro%E7%89%88.sgmodule) | `28492873dd9b` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-pro-0c980127`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E4%BC%98%E5%8C%96Pro.sgmodule) | `240f0d0e5a6e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:telegram-pro-v2-5cbbf14e`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Telegram%E4%BC%98%E5%8C%96Pro%20v2.sgmodule) | `8e25fd2652a8` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:tgtwittercheck`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/TgTwitterCheck.sgmodule) | `35c1c1ef6bf2` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:tgtwitternodepicker`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/TgTwitterNodePicker.sgmodule) | `e4e3990dc178` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:tgtwitternodespeedtest`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/TgTwitterNodeSpeedTest.sgmodule) | `a294b29afd95` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:twitter-_-05d4ac8a`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/Twitter%E7%94%BB%E8%B4%A8%E5%A2%9E%E5%BC%BA_%E4%BC%98%E5%8C%96%E7%89%88.sgmodule) | `3a66cb1228e5` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`ty7817:v3-2e89eef6`](https://github.com/ty7817/surge-scripts/blob/5101a3759bfa9aae2dbdc8b3b107ff5d6cad3054/%E9%9D%A2%E6%9D%BF%E5%90%88%E9%9B%86v3.sgmodule) | `71939dbe058e` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:aliyunpancheckin`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/aliYunPanCheckIn.sgmodule) | `3e3a1dccdf72` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:backup--bilibili`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/backup/bilibili.sgmodule) | `89a96877b8d6` | aggregate | 引用原作者 app2smile/rules（已收录直源 app2smile），保留副本归源不新增入口 |
| [`yxjxx:backup--iqiyi`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/backup/iQIYI.sgmodule) | `efe7b3d1f771` | aggregate | 多上游混合：#!repo 指向 NobyDa/Script，脚本由 blackmatrix7/ios_rule_script 托管并含 Cookie 捕获 |
| [`yxjxx:backup--jddailybonus`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/backup/JDDailyBonus.sgmodule) | `ce08acb78566` | aggregate | 多上游混合：#!repo 指向 NobyDa/Script，脚本由 blackmatrix7/ios_rule_script 托管并含 Cookie 捕获 |
| [`yxjxx:bing`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/Bing.sgmodule) | `47a723ffc452` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:blackssl`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/BlackSSL.sgmodule) | `79b2f2191e65` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:boxswitcher`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/BoxSwitcher.sgmodule) | `e86cdc7c19a7` | aggregate | 引用原作者 chavyleung/scripts（已收录直源 chavyleung-scripts），纯 cron 脚本无 [MITM]，保留副本归源不新增入口 |
| [`yxjxx:capturemode`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/captureMode.sgmodule) | `43bb9b1326d6` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:dingdong`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/dingdong.sgmodule) | `be1a680e09c3` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:disneyplus`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/DisneyPlus.sgmodule) | `b757f8d77a54` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:eleme_daily`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/eleme_daily.sgmodule) | `b11349e3297a` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:fantastical`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/fantastical.sgmodule) | `227362d14295` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:flyert`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/flyert.sgmodule) | `b585e2183aae` | aggregate | 引用原作者 chavyleung/scripts flyertea Cookie 捕获与签到脚本（已收录直源 chavyleung-scripts），保留副本归源不新增入口 |
| [`yxjxx:getcookies`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/GetCookies.sgmodule) | `3b752efeece4` | aggregate | 引用原作者 NobyDa/Script iQIYI Cookie 捕获（已收录直源 nobyda），保留副本归源不新增入口 |
| [`yxjxx:googlecn2com`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/GoogleCN2COM.sgmodule) | `d9416e8c5d09` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:invalid--notability`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/invalid/notability.sgmodule#L6) | `457240e55dbe` | converted-hold | 经核验上游脚本头注明「圈X: [rewrite_local] Notability订阅解锁」，属 QX 移植模块 |
| [`yxjxx:iqiyi`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/iqiyi.sgmodule) | `27452219c820` | aggregate | 引用原作者 NobyDa/Script iQIYI 定时签到脚本（已收录直源 nobyda），无 [MITM]，保留副本归源不新增入口 |
| [`yxjxx:kuaishou`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/kuaishou.sgmodule) | `b9230132eafe` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:mimt-all-hostnames`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/mimt-all-hostnames.sgmodule) | `abae2bc11501` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:mtmaicai`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/mtmaicai.sgmodule) | `8b86130c99f3` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:nicegram`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/Nicegram.sgmodule) | `0f37226bdd33` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:oclean`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/oclean.sgmodule) | `1120346e7d51` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:panels`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/Panels.sgmodule) | `dc1301b432f3` | aggregate | 未找到足以确认跨格式转换的证据记录 |
| [`yxjxx:ytnoproxy`](https://github.com/yxjxx/Maintaining-Scripts/blob/ff9235be2e164d3e2b6a019b5fe62db16b0536a1/YTNoProxy.sgmodule) | `7e37e4633dce` | aggregate | 未找到足以确认跨格式转换的证据记录 |
