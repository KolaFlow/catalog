// Command catalog is the unified Cobra CLI for KolaFlow/catalog.
// It shares structured logging (log/slog), concurrency limits, HTTP pooling,
// rate limiting, ETag caching, pprof profiling, and error handling across all
// 10 subcommands:
//
//	sync, reconcile, deduplicate, validate, health,
//	rulesets, mtproto, build, diff, publish
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"time"

	"github.com/KolaFlow/catalog/internal/catalogmeta"
	"github.com/KolaFlow/catalog/internal/catalogsync"
	"github.com/KolaFlow/catalog/internal/contract"
	"github.com/KolaFlow/catalog/internal/dcsource"
	"github.com/KolaFlow/catalog/internal/drift"
	"github.com/KolaFlow/catalog/internal/health"
	"github.com/KolaFlow/catalog/internal/ledger"
	"github.com/KolaFlow/catalog/internal/manifest"
	"github.com/KolaFlow/catalog/internal/mtprotodc"
	"github.com/KolaFlow/catalog/internal/publisher"
	"github.com/KolaFlow/catalog/internal/ruleset"
	"github.com/KolaFlow/catalog/internal/rulesetsync"
	"github.com/KolaFlow/catalog/internal/schema"
	"github.com/KolaFlow/catalog/internal/semdiff"
	"github.com/KolaFlow/catalog/internal/surgelog"
	"github.com/spf13/cobra"
)

type globalOpts struct {
	logFormat  string
	logLevel   string
	workers    int
	rateLimit  float64
	cpuProfile string
	memProfile string
}

func main() {
	var g globalOpts
	var cpuFile *os.File

	root := &cobra.Command{
		Use:   "catalog",
		Short: "KolaFlow Catalog unified Go engine CLI",
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			lvl := slog.LevelInfo
			switch strings.ToLower(g.logLevel) {
			case "debug":
				lvl = slog.LevelDebug
			case "warn":
				lvl = slog.LevelWarn
			case "error":
				lvl = slog.LevelError
			}
			opts := &slog.HandlerOptions{Level: lvl}
			var h slog.Handler = slog.NewTextHandler(os.Stderr, opts)
			if strings.ToLower(g.logFormat) == "json" {
				h = slog.NewJSONHandler(os.Stderr, opts)
			}
			slog.SetDefault(slog.New(h))

			if g.cpuProfile != "" {
				f, err := os.Create(g.cpuProfile)
				if err != nil {
					return err
				}
				if err := pprof.StartCPUProfile(f); err != nil {
					_ = f.Close()
					return err
				}
				cpuFile = f
			}
			return nil
		},
		PersistentPostRunE: func(_ *cobra.Command, _ []string) error {
			if cpuFile != nil {
				pprof.StopCPUProfile()
				_ = cpuFile.Close()
			}
			if g.memProfile != "" {
				f, err := os.Create(g.memProfile)
				if err != nil {
					return err
				}
				err = pprof.WriteHeapProfile(f)
				_ = f.Close()
				return err
			}
			return nil
		},
		SilenceUsage: true,
	}

	pf := root.PersistentFlags()
	pf.StringVar(&g.logFormat, "log-format", "text", "log format: text or json")
	pf.StringVar(&g.logLevel, "log-level", "info", "log level: debug, info, warn, error")
	pf.IntVar(&g.workers, "workers", 12, "bounded worker pool concurrency")
	pf.Float64Var(&g.rateLimit, "rate-limit", 12, "outbound HTTP rate limit (req/s)")
	pf.StringVar(&g.cpuProfile, "cpuprofile", "", "write CPU pprof profile to file")
	pf.StringVar(&g.memProfile, "memprofile", "", "write heap pprof profile to file")

	root.AddCommand(
		newSyncCmd(&g),
		newReconcileCmd(),
		newDeduplicateCmd(),
		newValidateCmd(),
		newHealthCmd(&g),
		newRulesetsCmd(&g),
		newMTProtoCmd(),
		newBuildCmd(),
		newDiffCmd(),
		newPublishCmd(),
		newSurgeBetaCmd(),
	)

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func newSyncCmd(g *globalOpts) *cobra.Command {
	var taxonomy, sources, outDir, prevDir, prevHealth, cacheFile, etagCacheFile, metaOut, headerIconsOut, tokenEnv string
	var full, verbose bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Incrementally sync upstream catalog sources (GraphQL short-circuit + errgroup + ETag)",
		RunE: func(_ *cobra.Command, _ []string) error {
			if outDir == "" {
				return errors.New("--out is required")
			}
			token := ""
			if tokenEnv != "" {
				token = os.Getenv(tokenEnv)
			}
			idx, err := catalogsync.BuildSnapshot(catalogsync.BuildOptions{
				PreviousHealth: prevHealth,
				TaxonomyPath:   taxonomy,
				SourcesPath:    sources,
				OutDir:         outDir,
				PreviousDir:    prevDir,
				CacheFile:      cacheFile,
				ETagCacheFile:  etagCacheFile,
				MetaOut:        metaOut,
				HeaderIconsOut: headerIconsOut,
				Token:          token,
				Workers:        g.workers,
				RateLimit:      g.rateLimit,
				FullRebuild:    full,
				Verbose:        verbose,
			})
			if err != nil {
				return err
			}
			if _, err := catalogsync.VerifySnapshot(outDir); err != nil {
				return err
			}
			fmt.Printf("built %s (%d modules, %d sources, %d unmapped, %d fallbacks)\n",
				idx.SnapshotVersion, idx.Summary.TotalModules, idx.Summary.TotalSources,
				idx.Summary.UnmappedCount, len(idx.Summary.FallbackSources))
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&taxonomy, "taxonomy", "catalog/taxonomy.json", "taxonomy JSON")
	f.StringVar(&sources, "sources", "catalog/sources.json", "sources JSON")
	f.StringVar(&outDir, "out", "", "output snapshot dir")
	f.StringVar(&prevDir, "previous-dir", "", "previous snapshot dir")
	f.StringVar(&prevHealth, "previous-health", "", "previous health JSON")
	f.StringVar(&cacheFile, "cache-file", "", "blob cache JSON")
	f.StringVar(&etagCacheFile, "etag-cache-file", "", "HTTP ETag cache JSON")
	f.StringVar(&metaOut, "meta-out", "", "module metadata output JSON")
	f.StringVar(&headerIconsOut, "header-icons-out", "", "native header icons output JSON")
	f.StringVar(&tokenEnv, "token-env", "GITHUB_TOKEN", "env var holding GitHub token")
	f.BoolVar(&full, "full", false, "disable GraphQL tree-OID short-circuit for full rebuild")
	f.BoolVar(&verbose, "verbose", false, "verbose progress logging")
	return cmd
}

