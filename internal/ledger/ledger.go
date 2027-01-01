// Package ledger generates reproducible provenance ledgers and deterministic
// converted-hold manifests from sources.json, provenance.json, and dist shards.
//
// It is a Go replacement for scripts/build_provenance_ledger.py.
package ledger

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion = 1
	StaleDays     = 180
)

var (
	provenanceStatuses = []string{"verified-author", "unknown", "converted-hold", "aggregate"}
	formatOrigins      = []string{"native-surge", "converted", "unknown"}
	riskTags           = []string{"cookie", "credential", "mitm", "script", "unlock"}
)

// License describes license metadata in provenance entries.
type License struct {
	SPDX   string `json:"spdx"`
	Source string `json:"source"`
	Note   string `json:"note"`
}

// ProvenanceEntry describes a source or module override entry.
type ProvenanceEntry struct {
	ProvenanceStatus string   `json:"provenanceStatus"`
	FormatOrigin     string   `json:"formatOrigin"`
	License          License  `json:"license"`
	RiskTags         []string `json:"riskTags"`
	DecisionBasis    string   `json:"decisionBasis"`
	EvidenceURLs     []string `json:"evidenceUrls,omitempty"`
}

// DuplicateGroup records modules sharing the same blobSha.
type DuplicateGroup struct {
	BlobSHA   string   `json:"blobSha"`
	Count     int      `json:"count"`
	ModuleIDs []string `json:"moduleIds"`
}

// StatusCount summarizes source and module counts for one provenance status.
type StatusCount struct {
	Sources   int     `json:"sources"`
	SourcePct float64 `json:"sourcePct"`
	Modules   int     `json:"modules"`
	ModulePct float64 `json:"modulePct"`
}

// ModuleRecord represents one module row inside the provenance ledger.
type ModuleRecord struct {
	SourceID         string   `json:"sourceId"`
	ModuleID         string   `json:"moduleId"`
	Path             string   `json:"path"`
	BlobSHA          string   `json:"blobSha"`
	ProvenanceStatus string   `json:"provenanceStatus"`
	FormatOrigin     string   `json:"formatOrigin"`
	License          License  `json:"license"`
	RiskTags         []string `json:"riskTags"`
	DecisionBasis    string   `json:"decisionBasis"`
	EvidenceURLs     []string `json:"evidenceUrls,omitempty"`
}

// Ledger is written to catalog/provenance-ledger.json.
type Ledger struct {
	SchemaVersion            int                    `json:"schemaVersion"`
	BaselineCommit           string                 `json:"baselineCommit"`
	StaleReferenceDate       string                 `json:"staleReferenceDate"`
	TotalSources             int                    `json:"totalSources"`
	TotalModules             int                    `json:"totalModules"`
	UniqueBlobs              int                    `json:"uniqueBlobs"`
	DuplicateDisplayCount    int                    `json:"duplicateDisplayCount"`
	ExactDuplicateGroupCount int                    `json:"exactDuplicateGroupCount"`
	ExactDuplicateGroups     []DuplicateGroup       `json:"exactDuplicateGroups"`
	ProvenanceCounts         map[string]StatusCount `json:"provenanceCounts"`
	ConvertedHoldCount       int                    `json:"convertedHoldCount"`
	StaleSourcesCount        int                    `json:"staleSourcesCount"`
	Modules                  []ModuleRecord         `json:"modules"`
}

// ConvertedHoldItem represents one held module entry.
type ConvertedHoldItem struct {
	ModuleID      string   `json:"moduleId"`
	SourceID      string   `json:"sourceId"`
	Path          string   `json:"path"`
	BlobSHA       string   `json:"blobSha"`
	FormatOrigin  string   `json:"formatOrigin"`
	RiskTags      []string `json:"riskTags"`
	DecisionBasis string   `json:"decisionBasis"`
	EvidenceURLs  []string `json:"evidenceUrls"`
}

// ConvertedHoldManifest is emitted by --export-converted-hold.
type ConvertedHoldManifest struct {
	SchemaVersion      int                 `json:"schemaVersion"`
	BaselineCommit     string              `json:"baselineCommit"`
	StaleReferenceDate string              `json:"staleReferenceDate"`
	TotalSources       int                 `json:"totalSources"`
	TotalModules       int                 `json:"totalModules"`
	ConvertedHoldCount int                 `json:"convertedHoldCount"`
	BySource           map[string]int      `json:"bySource"`
	Items              []ConvertedHoldItem `json:"items"`
}

func readJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

// GitHead returns HEAD commit SHA of repoRoot.
func GitHead(repoRoot string) (string, error) {
	out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func extractPath(rec map[string]any) string {
	for _, key := range []string{"rawUrl", "canonicalUrl", "sourceUrl"} {
		val, _ := rec[key].(string)
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		if u, err := url.Parse(val); err == nil {
			return strings.TrimLeft(u.EscapedPath(), "/")
		}
	}
	return ""
}

func parseDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s[:10])
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func validateEvidenceURLs(scope string, urls []string) error {
	seen := make(map[string]bool, len(urls))
	for i, raw := range urls {
		if raw == "" || strings.TrimSpace(raw) != raw {
			return fmt.Errorf("%s: evidenceUrls[%d] must be a trimmed non-empty string", scope, i)
		}
		for _, r := range raw {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("%s: evidenceUrls[%d] must not contain control characters", scope, i)
			}
		}
		if len(strings.Fields(raw)) != 1 {
			return fmt.Errorf("%s: evidenceUrls[%d] must not contain whitespace", scope, i)
		}
		if !strings.HasPrefix(raw, "https://") {
			return fmt.Errorf("%s: evidenceUrls[%d] must use https:// scheme", scope, i)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.Hostname() == "" {
			return fmt.Errorf("%s: evidenceUrls[%d] is not a valid https:// URL", scope, i)
		}
		if seen[raw] {
			return fmt.Errorf("%s: duplicate evidenceUrls entry %q", scope, raw)
		}
		seen[raw] = true
	}
	return nil
}

func validateEntry(scope string, entry ProvenanceEntry, expectedSPDX string) error {
	if !slices.Contains(provenanceStatuses, entry.ProvenanceStatus) {
		return fmt.Errorf("%s: invalid provenanceStatus %q", scope, entry.ProvenanceStatus)
	}
	if !slices.Contains(formatOrigins, entry.FormatOrigin) {
		return fmt.Errorf("%s: invalid formatOrigin %q", scope, entry.FormatOrigin)
	}
	if strings.TrimSpace(entry.License.SPDX) == "" {
		return fmt.Errorf("%s: license.spdx must be non-empty", scope)
	}
	if expectedSPDX != "" && entry.License.SPDX != expectedSPDX {
		return fmt.Errorf("%s: license.spdx %q != sources.json %q", scope, entry.License.SPDX, expectedSPDX)
	}
	for _, t := range entry.RiskTags {
		if !slices.Contains(riskTags, t) {
			return fmt.Errorf("%s: invalid riskTag %q", scope, t)
		}
	}
	sorted := slices.Clone(entry.RiskTags)
	sort.Strings(sorted)
	sorted = slices.Compact(sorted)
	if !slices.Equal(entry.RiskTags, sorted) {
		return fmt.Errorf("%s: riskTags must be sorted and unique", scope)
	}
	if strings.TrimSpace(entry.DecisionBasis) == "" {
		return fmt.Errorf("%s: decisionBasis must be non-empty", scope)
	}
	if len(entry.EvidenceURLs) > 0 {
		if err := validateEvidenceURLs(scope, entry.EvidenceURLs); err != nil {
			return err
		}
	}
	if entry.ProvenanceStatus == "converted-hold" {
		if entry.FormatOrigin != "converted" {
			return fmt.Errorf("%s: converted-hold requires formatOrigin 'converted'", scope)
		}
		if len(entry.EvidenceURLs) == 0 {
			return fmt.Errorf("%s: converted-hold requires non-empty evidenceUrls", scope)
		}
	}
	return nil
}

