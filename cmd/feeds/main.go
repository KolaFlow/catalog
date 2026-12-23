// Command feeds provides the standalone upstream sync and health-check tools
// for KolaFlow/catalog. It has zero third-party Go dependencies.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KolaFlow/catalog/internal/catalogmeta"
	"github.com/KolaFlow/catalog/internal/catalogsync"
	"github.com/KolaFlow/catalog/internal/dcsource"
	"github.com/KolaFlow/catalog/internal/mtprotodc"
	"github.com/KolaFlow/catalog/internal/ruleset"
	"github.com/KolaFlow/catalog/internal/surgelog"
	"github.com/KolaFlow/catalog/internal/upstream"
)

type exitError struct {
	code int
	err  error
}

func (e exitError) Error() string { return e.err.Error() }

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "normalize-dc":
		err = mtprotodc.Run(args, os.Stdout)
	case "dc-verify":
		err = dcVerifyRun(args)
	case "dc-source-health":
		err = dcSourceHealthRun(args)
	case "surge-beta-watch":
		err = surgeBetaWatchRun(args)
	case "ruleset-health":
		err = rulesetHealthRun(args)
	case "upstream-watch":
		err = upstreamWatchRun(args)
	case "track-updates":
		err = trackUpdatesRun(args)
	case "check-script-links":
		err = checkScriptLinksRun(args)
	case "catalog-sync":
		err = catalogSyncRun(args)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "未知子命令：%s\n\n", cmd)
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
		var ee exitError
		if errors.As(err, &ee) {
			os.Exit(ee.code)
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `用法：feeds <子命令> [参数]

子命令：
  normalize-dc      规整 MTProto DC 表（IPv6 归一、去重）并做发布前体检
  dc-verify         比对本地 DC 表与远端 URL 或另一份文件
  dc-source-health  探测三个 DC 表来源并做交叉核对与漂移检查
  surge-beta-watch  抓取 Surge 官方 Beta 频道增量并追加到留档 Markdown
  ruleset-health      基于基线文件检查外部规则集可用性与条目数漂移
  upstream-watch      采集上游模块内容指纹并比对基线
  track-updates       对比目录快照与分节指纹，更新 status.json 和 changelog.json
  check-script-links  并发只读探测外链脚本可用性，更新 status.json 的 linkCheck
  catalog-sync        纯 Go 构建或校验多源分片目录快照（build / verify）`)
}

func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}

func dcSourceHealthRun(args []string) error {
	flags := flag.NewFlagSet("dc-source-health", flag.ExitOnError)
	out := flags.String("out", "", "失败项写到这个文件")
	repoTable := flags.String("repo-table", "dc/mtproto-dc-config.json", "仓库里的已发布 DC 表")
	baselinePath := flags.String("baseline", "", "7 天前的 DC 表，用于端点漂移检查；留空跳过")
	if err := flags.Parse(args); err != nil {
		return err
	}

	local, err := os.ReadFile(*repoTable)
	if err != nil {
		return fmt.Errorf("读取仓库 DC 表 %s 失败：%w", *repoTable, err)
	}
	var baseline []byte
	if *baselinePath != "" {
		baseline, err = os.ReadFile(*baselinePath)
		if err != nil {
			return fmt.Errorf("读取基线 DC 表 %s 失败：%w", *baselinePath, err)
		}
	}
	result := dcsource.Run(dcsource.Options{RepoTable: local, Baseline: baseline})
	fmt.Print(result.Render())
	problems := result.Problems()
	if len(problems) == 0 {
		return nil
	}
	if *out != "" {
		if err := os.WriteFile(*out, []byte(strings.Join(problems, "\n")), 0o644); err != nil {
			return err
		}
	}
	return fmt.Errorf("%d 个 DC 源有问题", len(problems))
}

