package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KolaFlow/catalog/internal/contract"
	"github.com/KolaFlow/catalog/internal/drift"
	"github.com/KolaFlow/catalog/internal/health"
	"github.com/KolaFlow/catalog/internal/ledger"
	"github.com/KolaFlow/catalog/internal/manifest"
	"github.com/KolaFlow/catalog/internal/mtprotodc"
	"github.com/KolaFlow/catalog/internal/publisher"
	"github.com/KolaFlow/catalog/internal/semdiff"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func buildContractRun(args []string) error {
	flags := flag.NewFlagSet("build-contract", flag.ExitOnError)
	outDir := flags.String("out", "", "快照输出目录（如 catalog/dist）")
	registryDir := flags.String("registry", "catalog", "公开目录注册表目录")
	check := flags.Bool("check", false, "仅校验现有产物与发布指针，不写盘")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *outDir == "" {
		return errors.New("缺少 --out")
	}
	summary, err := contract.Run(*outDir, *registryDir, *check)
	if err != nil {
		return err
	}
	status := "written"
	if *check {
		status = "ok"
	}
	raw, _ := json.Marshal(map[string]any{
		"status":          status,
		"snapshotVersion": summary.SnapshotVersion,
		"modules":         summary.Modules,
		"sources":         summary.Sources,
		"authorizedIds":   summary.AuthorizedIDs,
		"heldModuleIds":   summary.HeldModuleIDs,
		"revokedIds":      summary.RevokedModuleIDs,
		"moduleAliases":   summary.ModuleAliases,
		"legacyAliases":   summary.LegacyAliases,
		"metaFiles":       summary.MetaFiles,
		"bundleBytes":     summary.BundleBytes,
		"metaBundleBytes": summary.MetaBundleBytes,
	})
	fmt.Println(string(raw))
	return nil
}

func publishManifestRun(args []string) error {
	flags := flag.NewFlagSet("publish-manifest", flag.ExitOnError)
	outDir := flags.String("out", "", "快照输出目录（必填）")
	registryDir := flags.String("registry", "catalog", "注册表目录")
	commit := flags.String("commit", "", "输入注册表 commit SHA（必填）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *outDir == "" || *commit == "" {
		return errors.New("缺少 --out 或 --commit")
	}
	sha, err := manifest.Build(*outDir, *registryDir, *commit)
	if err != nil {
		return err
	}
	fmt.Println(sha)
	return nil
}

func updateHealthRun(args []string) error {
	flags := flag.NewFlagSet("update-health", flag.ExitOnError)
	mode := flags.String("mode", "", "合并模式：sync / link-check / ruleset")
	healthFile := flags.String("health-file", "catalog/health.json", "健康通道文件路径")
	statusFile := flags.String("status-file", "", "输入 status.json 路径（必填）")
	deadLinksFile := flags.String("dead-links-file", "", "输入 dead-links.json 路径（可选）")
	auditFile := flags.String("audit-file", "", "输入 catalog-audit.json 路径（sync 模式可选）")
	semanticSkip := flags.Bool("semantic-skip", true, "仅时间戳变化时跳过写入")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *mode == "" || *statusFile == "" {
		return errors.New("缺少 --mode 或 --status-file")
	}
	res, err := health.Merge(health.MergeOptions{
		Mode:          *mode,
		HealthFile:    *healthFile,
		StatusFile:    *statusFile,
		DeadLinksFile: *deadLinksFile,
		AuditFile:     *auditFile,
		SemanticSkip:  *semanticSkip,
	})
	if err != nil {
		return err
	}
	fmt.Printf("update-health: mode=%s changed=%v semanticChanged=%v", *mode, res.Changed, res.SemanticChanged)
	if res.SkippedReason != "" {
		fmt.Printf(" reason=%s", res.SkippedReason)
	}
	fmt.Println()
	return nil
}

func reportDriftRun(args []string) error {
	flags := flag.NewFlagSet("report-drift", flag.ExitOnError)
	healthFile := flags.String("health-file", "catalog/health.json", "健康通道 JSON 路径")
	repo := flags.String("repo", os.Getenv("GITHUB_REPOSITORY"), "目标仓库（默认 GITHUB_REPOSITORY）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 1 {
		*healthFile = flags.Arg(0)
	}
	raw, err := os.ReadFile(*healthFile)
	if err != nil {
		return err
	}
	n, err := drift.Report(context.Background(), raw, drift.Options{
		Repository: *repo,
		Token:      os.Getenv("GITHUB_TOKEN"),
	})
	if err != nil {
		return err
	}
	fmt.Printf("Catalog drift issues created: %d\n", n)
	return nil
}

func buildLedgerRun(args []string) error {
	flags := flag.NewFlagSet("build-ledger", flag.ExitOnError)
	sources := flags.String("sources", "catalog/sources.json", "来源清单")
	prov := flags.String("provenance", "catalog/provenance.json", "出处记录")
	distDir := flags.String("dist-dir", "catalog/dist", "分片目录")
	out := flags.String("out", "", "完整账本输出路径")
	exportHold := flags.String("export-converted-hold", "", "可选：导出 converted-hold 清单路径")
	baseline := flags.String("baseline-commit", "", "可选：基线 commit SHA")
	if err := flags.Parse(args); err != nil {
		return err
	}
	base := strings.TrimSpace(*baseline)
	if base == "" {
		base, _ = ledger.GitHead(repoRoot())
	}
	l, err := ledger.Build(*sources, *prov, *distDir, base)
	if err != nil {
		return err
	}
	outPath := *out
	if outPath == "" && *exportHold == "" {
		outPath = "catalog/provenance-ledger.json"
	}
	if outPath != "" {
		if err := writePrettyJSON(outPath, l); err != nil {
			return err
		}
	}
	if *exportHold != "" {
		if err := writePrettyJSON(*exportHold, ledger.ExportConvertedHold(l)); err != nil {
			return err
		}
	}
	fmt.Printf("Ledger built: %d modules, %d sources, %d converted-hold\n",
		l.TotalModules, l.TotalSources, l.ConvertedHoldCount)
	return nil
}