// Build constructs the provenance ledger from sources.json, provenance.json, and distDir.
func Build(sourcesPath, provenancePath, distDir, baselineCommit string) (Ledger, error) {
	var sourcesDoc struct {
		Sources []struct {
			SourceID string `json:"sourceId"`
			License  string `json:"license"`
		} `json:"sources"`
	}
	if err := readJSON(sourcesPath, &sourcesDoc); err != nil {
		return Ledger{}, err
	}
	var provDoc struct {
		SchemaVersion   int                        `json:"schemaVersion"`
		Sources         map[string]ProvenanceEntry `json:"sources"`
		ModuleOverrides map[string]ProvenanceEntry `json:"moduleOverrides"`
	}
	if err := readJSON(provenancePath, &provDoc); err != nil {
		return Ledger{}, err
	}
	if provDoc.SchemaVersion != SchemaVersion {
		return Ledger{}, fmt.Errorf("unsupported provenance schemaVersion: %d", provDoc.SchemaVersion)
	}
	var indexDoc struct {
		GeneratedAt string `json:"generatedAt"`
		Shards      []struct {
			File string `json:"file"`
		} `json:"shards"`
	}
	if err := readJSON(filepath.Join(distDir, "catalog-index.json"), &indexDoc); err != nil {
		return Ledger{}, err
	}

	sourceMap := make(map[string]string, len(sourcesDoc.Sources))
	for _, s := range sourcesDoc.Sources {
		sourceMap[s.SourceID] = s.License
	}
	for sid := range sourceMap {
		if _, ok := provDoc.Sources[sid]; !ok {
			return Ledger{}, fmt.Errorf("provenance coverage mismatch: missing %s", sid)
		}
	}
	for sid := range provDoc.Sources {
		if _, ok := sourceMap[sid]; !ok {
			return Ledger{}, fmt.Errorf("provenance coverage mismatch: extra %s", sid)
		}
	}
	for sid, spdx := range sourceMap {
		if err := validateEntry("sources."+sid, provDoc.Sources[sid], spdx); err != nil {
			return Ledger{}, err
		}
	}
	for modID, entry := range provDoc.ModuleOverrides {
		sid, slug, ok := strings.Cut(modID, ":")
		if !ok || sid == "" || slug == "" || strings.Contains(slug, ":") {
			return Ledger{}, fmt.Errorf("invalid moduleOverrides key: %q", modID)
		}
		if _, exists := sourceMap[sid]; !exists {
			return Ledger{}, fmt.Errorf("invalid moduleOverrides key: %q", modID)
		}
		if err := validateEntry("moduleOverrides."+modID, entry, ""); err != nil {
			return Ledger{}, err
		}
	}

	refDate, ok := parseDate(indexDoc.GeneratedAt)
	if !ok {
		now := time.Now().UTC()
		refDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	staleCutoff := refDate.AddDate(0, 0, -StaleDays)

	var modules []ModuleRecord
	blobGroups := make(map[string][]string)
	latestDate := make(map[string]time.Time)

	for _, sm := range indexDoc.Shards {
		var shard struct {
			Fields []string `json:"fields"`
			Rows   [][]any  `json:"rows"`
		}
		if err := readJSON(filepath.Join(distDir, sm.File), &shard); err != nil {
			return Ledger{}, err
		}
		for _, row := range shard.Rows {
			rec := make(map[string]any, len(shard.Fields))
			for i, f := range shard.Fields {
				if i < len(row) {
					rec[f] = row[i]
				}
			}
			sid, _ := rec["sourceId"].(string)
			modID, _ := rec["id"].(string)
			eff, ok := provDoc.ModuleOverrides[modID]
			if !ok {
				eff, ok = provDoc.Sources[sid]
				if !ok {
					return Ledger{}, fmt.Errorf("shard module %q references unknown sourceId %q", modID, sid)
				}
			}
			blobSHA, _ := rec["blobSha"].(string)
			blobSHA = strings.TrimSpace(blobSHA)
			if blobSHA != "" {
				blobGroups[blobSHA] = append(blobGroups[blobSHA], modID)
			}
			scAt, _ := rec["sourceCommittedAt"].(string)
			uAt, _ := rec["updatedAt"].(string)
			d, ok := parseDate(scAt)
			if !ok {
				d, ok = parseDate(uAt)
			}
			if ok {
				if prev, exists := latestDate[sid]; !exists || d.After(prev) {
					latestDate[sid] = d
				}
			}
			mr := ModuleRecord{
				SourceID:         sid,
				ModuleID:         modID,
				Path:             extractPath(rec),
				BlobSHA:          blobSHA,
				ProvenanceStatus: eff.ProvenanceStatus,
				FormatOrigin:     eff.FormatOrigin,
				License:          eff.License,
				RiskTags:         slices.Clone(eff.RiskTags),
				DecisionBasis:    eff.DecisionBasis,
			}
			if mr.RiskTags == nil {
				mr.RiskTags = []string{}
			}
			if len(eff.EvidenceURLs) > 0 {
				mr.EvidenceURLs = slices.Clone(eff.EvidenceURLs)
			}
			modules = append(modules, mr)
		}
	}

	sort.Slice(modules, func(i, j int) bool { return modules[i].ModuleID < modules[j].ModuleID })

	var dupGroups []DuplicateGroup
	nonEmptyRows := 0
	for sha, ids := range blobGroups {
		nonEmptyRows += len(ids)
		if len(ids) > 1 {
			sort.Strings(ids)
			dupGroups = append(dupGroups, DuplicateGroup{
				BlobSHA:   sha,
				Count:     len(ids),
				ModuleIDs: ids,
			})
		}
	}
	sort.Slice(dupGroups, func(i, j int) bool {
		if dupGroups[i].Count != dupGroups[j].Count {
			return dupGroups[i].Count > dupGroups[j].Count
		}
		return dupGroups[i].BlobSHA < dupGroups[j].BlobSHA
	})
	if dupGroups == nil {
		dupGroups = []DuplicateGroup{}
	}

	srcCounts := make(map[string]int)
	for sid := range sourceMap {
		srcCounts[provDoc.Sources[sid].ProvenanceStatus]++
	}
	modCounts := make(map[string]int)
	for _, m := range modules {
		modCounts[m.ProvenanceStatus]++
	}

	totalSources := len(sourceMap)
	totalModules := len(modules)
	counts := make(map[string]StatusCount, len(provenanceStatuses))
	for _, st := range provenanceStatuses {
		sc := srcCounts[st]
		mc := modCounts[st]
		var sPct, mPct float64
		if totalSources > 0 {
			sPct = round2(float64(sc) / float64(totalSources) * 100)
		}
		if totalModules > 0 {
			mPct = round2(float64(mc) / float64(totalModules) * 100)
		}
		counts[st] = StatusCount{Sources: sc, SourcePct: sPct, Modules: mc, ModulePct: mPct}
	}

	staleCount := 0
	for sid := range sourceMap {
		d, exists := latestDate[sid]
		if !exists || d.Before(staleCutoff) {
			staleCount++
		}
	}

	return Ledger{
		SchemaVersion:            SchemaVersion,
		BaselineCommit:           baselineCommit,
		StaleReferenceDate:       refDate.Format("2006-01-02"),
		TotalSources:             totalSources,
		TotalModules:             totalModules,
		UniqueBlobs:              len(blobGroups),
		DuplicateDisplayCount:    nonEmptyRows - len(blobGroups),
		ExactDuplicateGroupCount: len(dupGroups),
		ExactDuplicateGroups:     dupGroups,
		ProvenanceCounts:         counts,
		ConvertedHoldCount:       modCounts["converted-hold"],
		StaleSourcesCount:        staleCount,
		Modules:                  modules,
	}, nil
}

// ExportConvertedHold extracts the deterministic converted-hold manifest.
func ExportConvertedHold(l Ledger) ConvertedHoldManifest {
	bySource := make(map[string]int)
	items := []ConvertedHoldItem{}
	for _, m := range l.Modules {
		if m.ProvenanceStatus != "converted-hold" {
			continue
		}
		bySource[m.SourceID]++
		ev := slices.Clone(m.EvidenceURLs)
		if ev == nil {
			ev = []string{}
		}
		items = append(items, ConvertedHoldItem{
			ModuleID:      m.ModuleID,
			SourceID:      m.SourceID,
			Path:          m.Path,
			BlobSHA:       m.BlobSHA,
			FormatOrigin:  m.FormatOrigin,
			RiskTags:      slices.Clone(m.RiskTags),
			DecisionBasis: m.DecisionBasis,
			EvidenceURLs:  ev,
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ModuleID < items[j].ModuleID })
	return ConvertedHoldManifest{
		SchemaVersion:      SchemaVersion,
		BaselineCommit:     l.BaselineCommit,
		StaleReferenceDate: l.StaleReferenceDate,
		TotalSources:       l.TotalSources,
		TotalModules:       l.TotalModules,
		ConvertedHoldCount: len(items),
		BySource:           bySource,
		Items:              items,
	}
}
