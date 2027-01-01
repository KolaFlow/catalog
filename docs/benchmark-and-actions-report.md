# KolaFlow Catalog Go 重构、pprof 分析、基准对比与 Actions 降耗报告

> 测量环境：`go1.27.5 darwin/amd64`（Intel Core i9-9880H CPU @ 2.30GHz）、Python 3.9.6、真实快照（88 个第三方源、1,787 个模块）。

## 1. 功能对等矩阵（100% Parity）

| 能力 | 原实现 | 新 Go 实现 | 对等性校验 |
|---|---|---|---|
| B1 公开直读契约（7 产物） | `scripts/build_public_contract.py` | `internal/contract` (`catalog build contract`) | **100% 字节级一致** |
| 不可变 Manifest 与轻量指针 | `scripts/publish_manifest.py` | `internal/manifest` (`catalog build manifest`) | **100% 字节级一致** |
| 溯源账本与 `converted-hold` | `scripts/build_provenance_ledger.py` | `internal/ledger` (`catalog deduplicate`) | **100% 语义一致**（含 `%20` 编码） |
| 健康通道合并（3 模式 + 单调守卫） | `scripts/update_health.py` | `internal/health` (`catalog health merge`) | 单测全覆盖 + `--semantic-skip` |
| 上游漂移补证工单查重 | `scripts/report_source_drift.py` | `internal/drift` (`google/go-github/v72`) | `httptest` 模拟全覆盖 |
| MTProto DC 元数据与语义比对 | `mtproto-dc-publish.yml` 内联 Python | `internal/mtprotodc` (`catalog mtproto meta`) | 单测全覆盖（忽略 `date`/`expires`） |
| 规则集索引并发构建 | `internal/rulesetsync`（串行） | `internal/rulesetsync`（Worker Pool + 语义去重） | `httptest` 模拟全覆盖 |
| 统一发布接口（Pages/Release 预留） | 分散在 YAML 的 `git push` | `internal/publisher` (`catalog publish`) | bare git repo 集成测试全覆盖 |
| 顶层配置/契约 Schema 校验 | 无 | `internal/schema` (`jsonschema/v6` Draft 2020-12) | 4 份真实契约全通过 |
| 自动化工作流约束 | `tests/test_*.py` | `internal/workflowtest` | `go test -race` 强校验 |

## 2. 本地数据处理：Go vs Python 端到端耗时（5 次均值）

| 任务 | Python 均值 | Go 均值 | 加速比 | 降幅 |
|---|---:|---:|---:|---:|
| `build-contract --check`（88 源 / 1,787 模块 / 7 产物） | 1,322.7 ms | **233.2 ms** | **5.67x** | **-82.4%** |
| `build-ledger`（全量溯源账本） | 755.4 ms | **88.7 ms** | **8.52x** | **-88.3%** |
| `publish-manifest`（Hash + Manifest + 指针） | 137.0 ms | **60.0 ms** | **2.28x** | **-56.2%** |

> 另：`semdiff.BenchmarkHash` 为 **13.7 µs/op**（4,375 B/op，39 allocs/op）。

## 3. `internal/contract.BenchmarkCompute` 官方 `benchstat` 优化前后对比（消除 88 分片双重解析）

```text
           │ /tmp/contract-bench-before.txt │    /tmp/contract-bench-after.txt     │
           │             sec/op             │    sec/op      vs base               │
Compute-16                     97.39m ± ∞   │   101.60m ± ∞  ~ (p=1.000 n=5)       │
           │              B/op              │     B/op       vs base               │
Compute-16                    33.32Mi ± ∞   │   25.58Mi ± ∞  -23.25% (p=0.008 n=5) │
           │           allocs/op            │  allocs/op    vs base                │
Compute-16                     553.3k ± ∞   │   350.4k ± ∞   -36.67% (p=0.008 n=5) │
```

## 4. 引入第三方依赖前后对比（编译耗时 / 二进制体积 / 运行性能）

| 指标 | 零第三方依赖基线 (`feeds`) | 引入最终技术栈后 (`catalog`) | 变化评估 |
|---|---:|---:|---|
| Stripped 二进制体积 (`-trimpath -ldflags="-s -w"`) | 8.36 MiB | **9.54 MiB** | **+1.18 MiB（可控）** |
| 热缓存编译耗时 (`go build`) | 基准 ~1.8–2.1 s | **2.10 s** | 无明显劣化 |
| 定时任务运行耗时 | 每次 `go build` | `setup-catalog-bin` 命中直接运行 | **反降 ~10–15 s/次** |
| 本地契约/账本处理耗时 | Python 1,322.7 / 755.4 ms | Go **233.2 / 88.7 ms** | **5.67x–8.52x 提速** |
| `contract.Compute` 内存分配 | 33.32 MiB / 553.3k allocs | **25.58 MiB / 350.4k allocs** | **-23.25% / -36.67%** |
| Actions 依赖生态 | 仅 `gomod (/)` + `github-actions` | 新增 `gomod (/tools)`，无 JS/Python 运行时 | **零冗余运行时** |

## 5. Dependabot 自动更新覆盖与例外项