func newReconcileCmd() *cobra.Command {
	var outDir, prevDir, metaFile, prevMetaFile, headerIcons, overrides string
	var enrichCommits bool
	var maxCommits int
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Reconcile changelog, module notes, icons, and status for a snapshot",
		RunE: func(_ *cobra.Command, _ []string) error {
			if outDir == "" {
				return errors.New("--out-dir is required")
			}
			res, err := catalogmeta.TrackUpdates(catalogmeta.TrackOptions{
				OutDir:       outDir,
				PrevDir:      prevDir,
				MetaFile:     metaFile,
				PrevMetaFile: prevMetaFile,
			})
			if err != nil {
				return err
			}
			slog.Info("track-updates done", "added", res.Added, "updated", res.Updated, "removed", res.Removed, "kept", res.Kept)
			if enrichCommits {
				n, err := catalogmeta.EnrichChangelogCommits(filepath.Join(outDir, "changelog.json"), os.Getenv("GITHUB_TOKEN"), maxCommits, nil)
				if err != nil {
					slog.Warn("commit enrichment failed", "err", err)
				} else {
					slog.Info("enriched changelog commits", "count", n)
				}
			}
			if n, err := catalogmeta.BuildModuleNotes(outDir, ""); err != nil {
				return err
			} else {
				slog.Info("built module-notes.json", "structured", n)
			}
			if stats, err := catalogsync.BuildModuleIcons(outDir, headerIcons, overrides, ""); err != nil {
				return err
			} else {
				slog.Info("built module-icons.json", "total", stats.Total, "header", stats.HeaderIcons, "override", stats.OverrideIcons)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&outDir, "out-dir", "", "snapshot dir")
	f.StringVar(&prevDir, "prev-dir", "", "previous snapshot dir")
	f.StringVar(&metaFile, "meta-file", "", "new module meta JSON")
	f.StringVar(&prevMetaFile, "prev-meta-file", "", "previous module meta JSON")
	f.StringVar(&headerIcons, "header-icons", "", "header icons JSON")
	f.StringVar(&overrides, "overrides", "catalog/icon-overrides.json", "icon overrides JSON")
	f.BoolVar(&enrichCommits, "enrich-commits", false, "enrich changelog with commit metadata")
	f.IntVar(&maxCommits, "max-commits", 40, "max commits to enrich")
	return cmd
}

func newDeduplicateCmd() *cobra.Command {
	var sources, prov, distDir, out, exportHold, baseline string
	cmd := &cobra.Command{
		Use:   "deduplicate",
		Short: "Detect exact duplicate blobs and build provenance ledger / converted-hold manifest",
		RunE: func(_ *cobra.Command, _ []string) error {
			base := strings.TrimSpace(baseline)
			if base == "" {
				base, _ = ledger.GitHead(".")
			}
			l, err := ledger.Build(sources, prov, distDir, base)
			if err != nil {
				return err
			}
			if out != "" {
				if err := writePrettyJSON(out, l); err != nil {
					return err
				}
			}
			if exportHold != "" {
				if err := writePrettyJSON(exportHold, ledger.ExportConvertedHold(l)); err != nil {
					return err
				}
			}
			raw, _ := json.Marshal(map[string]any{
				"totalSources":             l.TotalSources,
				"totalModules":             l.TotalModules,
				"uniqueBlobs":              l.UniqueBlobs,
				"duplicateDisplayCount":    l.DuplicateDisplayCount,
				"exactDuplicateGroupCount": l.ExactDuplicateGroupCount,
				"convertedHoldCount":       l.ConvertedHoldCount,
			})
			fmt.Println(string(raw))
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&sources, "sources", "catalog/sources.json", "sources JSON")
	f.StringVar(&prov, "provenance", "catalog/provenance.json", "provenance JSON")
	f.StringVar(&distDir, "dist-dir", "catalog/dist", "dist dir")
	f.StringVar(&out, "out", "", "output ledger JSON")
	f.StringVar(&exportHold, "export-converted-hold", "", "export converted-hold JSON")
	f.StringVar(&baseline, "baseline-commit", "", "baseline commit SHA")
	return cmd
}

func newValidateCmd() *cobra.Command {
	var snapshotDir, registryDir, healthFile string
	var checkContract, checkSchemas bool
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Verify snapshot integrity, B1 contract parity, and embedded JSON Schemas",
		RunE: func(_ *cobra.Command, _ []string) error {
			idx, err := catalogsync.VerifySnapshot(snapshotDir)
			if err != nil {
				return err
			}
			if checkContract {
				if _, err := contract.Run(snapshotDir, registryDir, true); err != nil {
					return err
				}
			}
			if checkSchemas {
				checks := [][2]string{
					{"sources", filepath.Join(registryDir, "sources.json")},
					{"producer-manifest", filepath.Join(snapshotDir, "producer-manifest.json")},
					{"public-release", filepath.Join(snapshotDir, "public-release.json")},
				}
				if healthFile != "" {
					checks = append(checks, [2]string{"health", healthFile})
				}
				for _, c := range checks {
					if _, err := os.Stat(c[1]); err == nil {
						if err := schema.ValidateFile(c[0], c[1]); err != nil {
							return err
						}
					}
				}
			}
			fmt.Printf("verified %s (%d modules across %d sources)\n",
				idx.SnapshotVersion, idx.Summary.TotalModules, idx.Summary.TotalSources)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&snapshotDir, "snapshot-dir", "catalog/dist", "snapshot dir")
	f.StringVar(&registryDir, "registry", "catalog", "registry dir")
	f.StringVar(&healthFile, "health-file", "catalog/health.json", "health JSON to validate")
	f.BoolVar(&checkContract, "contract", true, "verify B1 contract files and release pointer")
	f.BoolVar(&checkSchemas, "schemas", true, "verify embedded JSON Schemas")
	return cmd
}

func newHealthCmd(g *globalOpts) *cobra.Command {
	parent := &cobra.Command{Use: "health", Short: "Health channel merge, link probing, and drift issue reporting"}

	var mode, healthFile, statusFile, deadLinksFile, auditFile string
	var semanticSkip bool
	mergeCmd := &cobra.Command{
		Use:   "merge",
		Short: "Merge observation section into health.json with semantic skip",
		RunE: func(_ *cobra.Command, _ []string) error {
			res, err := health.Merge(health.MergeOptions{
				Mode:          mode,
				HealthFile:    healthFile,
				StatusFile:    statusFile,
				DeadLinksFile: deadLinksFile,
				AuditFile:     auditFile,
				SemanticSkip:  semanticSkip,
			})
			if err != nil {
				return err
			}
			fmt.Printf("update-health: mode=%s changed=%v semanticChanged=%v", mode, res.Changed, res.SemanticChanged)
			if res.SkippedReason != "" {
				fmt.Printf(" reason=%s", res.SkippedReason)
			}
			fmt.Println()
			return nil
		},
	}
	mf := mergeCmd.Flags()
	mf.StringVar(&mode, "mode", "", "sync | link-check | ruleset")
	mf.StringVar(&healthFile, "health-file", "catalog/health.json", "health JSON")
	mf.StringVar(&statusFile, "status-file", "", "status JSON")
	mf.StringVar(&deadLinksFile, "dead-links-file", "", "dead-links JSON")
	mf.StringVar(&auditFile, "audit-file", "", "catalog-audit JSON")
	mf.BoolVar(&semanticSkip, "semantic-skip", true, "skip write on timestamp-only change")

	var urlsFile, probeStatus string
	var timeoutSec int
	probeCmd := &cobra.Command{
		Use:   "probe-links",
		Short: "Concurrently probe external script URLs",
		RunE: func(_ *cobra.Command, _ []string) error {
			res, err := catalogmeta.CheckScriptLinks(catalogmeta.LinkCheckOptions{
				URLsFile:   urlsFile,
				StatusFile: probeStatus,
				Workers:    g.workers,
				Timeout:    time.Duration(timeoutSec) * time.Second,
			})
			if err != nil {
				return err
			}
			fmt.Printf("Probed %d script URLs: ok=%d dead=%d unknown=%d\n", res.Probed, res.OK, res.Dead, res.Unknown)
			return nil
		},
	}
	pf := probeCmd.Flags()
	pf.StringVar(&urlsFile, "urls-file", "", "script-urls JSON")
	pf.StringVar(&probeStatus, "status-file", "", "status JSON")
	pf.IntVar(&timeoutSec, "timeout", 10, "request timeout seconds")

	var driftHealth, driftRepo string
	driftCmd := &cobra.Command{
		Use:   "report-drift",
		Short: "File deduplicated drift evidence issues via google/go-github",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, err := os.ReadFile(driftHealth)
			if err != nil {
				return err
			}
			if driftRepo == "" {
				driftRepo = os.Getenv("GITHUB_REPOSITORY")
			}
			n, err := drift.Report(context.Background(), raw, drift.Options{
				Repository: driftRepo,
				Token:      os.Getenv("GITHUB_TOKEN"),
			})
			if err != nil {
				return err
			}
			fmt.Printf("Catalog drift issues created: %d\n", n)
			return nil
		},
	}
	df := driftCmd.Flags()
	df.StringVar(&driftHealth, "health-file", "catalog/health.json", "health JSON")
	df.StringVar(&driftRepo, "repo", "", "target repository")

	parent.AddCommand(mergeCmd, probeCmd, driftCmd)
	return parent
}

func newRulesetsCmd(g *globalOpts) *cobra.Command {
	parent := &cobra.Command{Use: "rulesets", Short: "Concurrent ruleset metadata indexing and drift health checks"}

	var sources, outFile, prevOut, statusFile string
	syncCmd := &cobra.Command{
		Use:   "sync",
		Short: "Build ruleset metadata index concurrently with semantic diff gating",
		RunE: func(_ *cobra.Command, _ []string) error {
			_, err := rulesetsync.Run(rulesetsync.Options{
				SourcesPath: sources,
				OutFile:     outFile,
				PrevOutFile: prevOut,
				StatusFile:  statusFile,
				Workers:     g.workers,
			})
			return err
		},
	}
	sf := syncCmd.Flags()
	sf.StringVar(&sources, "sources", "rulesets/sources.json", "rulesets sources JSON")
	sf.StringVar(&outFile, "out", "rulesets/dist/ruleset-index.json", "output index JSON")
	sf.StringVar(&prevOut, "prev-out", "", "previous index JSON for semantic gating")
	sf.StringVar(&statusFile, "status-file", "catalog/dist/status.json", "status JSON")

	var baseline, outTxt string
	var threshold float64
	healthCmd := &cobra.Command{
		Use:   "check",
		Short: "Check external rulesets against baseline",
		RunE: func(_ *cobra.Command, _ []string) error {
			problems, err := ruleset.Run(ruleset.Options{
				BaselinePath: baseline,
				Threshold:    threshold,
				OutputPath:   outTxt,
			})
			if err != nil {
				return err
			}
			if len(problems) > 0 {
				return fmt.Errorf("found %d ruleset problems", len(problems))
			}
			return nil
		},
	}
	hf := healthCmd.Flags()
	hf.StringVar(&baseline, "baseline", "rulesets/baseline.json", "baseline JSON")
	hf.StringVar(&outTxt, "out", "/tmp/ruleset-health.txt", "problems output file")
	hf.Float64Var(&threshold, "threshold", 0.4, "entry count drop threshold")

	parent.AddCommand(syncCmd, healthCmd)
	return parent
}

func newMTProtoCmd() *cobra.Command {
	parent := &cobra.Command{Use: "mtproto", Short: "MTProto DC normalization, semantic metadata, and source health"}

	normCmd := &cobra.Command{
		Use:                "normalize",
		Short:              "Normalize MTProto DC table",
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error {
			return mtprotodc.Run(args, os.Stdout)
		},
	}

	var in, prev, out, genSHA, repo, runID string
	metaCmd := &cobra.Command{
		Use:   "meta",
		Short: "Build dc/meta.json with semantic equality check (ignores date/expires)",
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := mtprotodc.Load(in)
			if err != nil {
				return err
			}
			if prev != "" {
				if prevCfg, err := mtprotodc.Load(prev); err == nil && mtprotodc.SemanticEqual(prevCfg, cfg) {
					fmt.Println("changed=false reason=semantic-noop")
					return nil
				}
			}
			if repo == "" {
				repo = os.Getenv("GITHUB_REPOSITORY")
			}
			if runID == "" {
				runID = os.Getenv("GITHUB_RUN_ID")
			}
			meta := mtprotodc.BuildMeta(cfg, mtprotodc.MetaOptions{
				GeneratorCommit: genSHA,
				Repository:      repo,
				RunID:           runID,
				Now:             time.Now().UTC(),
			})
			if err := mtprotodc.WriteMeta(out, meta); err != nil {
				return err
			}
			fmt.Printf("changed=true endpoints=%d ipv4=%d ipv6=%d\n", meta.Endpoints, meta.IPv4, meta.IPv6)
			return nil
		},
	}
	mf := metaCmd.Flags()
	mf.StringVar(&in, "in", "dc/mtproto-dc-config.json", "normalized DC config JSON")
	mf.StringVar(&prev, "prev", "", "previous DC config JSON")
	mf.StringVar(&out, "out", "dc/meta.json", "output meta JSON")
	mf.StringVar(&genSHA, "generator-commit", "", "generator commit SHA")
	mf.StringVar(&repo, "repo", "", "repository name")
	mf.StringVar(&runID, "run-id", "", "Actions run ID")

	var repoTable, baselinePath, outPath string
	sourceHealthCmd := &cobra.Command{
		Use:   "source-health",
		Short: "Probe upstream MTProto DC sources",
		RunE: func(_ *cobra.Command, _ []string) error {
			local, err := os.ReadFile(repoTable)
			if err != nil {
				return err
			}
			var baseline []byte
			if baselinePath != "" {
				baseline, err = os.ReadFile(baselinePath)
				if err != nil {
					return err
				}
			}
			res := dcsource.Run(dcsource.Options{RepoTable: local, Baseline: baseline})
			fmt.Print(res.Render())
			problems := res.Problems()
			if len(problems) > 0 {
				if outPath != "" {
					_ = os.WriteFile(outPath, []byte(strings.Join(problems, "\n")), 0o644)
				}
				return fmt.Errorf("%d DC source problems", len(problems))
			}
			return nil
		},
	}
	shf := sourceHealthCmd.Flags()
	shf.StringVar(&repoTable, "repo-table", "dc/mtproto-dc-config.json", "local DC table")
	shf.StringVar(&baselinePath, "baseline", "", "7-day baseline DC table")
	shf.StringVar(&outPath, "out", "", "problems file")

	parent.AddCommand(normCmd, metaCmd, sourceHealthCmd)
	return parent
}

