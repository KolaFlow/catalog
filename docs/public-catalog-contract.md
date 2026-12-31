# 公开目录直读契约（B1）

本契约让 `KolaFlow/catalog` 独自生成、校验并发布可被浏览器/小程序/WebView 直接读取的公开目录产物，前端不再依赖 miniapp-server 的 `/catalog/*` 合并与转发。拆分第一步保持旧消费者可用：既有 11 个 `AUX` 文件、分片文件名与 `catalog-index.json` 键集合均不变，新增产物全部走 `OPTIONAL_AUX`（存在才哈希），并暂时保留业务变更时发往 `KolaFlow/miniapp-server` 的 `catalog-updated` `repository_dispatch`。

## 1. 边界

- **只含公开第三方内容**：`catalog/sources.json` 中 `sourceType == "third_party"`、`adapter` 为 `github-repo` 或 `github-release` 的来源；`kolaflow`/`community` 等内部源、会员信息、私有配置、Cookie、TG initData 一律不进入公开产物（生成器硬拒绝）。
- **无密钥、无 GitHub API 配额依赖**：公开产物经 `https://raw.githubusercontent.com/KolaFlow/catalog/main/catalog/dist/`（或 commit SHA 固定路径）静态分发，浏览器直连 CORS `*`，不调用 `api.github.com`（未认证 GitHub REST 限额为 60 次/小时/IP，禁止浏览器按用户调用）。
- **健康观测不覆盖业务版本**：`catalog/health.json` 与 `linkCheck` 仍是独立可变观测通道，不进入 `producer-manifest.json` / `semanticDigest`；纯健康变化只更新 `health.json` 提交，`producer_sha` 保持不变。

## 2. 文件清单与版本绑定

固定源前缀：`https://raw.githubusercontent.com/KolaFlow/catalog/main/catalog/dist/`。当前实测大小（`snapshotVersion` `snap-0beda29dd8d6`）：

| 文件 | 大小（字节） | 是否进 `manifest.files` | 说明 |
|---|---:|---|---|
| `public-release.json` | 348 | 否（轻量指针） | `schemaVersion:1`、`snapshotVersion`、`semanticDigest`、`registryCommit`、`producerManifestSha256`、`producerManifestBytes`；不含时间戳，幂等确定 |
| `producer-manifest.json` | 13,099 | 否（自身） | `schemaVersion:1`、`registryCommit`（输入提交祖先，非自引用提交 SHA）、`semanticDigest`、`snapshotVersion`、`files`（`{sha256, bytes}`） |
| `catalog-index.json` | 40,998 | 是（原有 AUX） | 原有精确键集合不变；`shards[]` 含 `file/sourceId/count/bytes/sha256/part/sourceType` |
| `catalog-*.json`（分片） | 单文件 ≤ 524,288（512 KiB） | 是（原有） | 仅 `approved` 且非 `removed` 行，`rawUrl` 为 https 且符合来源 origin 规则 |
| `authorization.json` | 250,079 | 是（新增可选） | `ids`（规范模块 ID → 精确 `rawUrl`，已剔除墓碑、hold、被折叠旧 ID），非空时附 `heldModuleIds`、`revokedModuleIds`（排序数组） |
| `aliases.json` | — | 是（存在时） | `{"schemaVersion":1,"aliases":{旧ID:规范ID}}`；仅通过 blob 一致性/深度 ≤ 8/无环/非墓碑校验的 active 折叠 |
| `legacy-id-aliases.json` | 94,266 | 是（新增可选） | `{"schemaVersion":1,"aliases":{...}}`；输入表已复制至公开仓 `catalog/legacy-id-aliases.json`（1,483 条全部 `zhiaon:*` → 公开第三方 ID，无私有前缀）。产物经墓碑/hold/缺失过滤并折叠重映射（当前 1,431 条） |
| `source-contract.json` | 42,514 | 是（新增可选） | `{schemaVersion:1, sources:[...]}`，公开 `github-repo`/`github-release` 来源契约，`license == "NONE"` 附既定政策说明；`enabled` 集合严格等于快照分片来源集合，供 URL origin 策略核验 |
| `provenance.json`（dist 内） | 73,689 | 是（新增可选） | 紧凑溯源视图 `{schemaVersion:1, sources, moduleOverrides}`，每项仅保留 `provenanceStatus`（前端与 Worker 只读此字段）；完整审计字段仍见仓库根 `catalog/provenance.json` |
| `catalog-bundle.json` | 1,378,543 | 是（新增可选） | `{v:1, snapshotVersion, shards:[{sourceId, fields, rows, part?}]}`，排除 `official` 与空分片，与服务端 bundle 形状一致 |
| `catalog-meta-bundle.json` | 513,374 | 是（新增可选） | `{v:1, files:{...}}`，含核心 5 个 meta 文件及 `module-icons.json`/`aliases.json`/`provenance.json`（紧凑视图） |
| `module-blobs.json` | — | 是（原有 AUX） | 仅用于镜像折叠 blob 等价性核验，不进入前端列表 |
| `rulesets/dist/ruleset-index.json` | 独立文件 | 否 | 规则集独立产物，不属于 producer manifest |

