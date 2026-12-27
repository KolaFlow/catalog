# P2-B5-A3 首批 · `fmz200` 交通出行（20 条）出处核验记录

> 关联议题：[`KolaFlow/miniapp-server#141`](https://github.com/KolaFlow/miniapp-server/issues/141)、[`#132`](https://github.com/KolaFlow/miniapp-server/issues/132)
> 数据基线：`KolaFlow/catalog@cba1b86`（`80` 源 / `1,780` 模块；`fmz200` `728` 条，固定上游提交 `d9154b4564681bb5de175adf5b9b87dcb18362fe`）。说明：模块文件于 `66b0cc0` 基线按固定提交拉取校验，`cba1b86` 未改动 `catalog-fmz200-*.json` 分片与 blob SHA。
> 策略原则：依据 2026-12-26 负责人决议，开源许可仅作 JSON 标注（`fmz200` 声明 `GPL-3.0`），不作收录/下线/冻结门槛；只读文本核对 Git blob SHA-1、文件头、规则段与外部脚本引用，未执行任何第三方脚本。

## 1. 状态分布对账表

所有数字均可由 `scripts/build_provenance_ledger.py` 从 `catalog/sources.json`、`catalog/provenance.json` 与 `catalog/dist/` 确定性复算，**未改动**冻结基线 `catalog/provenance-ledger.json`。

| `provenanceStatus` | 本批前（`cba1b86`, `80 / 1,780`） | 本批后（`80 / 1,780`） | 变化 |
| --- | ---: | ---: | ---: |
| `verified-author` | 42 源 / 224 条（12.58%） | 42 源 / 224 条（12.58%） | 0 源 / 0 条 |
| `unknown` | 18 源 / 318 条（17.87%） | 18 源 / 318 条（17.87%） | 0 源 / 0 条 |
| `converted-hold` | 0 源 / 33 条（1.85%） | 0 源 / 33 条（1.85%） | 0 源 / 0 条 |
| `aggregate` | 20 源 / 1,205 条（67.70%） | 20 源 / 1,205 条（67.70%） | 0 源 / 0 条 |
| **合计** | **80 源 / 1,780 条** | **80 源 / 1,780 条** | **0 源 / 0 条** |

- **`fmz200` 显式覆盖进度**：`moduleOverrides` 从 `0` → **`20`**（总 `moduleOverrides`：`81` → `101`）；剩余 **`708` 条**待核。
- **本批风险特征**：`19` 条声明 `[MITM]`，`4` 条引用远程 `[Script]`（`12306`、`滴滴出行`、`中国国际航空`、`掌上公交`）；`广州地铁乘车码` 无 MITM 与脚本。
- **本批核验结论**：20 条均署名「奶思」，文件头均指向 `fmz200/wool_scripts` 本仓 Surge 拆分路径，未见跨格式转换标记或可证实原始配置作者，故全部维持 `aggregate` / `unknown`。

## 2. 同功能已有直源对照

本批 20 条均未发现与目录内其他来源相同的 Git blob SHA-1，不按标题合并；脚本依赖不等同于模块作者。

| `fmz200` 模块 | 目录内同功能/相近条目 | 对照结论 |
| --- | --- | --- |
| `12306` | `nuvora-f44c84:modules--12306-adblock-lite` | blob 不同；`fmz200` 版本引用 `kokoryh/Script` 脚本，不合并 |
| `滴滴出行` | `mechencc:m-4fe87b9a1b`、`nuvora-f44c84:modules--didi-adblock-lite` | blob 均不同；不按标题合并 |
| `携程` | `nobyda:surge--module--ctripdailybonus` | 用途不同（广告拦截 vs 签到），且 blob 不同 |
| `中国国际航空` | 目录内无同 blob 项 | 引用外部 `zirawell/R-Store` 脚本（脚本依赖≠模块作者），维持 `aggregate` / `unknown` |

## 3. 扩收冻结与解除条件

- **当前冻结状态**：`fmz200` 仍处扩收冻结状态；未核验的新增路径进入账本时默认标为 `unknown`，不默认标为 `verified-author`。
- **解除冻结条件**：须满足以下二者之一后方可重新评估解除扩收冻结——① 全部 `728` 条逐项完成核验并给出明确 `provenanceStatus` / `formatOrigin`；② 剩余未决条目具备完整 `unknown` 清单与逐项说明理由。
- **本次边界**：不整仓删除、不因许可处置、不改前端排序或展示、不改动 `catalog/aliases.json` 或 `catalog/dist/*`。

## 4. 首批 20 条交通出行模块核验表

表内 `blob` 使用前 12 位，复核时请比较分片中的完整值。全部 20 条均已按 Git blob 格式核对 SHA-1。

| 模块 | 固定提交证据链接（模块 ID） | blob | 状态 / 格式来源 | `riskTags` | 外部脚本引用 |
| --- | --- | --- | --- | --- | --- |
| 12306 | [`fmz200:surge--module--split--part1--12306`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/part1/12306.sgmodule) | `9bd9a5936a7f` | `aggregate` / `unknown` | `mitm,script` | `kokoryh/Script` |
| 叮嗒出行 | [`fmz200:surge--module--split--partd--dida`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partD/Dida.sgmodule) | `942b8766983a` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 嘀嗒出行 | [`fmz200:surge--module--split--partd--didachuxing`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partD/DiDaChuxing.sgmodule) | `36538abe3c75` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 滴滴青桔 | [`fmz200:surge--module--split--partd--didibike`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partD/DiDiBike.sgmodule) | `4b21ab762ec5` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 滴滴出行 | [`fmz200:surge--module--split--partd--didichuxing`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partD/DiDiChuxing.sgmodule) | `edb8f24a7d28` | `aggregate` / `unknown` | `mitm,script` | 无外部脚本 |
| 滴滴代驾 | [`fmz200:surge--module--split--partd--dididaijia`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partD/DiDiDaiJia.sgmodule) | `db9fe0a4541a` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 飞猪 | [`fmz200:surge--module--split--partf--fliggy`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partF/Fliggy.sgmodule) | `de502dc68294` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 高铁管家 | [`fmz200:surge--module--split--partg--gaotieguanjia`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partG/GaoTieGuanJia.sgmodule) | `dae2fa7da309` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 广州地铁乘车码 | [`fmz200:surge--module--split--partg--guangzhoumetroqrcode`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partG/GuangzhouMetroQRCode.sgmodule) | `be1c19029e3f` | `aggregate` / `unknown` | 无 | 无外部脚本 |
| 杭州公交 | [`fmz200:surge--module--split--parth--hangzhoubus`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partH/HangZhouBus.sgmodule) | `c599465d0cfd` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 花生地铁 | [`fmz200:surge--module--split--parth--huashengditie`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partH/HuaShengDiTie.sgmodule) | `2ab5792b47a6` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 马达出行 | [`fmz200:surge--module--split--partm--madachuxing`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partM/MaDaChuXing.sgmodule) | `19f761305ae0` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 南方航空 | [`fmz200:surge--module--split--partn--chinasouthernairlines`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partN/ChinaSouthernAirlines.sgmodule) | `d12c62e0a027` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 去哪儿 | [`fmz200:surge--module--split--partq--qunar`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partQ/Qunar.sgmodule) | `8a873b0629e7` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 四川航空 | [`fmz200:surge--module--split--parts--sichuanairlines`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partS/SichuanAirlines.sgmodule) | `b9ed27cc5596` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 腾讯乘车码 | [`fmz200:surge--module--split--partt--tencentridecode`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partT/TencentRideCode.sgmodule) | `75e5c3993d1c` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 携程 | [`fmz200:surge--module--split--partx--ctrip`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partX/Ctrip.sgmodule) | `006db93825a6` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 厦门航空 | [`fmz200:surge--module--split--partx--xiamenairlines`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partX/XiamenAirlines.sgmodule) | `3d9754979c27` | `aggregate` / `unknown` | `mitm` | 无外部脚本 |
| 中国国际航空 | [`fmz200:surge--module--split--partz--airchina`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partZ/AirChina.sgmodule) | `66dfd9b45241` | `aggregate` / `unknown` | `mitm,script` | `zirawell/R-Store` |
| 掌上公交 | [`fmz200:surge--module--split--partz--zhangshanggongjiao`](https://github.com/fmz200/wool_scripts/blob/d9154b4564681bb5de175adf5b9b87dcb18362fe/Surge/module/split/partZ/ZhangShangGongJiao.sgmodule) | `e7383b060f82` | `aggregate` / `unknown` | `mitm,script` | 无外部脚本 |
