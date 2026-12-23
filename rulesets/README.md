# 📡 Rulesets

本目录只放**自建**规则集（目前为空）。主配置里引用的公共规则集**全部直接订阅上游**，不做镜像——原因见 [docs/rulesets.md](../docs/rulesets.md)。

| 上游 | 地址 | 用途 |
| --- | --- | --- |
| [SukkaW/Surge](https://github.com/SukkaW/Surge) | `https://ruleset.skk.moe/List/...` | 分流与拦截规则集，共 24 个，逐项见下文 |

## 📋 当前订阅清单

### 域名（non_ip，17 个）

| 文件 | 策略 |
| --- | --- |
| `non_ip/reject-drop.conf` | `REJECT-DROP` + `pre-matching` |
| `non_ip/reject.conf` | `REJECT` + `extended-matching` |
| `non_ip/reject-no-drop.conf` | `REJECT-NO-DROP` + `extended-matching` |
| `non_ip/cdn.conf` | 代理组 |
| `non_ip/stream.conf` | 代理组 |
| `non_ip/ai.conf` | 代理组 |
| `non_ip/apple_intelligence.conf` | 代理组 + `extended-matching` |
| `non_ip/telegram.conf` | 代理组 |
| `non_ip/apple_services.conf` | `DIRECT` |
| `non_ip/apple_cn.conf` | `DIRECT` |
| `non_ip/microsoft_cdn.conf` | `DIRECT` |
| `non_ip/microsoft.conf` | `DIRECT` |
| `non_ip/download.conf` | `DIRECT` |
| `non_ip/lan.conf` | `DIRECT` |
| `non_ip/domestic.conf` | `DIRECT` |
| `non_ip/direct.conf` | `DIRECT` |
| `non_ip/global.conf` | 代理组 |

### IP / ASN（ip，7 个）

| 文件 | 策略 |
| --- | --- |
| `ip/reject.conf` | `REJECT-DROP` |
| `ip/stream.conf` | 代理组 |
| `ip/telegram.conf` | 代理组 |
| `ip/telegram_asn.conf` | 代理组 + `no-resolve` |
| `ip/ai.conf` | 代理组 |
| `ip/domestic.conf` | `DIRECT` |
| `ip/china_ip.conf` | `DIRECT` |

完整地址形如 `https://ruleset.skk.moe/List/non_ip/global.conf`，「代理组」在三份配置里都指向 `Proxy Policy`。

## 🔄 更新方式

| 时机 | 动作 |
| --- | --- |
| 平时 | 不用管。Surge 每 24 小时（或 `update-interval` 指定值）重新拉一次，下载失败时继续用本地缓存 |
| 每周 | Actions 跑一次健康检查：HTTP 失败、条目数相对基线漂移超 ±30%、出现新规则类型时推 Telegram |
| 上游改结构后 | 更新 `rulesets/baseline.json`，必要时同步改 `profiles/` 的引用行 |

## 🗂️ 自建规则集约定

按策略分目录：

```
rulesets/
├── reject/    # REJECT / REJECT-DROP / REJECT-NO-DROP
├── proxy/     # 走代理
├── direct/    # 直连
└── ip/        # IP / ASN / GEOIP
```

- 文件为纯规则集，行内不带策略，策略写在引用行；
- 域名类文件不要混入 IP 规则；
- 公开前确认不含内部域名、订阅 token 等敏感信息；
- 本仓为私有仓，未维护公开 raw 镜像；主配置中的引用模板如下，使用前必须把 `OWNER` 与 `PUBLIC_RULESET_REPO` 替换为实际公开仓库：

```ini
RULE-SET,https://raw.githubusercontent.com/OWNER/PUBLIC_RULESET_REPO/main/rulesets/reject/custom.conf,REJECT
```

## 🙏 致谢

规则集由 [SukkaW](https://github.com/SukkaW/Surge) 维护，本项目只做订阅与健康检查，未修改其内容。
