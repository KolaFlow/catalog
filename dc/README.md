# 📡 MTProto DC 表

Surge `[MTProto]` 的 `dc-config-url` 指向这里发布的表。数据由 **Telegram 官方 API `help.getConfig`** 现场抓取，不是抄来的源码数组。

## 文件

| 文件 | 说明 |
| --- | --- |
| `mtproto-dc-config.json` | 发布用的 DC 表，**由 `mtproto-dc-publish.yml` 每日覆盖**，不要手改 |
| `gist-id.txt` | 对应的公开 Gist ID；Gist 里的内容由工作流用同一份字节覆盖 |

## 公开地址

```
https://gist.githubusercontent.com/BaiduriYe/1565d5b87627c08ef425f3afc717a774/raw/mtproto-dc-config.json
```

Surge 里这样接（模块参数或配置段均可）：

```
[MTProto]
dc-config-url = https://gist.githubusercontent.com/BaiduriYe/1565d5b87627c08ef425f3afc717a774/raw/mtproto-dc-config.json
```

注意用**不带 sha 的 `/raw/<文件名>` 形式**才是「永远取最新」；带 sha 的那条是不可变快照。

## 怎么生成的

`mtproto-dc-publish.yml` 每天跑一次（UTC 19:17 ≈ 北京 03:17）：

