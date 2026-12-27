# KolaFlow/catalog

KolaFlow 开源上游同步仓库：集中维护需要定期拉取上游更新、规整与体检的公开数据产物，与私有业务仓（`miniapp-server`、`ops`）解耦。

> **设计原则**：零外部 secret、最小 GitHub Actions 权限、不存储私有审核状态/凭据、不镜像未经许可的第三方模块原文。

## 目录结构

```text
.
├── .github/
│   ├── actions/setup-cached-go/  # Go 安装与构建缓存
│   ├── scripts/upstream-report.sh
│   ├── upstreams.tsv             # 上游仓库清单
│   ├── upstreams-baseline.tsv    # 上游仓库提交基线
│   └── workflows/                # 定时同步与 CI 工作流
├── cmd/feeds/                    # 精简 CLI 工具（零第三方 Go 依赖）
├── internal/                     # mtprotodc / dcsource / surgelog / ruleset / upstream
├── catalog/                      # 多源目录公开源清单、分类与索引产物（仅元数据，不含原文）
│   ├── sources.json
│   ├── taxonomy.json
│   └── dist/
│       ├── catalog-index.json    # 分片总索引
│       ├── status.json           # 最近一次同步/检查状态汇总（类似更新日志顶部状态卡）
│       └── changelog.json        # 模块新增/更新/移除元数据变动时间线（不含原文）
├── scripts/catalog/              # catalog_sync.py（剥离私有适配器）
├── dc/                           # MTProto DC 表（每日更新）
├── surge-logs/                   # Surge 官方 Beta 频道留档（每日更新）
└── rulesets/                     # 外部规则集与上游指纹基线
```

## 已迁入任务

| 工作流 | 频率 | 产出 / 作用 |
| --- | --- | --- |
| `catalog-sync.yml` | 每 3 小时 `23 */3 * * *` (UTC) 及目录输入变更时 | 抓取 `catalog/sources.json` 登记的第三方公开仓库元数据，生成分片索引至 `catalog/dist/`（不含原文） |
| `mtproto-dc-publish.yml` | 每日 `17 19 * * *` (UTC) | 抓取并规整 Telegram MTProto DC 表至 `dc/mtproto-dc-config.json` 与 `dc/meta.json` |
| `surge-beta.yml` | 每日 `10 1 * * *` (UTC) | 同步 `@SurgeTestFlightFeed` 增量至 `surge-logs/beta.md` |
| `ruleset-health.yml` | 每月 1/15 日 `30 1 1,15 * *` (UTC) | 检查 `rulesets/baseline.json` 中的规则集与 3 个公开 DC 源可用性 |
| `upstream-watch.yml` | 每周一 `0 2 * * 1` (UTC) | 监测上游模块内容指纹与仓库提交变更，汇总到本仓 Issue |

目录同步将 `catalog/aliases.json` 和 `catalog/provenance.json` 与来源、作者及分类一起作为业务输入。即使上游分片没变，仅修改别名、墓碑或出处状态也会更新业务摘要并发布新 manifest，供消费端按同一提交读取。只调整 JSON 空白或对象键顺序不会触发业务发布。`catalog/health.json` 仍走独立健康通道。

### 来源变更的隔离与补证

目录同步通过 `--previous-health catalog/health.json` 读取上次成功记录。只有以下两类确认过的变更会在本仓自动生成补证工单。

- 来源的默认分支改变。按实际仓库和配置分支保存首次成功观测值，允许有意跟踪非默认分支。发现变化时，即使旧分支仍可读，也不会自动改用新分支。
- 设有 `paths` 的来源在范围外新增 `.sgmodule`。只比较两次完整 Git 树的路径，跳过明确的 `exclude` 和原来就不在范围内的文件，不下载越界文件。若没有可用历史记录，首次成功同步建立基线。

异常来源沿用已验证分片。没有历史分片，或旧分片中的地址已经超出当前登记的仓库、分支或路径范围时，单独隔离这个来源。健康来源仍可更新。查询失败或 Git 树被截断时保留旧值并记录健康异常，不推断分支改名或模块删除。隔离期间不会移动成功基线。上游恢复，或核实后更新注册表中的分支、收录范围或排除项，后续轮次可自动恢复。

补证任务仅在主分支出现上述证据时运行，单独取得本仓工单写权限。同一来源和原因有未关闭工单时不重复开单，已关闭的同一证据也不会重报。持续异常遇到开单失败时，下一轮使用同一基线重试。工单仅含路径样本或分支名。关闭工单不会改变收录规则，也不会替换线上分片。

## 本地运行

```bash
go test ./...
go build -o /tmp/feeds ./cmd/feeds
/tmp/feeds --help
```

## Git 对象格式

本仓库使用 **SHA-256** 对象哈希格式（64 位 commit ID）。下游脚本校验本仓提交 SHA 时请使用 `^[0-9a-f]{64}$` 或 `^[0-9a-f]{40,64}$`。

## 许可证与声明

- 本仓库自编的同步脚本、工具代码与数据结构采用 [MIT License](./LICENSE)。
- 仓库中引用的第三方上游元数据、规则集链接、频道原文与 DC 数据版权均归各自原作者或官方机构所有。