注意：`catalog/dist` 下**绝不**新增名为 `manifest.json` 的文件（会与服务端 R2 候选 `manifest.json` 混淆）。

### 策略绑定（`SemanticDigest`）

`internal/catalogsync/semantic.go` 在原有 `aliases.json`、`provenance.json`、`icon-overrides.json` 之外新增绑定 `catalog/legacy-id-aliases.json`（缺省省略，存在时必须 `schemaVersion: 1`）。任何策略修改（别名、墓碑、hold、旧 ID 迁移表）都会改变 `semanticDigest` 并推动 `catalog-sync.yml` 进入 `changed=true` 分支，即使分片字节完全不变。

## 3. 生成、校验与发布链

`catalog-sync.yml`（3 小时 cron、`push` 相关输入路径、`workflow_dispatch`）：

1. Go `feeds catalog-sync build` / `verify` / `track-updates` / `build-notes` / `build-icons` 产出 `$OUT`，计算 `semantic-digest.txt`，写入独立 `catalog/health.json`（上限 256 KiB 留余量）。
2. `changed` 判断：除原有 `semantic-digest` 比较外，要求旧 `producer-manifest.json` 已含全部新增可选契约文件和 `public-release.json` 存在，否则首跑强制 `changed=true` 完成迁移。
3. `changed=true` 时依次执行：
   - `python3 scripts/build_public_contract.py --out "$OUT" --registry catalog`
     - 自包含纯标准库校验：严格 JSON（拒重复键、BOM、CRLF、NaN/Infinity、代理项、超 4 MiB）、快照分片 sha256/bytes/512 KiB/27 列字段（`SHARD_FIELDS`）/ID 唯一与归属/`approved`/`rawUrl` 安全与来源 origin（release `https://github.com/<repo>/releases/latest/download/<asset>.sgmodule` 严格校验；repo `raw.githubusercontent.com/<repo>/<branch>/` 无遍历）、来源启用状态与孤立源 `isolated` 门禁、墓碑 `noResurrect` 禁复活、alias 环/深度/冲突边/blob 等价、`converted-hold` 排除、`legacy-id-aliases` 过滤重映射与目标存在性、`status.json` 版本与计数一致、bundle/meta-bundle 体积 ≤ 4 MiB。
   - `python3 scripts/publish_manifest.py --out "$OUT" --registry catalog --commit "$BASE"`（复制 `registry.json`/`authors.json`/`taxonomy.json`，哈希 AUX + 存在的 `OPTIONAL_AUX` + 分片写 `producer-manifest.json`，再写 `public-release.json`）
   - `/tmp/feeds catalog-sync verify catalog/dist` 与 `python3 scripts/build_public_contract.py --out catalog/dist --registry catalog --check` 双重复核后才替换 `catalog/dist` 并提交。
4. 推送前若远端目录业务文件已前进则丢弃旧构建；推送成功且 `changed == "true"` 时继续向 `miniapp-server` 发 `repository_dispatch` `catalog-updated`（含原有失败告警逻辑）。