1. 检出 [surge-networks/MTProtoDCConfigGenerator](https://github.com/surge-networks/MTProtoDCConfigGenerator) 并编译（Rust，带 cargo 缓存）；
2. 跑生成器 → 它自实现 MTProto 握手调 `help.getConfig`，再并入 `apv3.stel.com` 备用端点与客户端 bootstrap 表；
3. `kolaflow normalize-dc`（`internal/mtprotodc`）归一 IPv6 写法并折叠重复条目；
4. 同一个子命令顺手**自检**：条数、IPv4/IPv6 数量、重复数、每个 DC 是否有 IPv4；
5. 再与上一版（`HEAD` 里的那份）比对，丢失超过 30% 判定为事故——`help.getConfig` 每天本来就有 5 条上下的采样抖动，护栏只拦「表被腰斩」这类事故，不拦抖动；
6. 以上任一项不过就中止，不覆盖仓库也不覆盖 Gist；
7. 覆盖本目录的 `mtproto-dc-config.json` 并提交，再用同一个文件 PATCH Gist。

第 7 步写的是**两份产物**：仓库里的这份文件与公开 Gist。每周一的 `dc-source` 体检会把自建 Gist 读回来，与仓库这份逐项比对 `date` 与端点集合（含 `flags`）——只更新其中一边会被判为半发布并推 Telegram。

同一个周检还会从 git 历史取 **7 天前**的这份文件作为基线，当前 Gist 端点丢失超过 30% 就报警。日间发布护栏只拦「一天内腰斩」，周基线补的是「每天少一点、一周慢慢流失」；基线取不到（历史不足 7 天）时跳过。

前 6 步的统计（含与上一版的新增/丢失条数）写进 Actions 的 run summary，`dc/` 的提交历史就是这张表的变更史。

## Gist URL 只有一个来源，发布后会回读

`dc/gist-id.txt` 是唯一事实源。两个模块的 `#!arguments`、`internal/dcsource` 的默认源、本文件里的公开地址，都由同一条命令从它渲染：

```bash
go run ./cmd/kolaflow dc-url --check   # 校验所有引用（go test 里的 dcurl 仓库测试调用同一套 Check）
go run ./cmd/kolaflow dc-url --write   # 换 Gist ID 后统一改写（显式才写）
```

`--check` 会扫描 `modules/*.sgmodule`（包括以后新增的模块）、`internal/dcsource` 与本文；少改一处会直接失败。`dc-url --write` 只做字符串替换，不改 ID 文件本身。

发布工作流在 PATCH Gist 之后会回读 raw URL，与仓库 `dc/mtproto-dc-config.json` 比 `date` + 端点集合（含 `flags`）；最多重试 5 次（CDN 缓存），仍不一致就失败并推 Telegram。本地等价检查：

```bash
go run ./cmd/kolaflow dc-verify --url https://gist.githubusercontent.com/BaiduriYe/$(tr -d '[:space:]' < dc/gist-id.txt)/raw/mtproto-dc-config.json
```

## 为什么要在产物落盘后再规整一次

`help.getConfig` 返回的 IPv6 是展开写法（`2001:0b28:f23d:f001:0000:0000:0000:000a`），而生成器内置的 bootstrap 表用 RFC 5952 压缩写法（`2001:b28:f23d:f001::a`）。字符串不相等 → 同一个端点被写成两条（`flags=1` 与 `flags=17`）。上游修这个问题的 PR 至今没合并，所以在产物层补一次：折叠后 30 条变 22 条，地址集合不变。规整幂等，上游合并后自动退化为空操作。

本地手动跑同一套逻辑：

```bash
# 只体检
go run ./cmd/kolaflow normalize-dc --check dc/mtproto-dc-config.json
# 规整落盘
go run ./cmd/kolaflow normalize-dc --in 原始产物.json --out dc/mtproto-dc-config.json
# 规整并与上一版比对（CI 里的完整口径）
git show HEAD:dc/mtproto-dc-config.json > /tmp/prev.json
go run ./cmd/kolaflow normalize-dc --in 原始产物.json --out /tmp/new.json --baseline /tmp/prev.json
```

## 为什么 TG 里看到的延迟远大于节点延迟

Telegram 显示的延迟是**整段**往返：手机 → Surge → VPS → Telegram DC，不是手机到节点的延迟。DC 的物理位置决定了后半段的下限。

2026-11-13 从 DMIT 香港（191.223.218.228）实测（ping，各 5 包，0% 丢包）：

| DC | 代表地址 | RTT | 大致位置 |
| --- | --- | --- | --- |
| DC1 | `149.154.175.50` | 202 ms | 美国 |
| DC2 | `149.154.167.51` | 175 ms | 欧洲 |
| DC3 | `149.154.175.100` | 202 ms | 美国 |
| DC4 | `149.154.167.91` | 175 ms | 欧洲 |
| DC5 | `91.108.56.130` | **32 ms** | 新加坡 |

所以：账号 home DC 在 DC1/DC3 时，理论下限 ≈ 节点 RTT（约 90 ms）+ 202 ms ≈ **290 ms**；在 DC5 时约 120 ms。**home DC 由账号注册地决定，改不了**，DC 表里 `this_dc` 只是抓取时所用的 DC，不代表客户端会连它。

超出这部分的延迟（实测 600–700 ms）主要来自 **TCP-over-TCP 的重传放大**：MTProto 代理本身是一条 TCP，外面还套一层到 VPS 的 TCP；首跳只要有丢包（本机到 DMIT 香港实测 8–40%），两层各自重传，每次 RTO 至少 200 ms，几轮下来就翻倍。

能做的与不能做的：

- **能**：换丢包更小的线路（唯一治本）；MTProto 的出站策略别挂在 `url-test` / `fallback` 组上，切节点会重建连接；保持 `IPV6=true`（IPv4 端点有官方已知的挂起问题）；确认没有双重代理（`PROTOCOL,MTProto` 指向的节点别再套一层中转）。
- **不能**：把 home DC 挪到 DC5。想接近 32 ms 只能换一个注册地在东南亚的账号，或在当地加一台落地。

## 相关

- 对比与差异分析：`.github/workflows/mtproto-dc.yml` 已于 2026-11-13 删除（一次性诊断用，结论已并入本文），需要重跑时按本文「本地手动跑」一节的 `normalize-dc --baseline` 复现
- 通用约定：[AGENTS.md](../AGENTS.md)｜踩坑：[docs/pitfalls.md](../docs/pitfalls.md)