func newBuildCmd() *cobra.Command {
	parent := &cobra.Command{Use: "build", Short: "Build deterministic B1 contracts, manifests, and authors"}

	var outDir, registryDir string
	var check bool
	contractCmd := &cobra.Command{
		Use:   "contract",
		Short: "Generate or verify B1 public contract artifacts",
		RunE: func(_ *cobra.Command, _ []string) error {
			summary, err := contract.Run(outDir, registryDir, check)
			if err != nil {
				return err
			}
			status := "written"
			if check {
				status = "ok"
			}
			raw, _ := json.Marshal(map[string]any{"status": status, "snapshotVersion": summary.SnapshotVersion, "modules": summary.Modules, "sources": summary.Sources})
			fmt.Println(string(raw))
			return nil
		},
	}
	cf := contractCmd.Flags()
	cf.StringVar(&outDir, "out", "", "snapshot dir")
	cf.StringVar(&registryDir, "registry", "catalog", "registry dir")
	cf.BoolVar(&check, "check", false, "verify without writing")

	var mOut, mReg, commit string
	manifestCmd := &cobra.Command{
		Use:   "manifest",
		Short: "Emit producer-manifest.json and public-release.json",
		RunE: func(_ *cobra.Command, _ []string) error {
			sha, err := manifest.Build(mOut, mReg, commit)
			if err != nil {
				return err
			}
			fmt.Println(sha)
			return nil
		},
	}
	mf := manifestCmd.Flags()
	mf.StringVar(&mOut, "out", "", "snapshot dir")
	mf.StringVar(&mReg, "registry", "catalog", "registry dir")
	mf.StringVar(&commit, "commit", "", "input registry commit SHA")

	var aSrc, aOut string
	authorsCmd := &cobra.Command{
		Use:   "authors",
		Short: "Generate catalog/authors.json from sources.json",
		RunE: func(_ *cobra.Command, _ []string) error {
			n, err := catalogmeta.BuildAuthors(aSrc, aOut)
			if err != nil {
				return err
			}
			fmt.Printf("Generated %s (%d authors)\n", aOut, n)
			return nil
		},
	}
	af := authorsCmd.Flags()
	af.StringVar(&aSrc, "sources", "catalog/sources.json", "sources JSON")
	af.StringVar(&aOut, "out", "catalog/authors.json", "authors JSON")

	parent.AddCommand(contractCmd, manifestCmd, authorsCmd)
	return parent
}