func dcVerifyRun(args []string) error {
	flags := flag.NewFlagSet("dc-verify", flag.ExitOnError)
	local := flags.String("local", "dc/mtproto-dc-config.json", "本地 DC 表")
	url := flags.String("url", "", "远端 raw URL（与 --file 二选一）")
	file := flags.String("file", "", "另一份本地表（与 --url 二选一）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if (*url == "") == (*file == "") {
		return errors.New("--url 与 --file 必须二选一")
	}

	localBytes, err := os.ReadFile(*local)
	if err != nil {
		return fmt.Errorf("读取本地 DC 表 %s 失败：%w", *local, err)
	}
	if *file != "" {
		remote, err := os.ReadFile(*file)
		if err != nil {
			return fmt.Errorf("读取 %s 失败：%w", *file, err)
		}
		if err := dcsource.VerifyBytes(localBytes, remote); err != nil {
			return err
		}
		fmt.Println("两份 DC 表一致")
		return nil
	}
	if err := dcsource.VerifyURL(nil, localBytes, *url); err != nil {
		return err
	}
	fmt.Println("远端与仓库 DC 表一致")
	return nil
}

func surgeBetaWatchRun(args []string) error {
	flags := flag.NewFlagSet("surge-beta-watch", flag.ExitOnError)
	archive := flags.String("archive", "surge-logs/beta.md", "Surge Beta 留档 Markdown")
	out := flags.String("out", "", "输出本次增量摘要到文件")
	feedFile := flags.String("feed-file", "", "复用已抓取的 Telegram 频道 HTML（离线验证）")
	dryRun := flags.Bool("dry-run", false, "只计算增量，不写留档")
	if err := flags.Parse(args); err != nil {
		return err
	}

	raw, err := os.ReadFile(*archive)
	if err != nil {
		return fmt.Errorf("读取 Beta 留档失败：%w", err)
	}
	lastSeen, err := surgelog.ParseBetaLastSeen(string(raw))
	if err != nil {
		return err
	}

	var posts []surgelog.BetaPost
	if *feedFile != "" {
		feed, err := os.ReadFile(*feedFile)
		if err != nil {
			return fmt.Errorf("读取频道 HTML 失败：%w", err)
		}
		posts = surgelog.ParseTelegramFeed(string(feed), 0)
	} else {
		posts, err = surgelog.FetchBetaSince(surgelog.DefaultClient(), lastSeen)
		if err != nil {
			return fmt.Errorf("抓取 Surge Beta 频道失败：%w", err)
		}
	}

	updated, next, added, err := surgelog.AppendBetaArchive(string(raw), posts)
	if err != nil {
		return err
	}
	fresh := surgelog.NewBetaPosts(posts, lastSeen)
	lines := surgelog.BetaDigestLines(fresh)
	if *out != "" {
		text := ""
		if len(lines) > 0 {
			text = strings.Join(lines, "\n") + "\n"
		}
		if err := os.WriteFile(*out, []byte(text), 0o644); err != nil {
			return err
		}
	}
	if added == 0 {
		fmt.Printf("没有新的 Surge Beta 消息（last-seen %d）\n", lastSeen)
		return nil
	}
	for _, line := range lines {
		fmt.Println(line)
	}
	if *dryRun {
		fmt.Printf("发现 %d 条新消息（dry-run，未写留档）\n", added)
		return nil
	}
	if err := os.WriteFile(*archive, []byte(updated), 0o644); err != nil {
		return fmt.Errorf("写入 Beta 留档失败：%w", err)
	}
	fmt.Printf("已追加 %d 条消息，last-seen %d → %d\n", added, lastSeen, next)
	return nil
}