## 4. 客户端直读与原子切换协议（B2 消费方遵循）

不得按文件名盲信 CDN 返回。`main` 分支 URL 在 CDN 边缘最长缓存 300 秒，加载过程中指针可能被推进（torn/mixed-generation 风险），因此采用“指针 → 清单 → 内容 → 指针复核”的内容寻址闭环：

1. **请求参数**：所有公开请求统一 `fetch(url, { mode: 'cors', credentials: 'omit', cache, redirect: 'error' })`（`redirect:'error'` 不可用时对响应 `resp.url` 校验仍位于可信 `raw.githubusercontent.com/KolaFlow/catalog/` 前缀）。固定可信 origin `https://raw.githubusercontent.com`，禁止携带 Cookie、`Authorization`（QA bearer 不走公开通道）、TG `initData`、用户 ID。
2. **锚定指针**：`cache:'no-cache'` 拉 `public-release.json` → 校验 `schemaVersion===1`、64-hex `producerManifestSha256`、正整数 `producerManifestBytes`（≤ 4 MiB）→ 拉 `producer-manifest.json` → 解析前先比对字节长度与 `SHA-256 === producerManifestSha256`。
3. **构建受 pin 保护的内存 index**：从已按 `manifest.files` 校验的 `catalog-index.json` 克隆一份**仅内存**的 index（不回写仓库 `catalog-index.json`），补齐：
   - `manifestDigest = producerManifestSha256`（64 hex，内容寻址唯一标识业务快照）
   - `generation = 0`（公开静态通道以内容哈希而非 CAS 代次定位版本；`loadCatalog` 末尾 `latest.manifestDigest === digest && latest.generation === index.generation` 因此自洽）
   - `bundleSha256 = manifest.files['catalog-bundle.json'].sha256`、`metaBundleSha256 = manifest.files['catalog-meta-bundle.json'].sha256`
   - `metaFiles`：从 `manifest.files` 中提取各 meta 文件名对应的 `sha256`
   - `moduleAliases`：拉取并校验 `aliases.json` 后的 `aliases` 对象
   - `legacyAliases`：拉取并校验 `legacy-id-aliases.json` 后的 `aliases` 对象
   - `heldModuleIds` / `revokedModuleIds`：拉取并校验 `authorization.json` 后取得
4. **逐文件校验后才解析 JSON**：适配器实现 `catalog-core.js` 的 `get(url, expectedSha256)` 接口时，把 `/catalog/index` → `catalog-index.json`、`/catalog/bundle?digest=...` → `catalog-bundle.json`、`/catalog/meta-bundle?digest=...` → `catalog-meta-bundle.json`、`/catalog/meta/<file>?digest=...` → `<file>`、`/catalog/sources/<sid>?part=N&digest=...` → 对应 `index.shards` 条目的 `file` 映射到 `dist/` 固定文件名（严格拒绝 `..`/斜杠等路径逃逸）。每次响应必须先核对：
   - 文件名在 `manifest.files` 白名单中（不允许未清单化的拼接文件）；
   - 字节数 == `manifest.files[name].bytes` 且 ≤ 上限；
   - 响应字节 `SHA-256` == `manifest.files[name].sha256`（分片还需与 `index.shards[].sha256` 相等，`get` 的第二参数 `expectedSha256` 即传入该值）。随后再 `JSON.parse`。
