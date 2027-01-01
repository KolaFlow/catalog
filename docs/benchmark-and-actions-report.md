# KolaFlow Catalog Go 重构、语义去重与 Actions 降耗基准报告

> 测量环境：`go1.27.5 darwin/amd64`（Intel Core i9-9880H）、Python 3.9.6、真实快照（88 个第三方源、1,787 个模块）。

## 1. 功能对等矩阵（100% Parity）

| 能力 | 原实现 | 新 Go 实现 | 对等性校验 |
|---|---|---|---|
| B1 公开直读契约（7 个产物） | `scripts/build_public_contract.py` | `internal/contract` (`feeds build-contract`) | **100% 字节级一致** |
| 不可变 Manifest 与轻量指针 | `scripts/publish_manifest.py` | `internal/manifest` (`feeds publish-manifest`) | **100% 字节级一致** |
| 溯源账本与 `converted-hold` | `scripts/build_provenance_ledger.py` | `internal/ledger` (`feeds build-ledger`) | **100% 语义一致**（含 `%20` 编码） |
| 健康通道合并（3 模式 + 单调守卫） | `scripts/update_health.py` | `internal/health` (`feeds update-health`) | 单测全覆盖 + 新增 `--semantic-skip` |
| 上游漂移补证工单查重 | `scripts/report_source_drift.py` | `internal/drift` (`feeds report-drift`) | `httptest` 模拟全覆盖 |
| MTProto DC 元数据与语义比对 | `mtproto-dc-publish.yml` 内联 Python | `internal/mtprotodc` (`feeds dc-meta`) | 单测全覆盖（忽略 `date`/`expires`） |
| 规则集索引并发构建 | `internal/rulesetsync`（串行） | `internal/rulesetsync`（Worker Pool + 语义去重） | `httptest` 模拟全覆盖 |
| 统一发布接口（Pages/Release 预留） | 分散在 YAML 的 `git push` | `internal/publisher` (`feeds publish`) | bare git repo 集成测试全覆盖 |
| 自动化工作流约束 | `tests/test_*.py` | `internal/workflowtest` | `go test -race` 强校验 |

## 2. Go vs Python 真实快照耗时与基准测试

### 2.1 CLI 端到端耗时（5 次运行均值）

| 任务 | Python 均值 (min–max) | Go 均值 (min–max) | 加速比 |
|---|---:|---:|---:|
| `build-contract --check`（88 源 / 1,787 模块 / 7 产物） | 1,322.7 ms (795.9–2,495.8 ms) | **233.2 ms** (120.5–625.7 ms) | **5.67x** |
| `build-ledger`（全量溯源账本） | 755.4 ms (372.7–1,273.4 ms) | **88.7 ms** (83.9–93.7 ms) | **8.52x** |
| `publish-manifest`（Hash + Manifest + 指针） | 137.0 ms (102.0–251.0 ms) | **60.0 ms** (37.2–125.6 ms) | **2.28x** |

### 2.2 Go Benchmark（`-benchmem`）

| Benchmark | 耗时/op | 内存/op | 分配次数/op |
|---|---:|---:|---:|
| `semdiff.BenchmarkHash` | **13.7 µs/op** | 4,375 B/op | 39 allocs/op |
| `contract.BenchmarkCompute`（全库 7 产物） | **149.0 ms/op** | 34.9 MB/op | 553,273 allocs/op |

## 3. 无效提交治理（P0）基线与预期

### 3.1 重构前基线（近 30 天 `main`）
- `github-actions[bot]` 提交数：**81 次 / 30 天**（占全部提交 >55%）。
- 主要噪声来源：
  1. `catalog-sync.yml`（每 3 小时）：业务无变化时仍改写 `catalog/health.json` 的 `lastCheckedAt`/`lastSuccessAt` 并提交。
  2. `link-check.yml`（每日）：探测计数与 `deadUrls` 无变化时仍改写 `lastSuccessAt` 并提交。
  3. `ruleset-health.yml`（每月 2 次）：规则集无变化时仍改写 `generatedAt` 与全部 46 条 `checkedAt` 并提交。
  4. `mtproto-dc-publish.yml`（每日）：仅 `date`/`expires` 变化时仍提交 `dc/mtproto-dc-config.json` 与 `dc/meta.json`。

### 3.2 治理后
- 仅时间戳变化产生的 Commit：**0**。
- 自动生成数据对 `main` 的 Commit：**0**（全部定向至 Orphan `data` 分支）。
- 无实质业务变化触发的 `repository_dispatch`：**0**。

## 4. Actions 耗时基线与降耗估算（近 100 次运行样本）

> 注：公开仓库 Actions 分钟数免费，但减少运行耗时和无效触发可降低配额压力、避免并发排队与下游级联构建。

| Workflow | 基线平均耗时 | 基线采样计费分钟 | 关键优化 |
|---|---:|---:|---|
| `catalog-sync.yml` | 64.1 s | 36 min / 26 runs | Go `build-contract`/`publish-manifest`/`update-health` + ETag 304 增量缓存 + 无变化跳过发布 |
| `mtproto-dc-publish.yml` | 71.5 s | 8 min / 4 runs | 预编译 `mtproto-dc-config` 二进制缓存（命中跳过 `rustup` 安装与 `cargo build`）+ 语义去重跳过推送 |
| `link-check.yml` | 37.5 s | 4 min / 4 runs | 纯 Go + 语义去重无变化跳过推送 |
| `ruleset-health.yml` | 17.0 s | 1 min / 1 run | 8 并发 Worker Pool + `--prev-out` 语义去重 |
| `surge-beta.yml` | 23.0 s | 4 min / 4 runs | 纯 Go + 无增量跳过推送 |
| `ci.yml` | 27.6 s | 32 min / 32 runs | `paths-ignore: [docs/**, README.md]` + 移除 Python unittest 步骤 + `go test -race` |

> 上线后 7 天实测计费分钟数与 ETag 304 命中率将回填至 `KolaFlow/miniapp-server#151`（P2-B4-C4）。
