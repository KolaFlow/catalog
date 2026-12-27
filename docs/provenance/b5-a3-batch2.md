# P2-B5-A3 第二批 · fmz200 剩余 708 条逐条出处核验

> 关联议题：[`KolaFlow/miniapp-server#141`](https://github.com/KolaFlow/miniapp-server/issues/141)、[`#132`](https://github.com/KolaFlow/miniapp-server/issues/132)
> 基线：`main`（含 #23/#24 合入，`moduleOverrides` 145 条）；上游固定提交 `d9154b4564681bb5de175adf5b9b87dcb18362fe`

## 方法

- 只读取证：浅克隆 `fmz200/wool_scripts` 并检出固定提交，全程未执行任何第三方脚本。
- 映射核验：catalog dist 分片中 728 条 fmz200 模块与 `Surge/module/split/` 树 728 个文件一一对应（路径与 Git blob SHA 全部一致，无缺文件、无多余文件）。
- 逐条取证项：文件头署名、`#!name/#!author/#!desc` 结构、生效段集合、`[MITM]`/`[Script]`/`GetCookie`、解锁/VIP 关键词、凭证语境、跨仓脚本引用（`script-path` 指向非本仓 raw 地址）。
- 首批 20 条与手工判定的回测：riskTags 推导 20/20 一致，本批沿用同一口径。

## 结论

- 728 条中 727 条在文件头 25 行内署名奶思（`#!author=奶思`，均含 `#!name=` 结构）；唯一例外 LianTongMenHu 文件头 `#!author=可莉🅥`、素材署名 luestr/ProxyResource，属 fmz200 仓聚合副本，已在该条 decisionBasis 如实注明。全部文件均为 Surge 原生模块格式，无跨格式转换实证，**不新增 converted-hold**。
- 统一维持 `aggregate`、`formatOrigin=unknown`（与首批口径一致，原始配置出处未证实），逐条写入 `moduleOverrides` 并绑定固定提交 blob 证据链接。
- `moduleOverrides` 145 → **853**（首批 20 + 本批 708 + 其余来源 125）。
- 许可仅标注不作门槛（2026-12-26 决议）：spdx 沿用 sources.json 声明 GPL-3.0。
- 冻结文件 `provenance-ledger.json`、`sources.json`、`aliases.json`、`dist/*`、`health.json` 均未改动。

## 风险特征分布（708 条本批）

| riskTags 组合 | 条数 |
|---|---:|
| mitm | 455 |
| （空：仅规则改写或空体） | 173 |
| mitm + script | 64 |
| mitm + script + unlock | 9 |
| mitm + unlock | 4 |
| credential + mitm | 2 |
| credential + mitm + script | 1 |

账本复算（`build_provenance_ledger.py`）：1,780 条，verified-author 224 / aggregate 1,181 / unknown 320 / converted-hold 55，与合并后基线完全一致（本批为 aggregate 回链标注，不改计数）。

## 需关注的子集

- 空模块体（仅头注释，6 条）：AlibabaGroup、Flightradar24、HDO、Hello、CIBN、ZhaoQianJinBao。
- 解锁/VIP 类规则（13 条）：iqiyi、baidu、baidunetdisk、bilibili、dingdongmaicai、kuwomusic、mangotv、smzdm、neteaseyoudaodictionary、vipshop、wechatunlocklinkrestrict、weibo、thunder。
- 涉凭证/登录语境（3 条）：donghuafeng、shouqiyueche、zhanglecaifutong。
- 跨仓脚本引用（30 条，涉及 12 个外部仓库）：zirawell/R-Store 14、app2smile/rules 4、NobyDa/Script 2、Sliverkiss/QuantumultX 2，其余 kokoryh/Script、kokoryh/Sparkle、VenenoSix24/Ivy-Script、zZPiglet/Task、zmqcherish/proxy-script、ishowshu/qx、Yu9191/Script、Maasea/sgmodule 各 1；已在各条 decisionBasis 注明被引仓库。其中 VenenoSix24/Ivy-Script 与 Sliverkiss/QuantumultX、NobyDa/Script(QuantumultX/File) 为 Loon/QX 专用脚本被 Surge 模块直接引用，属跨客户端脚本复用，非模块本体格式转换。
- 无奶思署名的聚合副本（全仓唯一 1 条）：partL/LianTongMenHu，`#!author=可莉🅥`，素材署名 luestr/ProxyResource，维持 aggregate 并按收录来源注明。

## 判定与边界

- 未仅凭目录位置或署名推断原始作者之外的出处；30 条跨仓脚本引用的被引仓库以文件内 raw 地址字面记录，未逐链复核可达性（外链健康由 link-check 探测承担）。
- 728 条统一维持 aggregate 后，fmz200 源级 decisionBasis 同步更新，扩收冻结条件（“剩余待核”）已满足。