5. **结束复核与原子落盘**：`loadCatalog` 内部会调用 `get('/catalog/version')`。适配器的 `/catalog/version` 处理必须重新以 `cache:'no-cache'` 拉取 `public-release.json` 并返回 `{manifestDigest: ptr.producerManifestSha256, generation: 0, snapshotVersion: ptr.snapshotVersion}`；若与步骤 2 的 `producerManifestSha256` 不一致，抛 `Error('catalog generation changed')`，外层整体重试一次。全部通过后才以独立缓存键/版本（如 IndexedDB store key `public:catalog:v1`）原子替换上一份已验证快照。旧服务端缓存键（如 `ext:catalog:v5`）绝不误作新公开目录缓存。
6. **探测、退避与缓存回退**：
   - 版本探测：对 `public-release.json` 发 `cache:'no-cache'` GET（可记录 `ETag` 并带 `If-None-Match`，304 表示无变化；Raw 已实测支持 ETag/304）。前台可见时周期探测（如 60s 起、失败指数退避至 300s，`document.hidden` 暂停，`visibilitychange`/`pageshow` 恢复立即探测），并发去重（单飞 Promise/运行中布尔守卫）。
   - 身份切换隔离：公开数据本身与身份无关，但 IndexedDB 缓存读写与内存 feed 更新需防止旧异步结果覆盖切号后状态（沿用 request 序号/`ownerEpoch`）；公开请求不得携带身份信息。
   - 断网/弱网回退：优先展示最近一次**已验证通过**的缓存并标记 `stale: true`（更新页与横幅展示陈旧状态），网络恢复后原子替换；绝不使用未过哈希/来源校验的缓存，也不静默回退后端 `/catalog/*`。撤销（墓碑）与 `converted-hold`（held）过滤在渲染/消费侧每次生效，陈旧缓存不得复活已撤销模块或绕过授权门禁（受保护安装/复制仍由后端 `/ext-*` 独立核验当前策略）。
7. **普通公开浏览零后端 `/catalog/*`**：前端正常公开浏览（Pages、TG 公开目录、普通 Web）不得请求后端 `/catalog/index`、`/catalog/version`、`/catalog/bundle`、`/catalog/meta*`、`/catalog/sources/*`、`/catalog/health`（更新/健康信息从已验证 `status.json`、`changelog.json`、`module-notes.json`、`dead-links.json`、`module-icons.json` meta 获取）；`/me`、`/auth`、`/detail/*` 会员私有内容、`/ext-config`、`/ext-copy`、`/ext-install` 继续走服务端授权，绝不改成信任客户端传来的任意 URL。

## 5. 可用性、CDN 与限制实测

2026-12-31 经本地代理实测 GitHub Raw：

- 响应头：`cache-control: max-age=300`（CDN 边缘缓存 5 分钟）、`etag`、`access-control-allow-origin: *`。跨源（Pages `kolaflow.github.io`、普通 Web、Telegram WebView）无需 Cookie 即可 CORS 读取。
- 条件请求：`If-None-Match` 命中返回 HTTP `304`，实测约 0.27 s 返回、0 字节正文。
- 延迟样本：`producer-manifest.json`（原 12,301 B）TTFB/总耗时约 0.57 s / 0.66 s；单分片 `catalog-fmz200-p1.json`（523,754 B）约 0.67 s（约 784 KB/s，代理环境下样本，非 SLA 承诺）。
- 体积预算：单分片 ≤ 512 KiB；契约单文件与 bundle/meta-bundle ≤ 4 MiB（当前 bundle 1.38 MB，远低于 GitHub Raw 大文件限制）；版本探测只拉 348 B 指针（条件命中 304），避免每轮全量重拉数 MB 数据库。
- 风险：GitHub Raw/CDN 故障或缓存窗口内新旧文件交错（由第 4 节 sha256 + 指针复核闭环拦截并整体重试，不拼接代次）。回滚方式：本仓 revert 对应 catalog PR（`producer-manifest.json` 与 `public-release.json` 同步回到上一版，`OPTIONAL_AUX` 向后兼容，旧消费者不读新文件）；已切直读的前端 revert 对应 miniapp PR 并重新运行 `pnpm run build` 恢复构建产物即可，无需动线上私有存储或预算。

## 6. 合并顺序前置条件

- miniapp-server 侧须先合并 `data_candidate.OPTIONAL_AUX` 扩展（兼容新增可选文件名，包含本契约文件集合），否则其 `validate_producer` 的严格文件集等式会拒绝含新增可选文件的 `producer-manifest.json`。对应兼容 PR 与本 PR 互链。
- 消费方前端（miniapp B2 PR）在本 PR 合并前保持 Draft，测试用 pinned 本地快照/拦截的 `raw.githubusercontent.com` 响应验证；合并顺序与冲突重建要求见各 PR 说明与交付总报告。