func newDiffCmd() *cobra.Command {
	var prevPath, currPath, ignoreCSV, snapshotDir, registry, authors string
	cmd := &cobra.Command{
		Use:   "diff",
		Short: "Compute semantic diff between two JSON files or emit semantic-digest",
		RunE: func(_ *cobra.Command, _ []string) error {
			if snapshotDir != "" {
				d, err := catalogsync.SemanticDigest(snapshotDir, registry, authors)
				if err != nil {
					return err
				}
				fmt.Println(d)
				return nil
			}
			prevRaw, err := os.ReadFile(prevPath)
			if err != nil {
				return err
			}
			currRaw, err := os.ReadFile(currPath)
			if err != nil {
				return err
			}
			var ignore []string
			if ignoreCSV != "" {
				for _, p := range strings.Split(ignoreCSV, ",") {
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
		},
	}
	f := cmd.Flags()
	f.StringVar(&prevPath, "prev", "", "previous JSON file")
	f.StringVar(&currPath, "curr", "", "current JSON file")
	f.StringVar(&ignoreCSV, "ignore", "", "comma-separated volatile keys")
	f.StringVar(&snapshotDir, "snapshot-dir", "", "emit semantic digest for snapshot dir")
	f.StringVar(&registry, "registry", "catalog/sources.json", "sources.json path")
	f.StringVar(&authors, "authors", "catalog/authors.json", "authors.json path")
	return cmd
}

func newPublishCmd() *cobra.Command {
	var target, branch, remote, repoURL, message, tag, stageDir string
	var bootstrap, dryRun bool
	var files, deleteDirs []string
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "Publish artifacts via unified Publisher interface (git / pages / release)",
		RunE: func(_ *cobra.Command, _ []string) error {
			if message == "" {
				return errors.New("--message is required")
			}
			var af []publisher.ArtifactFile
			for _, spec := range files {
				src, dst, ok := strings.Cut(spec, "=")
				if !ok || src == "" || dst == "" {
					return fmt.Errorf("--file expects SRC=DEST, got %q", spec)
				}
				af = append(af, publisher.ArtifactFile{Src: src, Dest: dst})
			}
			set := publisher.ArtifactSet{Files: af, DeleteDirs: deleteDirs, Message: message, Tag: tag}
			var pub publisher.Publisher
			switch target {
			case "git":
				pub = &publisher.GitPublisher{RepoURL: repoURL, Remote: remote, Branch: branch, BootstrapOrphan: bootstrap, MaxAttempts: 3, RetryDelay: 2 * time.Second}
			case "pages":
				pub = &publisher.PagesPublisher{StageDir: stageDir, DryRun: dryRun}
			case "release":
				pub = &publisher.ReleasePublisher{StageDir: stageDir, DryRun: dryRun}
			default:
				return fmt.Errorf("unknown target %q", target)
			}
			res, err := pub.Publish(context.Background(), set)
			if err != nil {
				return err
			}
			raw, _ := json.Marshal(res)
			fmt.Println(string(raw))
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&target, "target", "git", "git | pages | release")
	f.StringVar(&branch, "branch", "data", "target git branch")
	f.StringVar(&remote, "remote", "origin", "git remote")
	f.StringVar(&repoURL, "repo-url", "", "explicit git URL")
	f.BoolVar(&bootstrap, "bootstrap-orphan", true, "create orphan branch if missing")
	f.StringVar(&message, "message", "", "commit/release message")
	f.StringVar(&tag, "tag", "", "release tag")
	f.StringVar(&stageDir, "stage-dir", "", "dry-run staging dir")
	f.BoolVar(&dryRun, "dry-run", false, "stage manifest without deploying")
	f.StringArrayVar(&files, "file", nil, "SRC=DEST (repeatable)")
	f.StringArrayVar(&deleteDirs, "delete-dir", nil, "dir to clean before copying (repeatable)")
	return cmd
}

func newSurgeBetaCmd() *cobra.Command {
	var archive, indexOut, out string
	cmd := &cobra.Command{
		Use:   "surge-beta",
		Short: "Fetch incremental Surge Beta changelog entries",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, err := os.ReadFile(archive)
			if err != nil {
				return err
			}
			lastSeen, err := surgelog.ParseBetaLastSeen(string(raw))
			if err != nil {
				return err
			}
			posts, err := surgelog.FetchBetaSince(surgelog.DefaultClient(), lastSeen)
			if err != nil {
				return err
			}
			updated, next, added, err := surgelog.AppendBetaArchive(string(raw), posts)
			if err != nil {
				return err
			}
			fresh := surgelog.NewBetaPosts(posts, lastSeen)
			lines := surgelog.BetaDigestLines(fresh)
			if out != "" {
				text := ""
				if len(lines) > 0 {
					text = strings.Join(lines, "\n") + "\n"
				}
				_ = os.WriteFile(out, []byte(text), 0o644)
			}
			if added == 0 {
				fmt.Printf("no new Surge Beta posts (last-seen %d)\n", lastSeen)
				return nil
			}
			if err := os.WriteFile(archive, []byte(updated), 0o644); err != nil {
				return err
			}
			if indexOut != "" {
				if idxBytes, err := surgelog.MarshalBetaIndexJSON(updated); err == nil {
					_ = os.WriteFile(indexOut, idxBytes, 0o644)
				}
			}
			fmt.Printf("appended %d posts (%d -> %d)\n", added, lastSeen, next)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&archive, "archive", "surge-logs/beta.md", "archive markdown")
	f.StringVar(&indexOut, "index-out", "", "index JSON output")
	f.StringVar(&out, "out", "", "digest output file")
	return cmd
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