func rulesetHealthRun(args []string) error {
	base := repoRoot()
	flags := flag.NewFlagSet("ruleset-health", flag.ExitOnError)
	update := flags.Bool("update-baseline", false, "写回基线文件")
	threshold := flags.Float64("threshold", 0.4, "条目数漂移阈值（默认只对下跌判失败）")
	failOnGrowth := flags.Bool("fail-on-growth", false, "条目数增长超过阈值也判失败（默认只提示）")
	profileDir := flags.String("profile-dir", "", "可选配置目录；留空时直接检查 baseline.json 中的所有 URL")
	baseline := flags.String("baseline", filepath.Join(base, "rulesets", "baseline.json"), "基线文件")
	out := flags.String("out", "/tmp/ruleset-health.txt", "失败时的问题清单")
	if err := flags.Parse(args); err != nil {
		return err
	}

	problems, err := ruleset.Run(ruleset.Options{
		ProfileDir:     *profileDir,
		BaselinePath:   *baseline,
		Threshold:      *threshold,
		FailOnGrowth:   *failOnGrowth,
		UpdateBaseline: *update,
		OutputPath:     *out,
	})
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("发现 %d 个规则集问题", len(problems))
	}
	return nil
}

func upstreamWatchRun(args []string) error {
	base := repoRoot()
	flags := flag.NewFlagSet("upstream-watch", flag.ExitOnError)
	update := flags.Bool("update-baseline", false, "把本次采集写回基线")
	failOnChange := flags.Bool("fail-on-change", false, "有实质变更时以退出码 1 结束")
	selfTest := flags.Bool("self-test", false, "用内置夹具自检判定与报告，不访问网络")
	baseURL := flags.String("base-url", upstream.DefaultBaseURL, "上游 contents API 基址")
	baseline := flags.String("baseline", filepath.Join(base, "rulesets", "upstream-baseline.json"), "人工核定基线")
	modulesDir := flags.String("modules-dir", "", "可选本地模块目录；留空时仅比对上游内容指纹")
	out := flags.String("out", "", "另存一份文本报告到指定路径")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *selfTest {
		if err := upstream.SelfTest(); err != nil {
			return err
		}
		fmt.Println("上游哨兵自检通过")
		return nil
	}

	result, err := upstream.Run(upstream.Options{
		BaseURL:        *baseURL,
		Token:          os.Getenv("GITHUB_TOKEN"),
		ModulesDir:     *modulesDir,
		BaselinePath:   *baseline,
		Out:            *out,
		UpdateBaseline: *update,
	})
	if err != nil {
		return exitError{code: 2, err: err}
	}
	if len(result.Failures) > 0 {
		return exitError{code: 2, err: fmt.Errorf("采集失败 %d 个模块：%s", len(result.Failures), result.Failures[0])}
	}
	if *failOnChange && len(result.Changes) > 0 {
		return exitError{code: 1, err: fmt.Errorf("发现 %d 处实质变更", len(result.Changes))}
	}
	return nil
}