func dcMetaRun(args []string) error {
	flags := flag.NewFlagSet("dc-meta", flag.ExitOnError)
	in := flags.String("in", "dc/mtproto-dc-config.json", "规范化 DC 表路径")
	prev := flags.String("prev", "", "可选：上一版 DC 表路径，用于语义差异比较")
	out := flags.String("out", "dc/meta.json", "dc/meta.json 输出路径")
	genSHA := flags.String("generator-commit", "", "生成器 commit SHA")
	repo := flags.String("repo", os.Getenv("GITHUB_REPOSITORY"), "仓库名")
	runID := flags.String("run-id", os.Getenv("GITHUB_RUN_ID"), "Actions run ID")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cfg, err := mtprotodc.Load(*in)
	if err != nil {
		return err
	}
	if *prev != "" {
		if prevCfg, err := mtprotodc.Load(*prev); err == nil {
			if mtprotodc.SemanticEqual(prevCfg, cfg) {
				fmt.Println("changed=false reason=semantic-noop")
				return nil
			}
		}
	}
	meta := mtprotodc.BuildMeta(cfg, mtprotodc.MetaOptions{
		GeneratorCommit: *genSHA,
		Repository:      *repo,
		RunID:           *runID,
		Now:             time.Now().UTC(),
	})
	if err := mtprotodc.WriteMeta(*out, meta); err != nil {
		return err
	}
	fmt.Printf("changed=true endpoints=%d ipv4=%d ipv6=%d\n", meta.Endpoints, meta.IPv4, meta.IPv6)
	return nil
}

func semdiffRun(args []string) error {
	flags := flag.NewFlagSet("semdiff", flag.ExitOnError)
	prevPath := flags.String("prev", "", "上一版 JSON 文件")
	currPath := flags.String("curr", "", "当前版 JSON 文件")
	ignoreCSV := flags.String("ignore", "", "可选：逗号分隔的忽略字段名（留空使用默认易变字段）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *prevPath == "" || *currPath == "" {
		return errors.New("缺少 --prev 或 --curr")
	}
	prevRaw, err := os.ReadFile(*prevPath)
	if err != nil {
		return err
	}
	currRaw, err := os.ReadFile(*currPath)
	if err != nil {
		return err
	}
	var ignore []string
	if *ignoreCSV != "" {
		for _, p := range strings.Split(*ignoreCSV, ",") {
			if t := strings.TrimSpace(p); t != "" {
				ignore = append(ignore, t)
			}
		}
	}
	res, err := semdiff.CompareJSONBytes(prevRaw, currRaw, ignore...)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(res)
	fmt.Println(string(raw))
	return nil
}

func publishRun(args []string) error {
	flags := flag.NewFlagSet("publish", flag.ExitOnError)
	target := flags.String("target", "git", "发布目标：git / pages / release")
	branch := flags.String("branch", "data", "git 目标分支")
	remote := flags.String("remote", "origin", "git 远端名")
	repoURL := flags.String("repo-url", "", "可选：直接指定 git repo URL")
	bootstrap := flags.Bool("bootstrap-orphan", true, "远端分支不存在时创建 Orphan 分支")
	message := flags.String("message", "", "提交说明或发布说明（必填）")
	tag := flags.String("tag", "", "可选：Release 标签")
	stageDir := flags.String("stage-dir", "", "pages/release dry-run 暂存目录")
	dryRun := flags.Bool("dry-run", false, "pages/release 仅生成 manifest 不实际部署")
	var fileSpecs stringSliceFlag
	var deleteDirs stringSliceFlag
	flags.Var(&fileSpecs, "file", "SRC=DEST（可重复）")
	flags.Var(&deleteDirs, "delete-dir", "发布前清理的目标目录（可重复）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *message == "" {
		return errors.New("缺少 --message")
	}
	var files []publisher.ArtifactFile
	for _, spec := range fileSpecs {
		src, dest, ok := strings.Cut(spec, "=")
		if !ok || src == "" || dest == "" {
			return fmt.Errorf("--file 期望 SRC=DEST，收到：%q", spec)
		}
		files = append(files, publisher.ArtifactFile{Src: src, Dest: dest})
	}
	set := publisher.ArtifactSet{
		Files:      files,
		DeleteDirs: deleteDirs,
		Message:    *message,
		Tag:        *tag,
	}

	var pub publisher.Publisher
	switch *target {
	case "git":
		pub = &publisher.GitPublisher{
			RepoURL:         *repoURL,
			Remote:          *remote,
			Branch:          *branch,
			BootstrapOrphan: *bootstrap,
			MaxAttempts:     3,
			RetryDelay:      2 * time.Second,
		}
	case "pages":
		pub = &publisher.PagesPublisher{StageDir: *stageDir, DryRun: *dryRun}
	case "release":
		pub = &publisher.ReleasePublisher{StageDir: *stageDir, DryRun: *dryRun}
	default:
		return fmt.Errorf("未知发布目标：%q", *target)
	}
	res, err := pub.Publish(context.Background(), set)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(res)
	fmt.Println(string(raw))
	return nil
}

func writePrettyJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(buf.String()), 0o644)
}
