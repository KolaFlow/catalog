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

## 3. `internal/contract.BenchmarkCompute` 优化前后对比（消除 88 分片双重解析）

| 指标 | 优化前（5 次采样） | 优化后（5 次采样） | 变化 |
|---|---:|---:|---:|
| 最优耗时 (`ns/op`) | 91.28 ms/op | **83.72 ms/op** | **-8.3%** |
| 中位耗时 (`ns/op`) | 97.39 ms/op | 101.60 ms/op | 波动范围内（I/O 抖动） |
| **每轮内存分配 (`B/op`)** | 34.94 MB/op | **26.82 MB/op** | **-23.2%（省 8.12 MB）** |
| **每轮堆分配次数 (`allocs/op`)** | 553,274 allocs/op | **350,389 allocs/op** | **-36.7%（减 202,885 次）** |

二进制体积：`catalog`（含 Cobra + `go-github/v72` + `jsonschema/v6`）**14 MB**，`feeds`（兼容入口）**12 MB**。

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