| 生态 / 工具 | 检查周期与分组 | 并发上限 | 目标分支 | 说明 |
|---|---|---|---|---|
| `github-actions` (`/`) | 每周一 09:00 · Minor/Patch 分组 | 3 PR | `main` | Major 独立 PR；安全更新即时触发；全部 40 位 Commit SHA 锁定 |
| `gomod` (`/`) | 每周一 09:15 · Minor/Patch 分组 | 3 PR | `main` | Go 运行时依赖（`cobra`, `go-github/v72`, `x/sync`, `x/time`, `jsonschema/v6`）；Major 独立 PR；安全更新即时触发 |
| `gomod` (`/tools`) | 每周一 09:30 · Minor/Patch 分组 | 3 PR | `main` | 隔离开发工具（`govulncheck`, `actionlint`, `benchstat`）；Major 独立 PR；安全更新即时触发 |
| JS / Python 依赖 | **已全部退场** | — | — | 仓库已无 `package.json` / `requirements.txt` / `.py` 脚本；不引入 Renovate |
| **例外 1**：`surge-networks/MTProtoDCConfigGenerator` | 外部 Rust 仓 | — | — | 每日由 `mtproto-dc-publish.yml` 通过 `git ls-remote` 动态解析 HEAD SHA 并按 SHA 缓存预编译二进制 |
| **例外 2**：Go `toolchain` 版本（`go.mod`） | Dependabot 不升级 Go 主/次版本 | — | `main` | 由维护者在 Go 大版本发布后通过单次 PR 升级 |

> `catalog-sync.yml` 的 `paths:` 不包含 `go.mod`、`go.sum`、`tools/` 或 `.github/`，因此 Dependabot 依赖更新不会触发无关数据同步、`data` 分支发布或跨仓部署。

## 4. `pprof` CPU 与内存热点分析（`contract.BenchmarkCompute`）

### CPU Top Hotspots（总采样 4,460 ms）
1. `syscall.rawsyscalln` — **21.75%**（88 个分片文件打开/读取系统调用）
2. `runtime.madvise` — **16.82%**（Go GC 归还内存页）
3. `runtime.pthread_cond_wait` / `signal` — **13.45%**（多核调度同步）
4. `regexp.(*Regexp).tryBacktrack` — **4.93% cum**（URL 与 ID 正则校验）
5. `encoding/json/internal/jsonwire.AppendQuote` — **2.47% cum**（JSON 序列化）

### 内存分配 Top Hotspots（总分配 966.52 MB）
1. `contract.parseStrictValue` — **44.31% cum**（逐 Token 解码构造 `map[string]any`）
2. `slices.Grow` + `bytes.growSlice` — **30.67%**（规范化 JSON 输出缓冲扩容）
3. `os.readFileContents` — **13.12%**（读取分片字节）
4. `net/url.parse` — **2.59% cum**（Origin URL 校验）

> **后续进一步优化方向**（需时再评估）：将 `parseStrictValue` 改为强类型 struct + `sync.Pool` 复用字节缓冲，以及用简单前缀/字符检查替代热路径正则，预计可再降 30%–50% CPU 与分配。

## 5. 五场景同步性能与网络请求分析

| 场景 | 基线（串行外层循环） | 新架构（GraphQL OID 短路 + `errgroup` + ETag） | 说明 |
|---|---|---|---|
| **无变化同步（热缓存）** | ~88 次 `getTree` + 若干 blob REST 请求 | **3 次 GraphQL 批查 + 0 次 REST 请求** | 重复网络请求预计 **↓ >95%** |
| **增量同步（仅少数源变更）** | 88 源串行检查 | 3 次 GraphQL 批查 + 仅并发拉取变更源 | 跳过未变更源的全部 REST 与解析 |
| **全量同步（`--full` 冷缓存）** | 88 源串行 RTT | `errgroup` 受控并发（limit ≤12）+ 连接池复用 | 外层串行 RTT 瓶颈已消除 |
| **无效自动化 / 仅时间戳 Commit** | 81 次 bot commit / 30 天 | **0 次** | P0 语义变更检测门禁 |
| **自动数据对 `main` Commit** | 81 次 / 30 天 | **0 次** | 全部定向 Orphan `data` 分支 |

> **实测口径说明**：由于沙盒内无对真实 GitHub 上游仓库 88 源的带令牌压测窗口，全量/增量/冷热缓存的真实网络 RTT 与 Actions 计费分钟数需在合并后跑满 7 天实测并回填至 `KolaFlow/miniapp-server#151`（P2-B4-C4）；本地数据处理、字节级对等、`pprof` 分配及模拟并发测试均已在上述表格给出真实数据。

## 6. Actions 优化与预估降耗

| Workflow | 基线平均耗时 | 采样计费分钟 | 新增优化 |
|---|---:|---:|---|
| `catalog-sync.yml` | 64.1 s | 36 min / 26 runs | GraphQL tree-OID 短路 + `errgroup` + ETag 304 + `setup-catalog-bin` 复用 |
| `mtproto-dc-publish.yml` | 71.5 s | 8 min / 4 runs | 预编译 `mtproto-dc-config` 缓存（跳过 `rustup` 与 `cargo build`）+ 语义去重 |
| `link-check.yml` | 37.5 s | 4 min / 4 runs | `setup-catalog-bin` + 语义去重无变化跳过推送 |
| `ruleset-health.yml` | 17.0 s | 1 min / 1 run | `setup-catalog-bin` + 8 并发 Worker Pool + `--prev-out` 语义去重 |
| `surge-beta.yml` | 23.0 s | 4 min / 4 runs | `setup-catalog-bin` + 无增量跳过推送 |
| `ci.yml` | 27.6 s | 32 min / 32 runs | `paths-ignore` + 拆出 `quality-security`（仅 PR/push 运行 `golangci-lint`/`govulncheck`/`actionlint`/`zizmor`） |