func trackUpdatesRun(args []string) error {
	flags := flag.NewFlagSet("track-updates", flag.ExitOnError)
	outDir := flags.String("out-dir", "", "新快照目录（必填）")
	prevDir := flags.String("prev-dir", "", "上一版快照目录（可选）")
	metaFile := flags.String("meta-file", "", "新分节指纹 JSON（可选）")
	prevMetaFile := flags.String("prev-meta-file", "", "上一版分节指纹 JSON（可选）")
	enrichCommits := flags.Bool("enrich-commits", false, "为新增/更新事件补充作者仓库 commit 时间、说明与 Diff 链接")
	maxCommits := flags.Int("max-commits", 40, "单轮最多查询的 commit 数量（防止耗尽 API 限速）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *outDir == "" {
		return errors.New("缺少 --out-dir")
	}
	res, err := catalogmeta.TrackUpdates(catalogmeta.TrackOptions{
		OutDir:       *outDir,
		PrevDir:      *prevDir,
		MetaFile:     *metaFile,
		PrevMetaFile: *prevMetaFile,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Updated status.json & changelog.json: +%d ~%d -%d (kept %d events)\n",
		res.Added, res.Updated, res.Removed, res.Kept)
	if *enrichCommits {
		n, err := catalogmeta.EnrichChangelogCommits(
			filepath.Join(*outDir, "changelog.json"),
			os.Getenv("GITHUB_TOKEN"),
			*maxCommits,
			nil,
		)
		if err != nil {
			fmt.Fprintf(os.Stderr, "警告：补充 commit 信息失败：%v\n", err)
		} else {
			fmt.Printf("Enriched %d changelog events with author commit metadata\n", n)
		}
	}
	return nil
}

func checkScriptLinksRun(args []string) error {
	flags := flag.NewFlagSet("check-script-links", flag.ExitOnError)
	urlsFile := flags.String("urls-file", "", "包含 scriptUrls 的 JSON 文件（必填）")
	statusFile := flags.String("status-file", "catalog/dist/status.json", "待更新的 status.json")
	workers := flags.Int("workers", 16, "并发数")
	timeoutSec := flags.Int("timeout", 10, "单次请求超时秒数")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *urlsFile == "" {
		return errors.New("缺少 --urls-file")
	}
	res, err := catalogmeta.CheckScriptLinks(catalogmeta.LinkCheckOptions{
		URLsFile:   *urlsFile,
		StatusFile: *statusFile,
		Workers:    *workers,
		Timeout:    time.Duration(*timeoutSec) * time.Second,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Probed %d script URLs: ok=%d dead=%d unknown=%d\n",
		res.Probed, res.OK, res.Dead, res.Unknown)
	return nil
}

func catalogSyncRun(args []string) error {
	if len(args) == 0 {
		return errors.New("用法：feeds catalog-sync <build|verify> [参数]")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "verify":
		if len(rest) != 1 {
			return errors.New("用法：feeds catalog-sync verify <snapshot-dir>")
		}
		idx, err := catalogsync.VerifySnapshot(rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("verified %s (%d modules across %d sources)\n",
			idx.SnapshotVersion, idx.Summary.TotalModules, idx.Summary.TotalSources)
		return nil
	case "build":
		flags := flag.NewFlagSet("catalog-sync build", flag.ExitOnError)
		taxonomy := flags.String("taxonomy", "catalog/taxonomy.json", "分类配置")
		sources := flags.String("sources", "catalog/sources.json", "来源清单")
		outDir := flags.String("out", "", "输出目录（必填）")
		prevDir := flags.String("previous-dir", "", "上一版快照目录（用于单源失败回退）")
		cacheFile := flags.String("cache-file", "", "增量 blob 缓存 JSON")
		metaOut := flags.String("meta-out", "", "输出分节指纹与外链脚本 URL JSON")
		tokenEnv := flags.String("token-env", "GITHUB_TOKEN", "读取 GitHub Token 的环境变量名")
		workers := flags.Int("workers", 12, "并发拉取数")
		verbose := flags.Bool("verbose", false, "输出每个源的进度")
		if err := flags.Parse(rest); err != nil {
			return err
		}
		if *outDir == "" {
			return errors.New("缺少 --out")
		}
		token := ""
		if *tokenEnv != "" {
			token = os.Getenv(*tokenEnv)
		}
		idx, err := catalogsync.BuildSnapshot(catalogsync.BuildOptions{
			TaxonomyPath: *taxonomy,
			SourcesPath:  *sources,
			OutDir:       *outDir,
			PreviousDir:  *prevDir,
			CacheFile:    *cacheFile,
			MetaOut:      *metaOut,
			Token:        token,
			Workers:      *workers,
			Verbose:      *verbose,
		})
		if err != nil {
			return err
		}
		if _, err := catalogsync.VerifySnapshot(*outDir); err != nil {
			return err
		}
		fmt.Printf("built %s (%d modules, %d sources, %d unmapped, %d fallbacks)\n",
			idx.SnapshotVersion, idx.Summary.TotalModules, idx.Summary.TotalSources,
			idx.Summary.UnmappedCount, len(idx.Summary.FallbackSources))
		return nil
	default:
		return fmt.Errorf("未知 catalog-sync 子命令：%s（支持 build / verify）", sub)
	}
}
