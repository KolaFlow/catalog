// Package catalogmeta provides pure-metadata structural fingerprinting,
// changelog tracking, and external script-link health probing for KolaFlow/catalog.
// It never stores raw third-party module contents on disk.
package catalogmeta

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	MaxChangelogEvents          = 500
	MaxMetadataOnlyEventsPerRun = 100
	linkCheckUA                 = "KolaFlow-catalog-link-check/1.0 (+https://github.com/KolaFlow/catalog)"
)

var (
	sectionRe    = regexp.MustCompile(`^\[([^\]]+)\]\s*$`)
	scriptPathRe = regexp.MustCompile(`(?i)script-path\s*=\s*(https://[^\s,;"']+)`)

	sectionOrder = []string{
		"General", "Rule", "URL Rewrite", "Map Local", "Host",
		"Header Rewrite", "Body Rewrite", "Script", "MITM", "Panel",
	}

	sectionLabels = map[string]string{
		"Rule":           "规则",
		"URL Rewrite":    "重写",
		"Map Local":      "映射",
		"Header Rewrite": "请求头",
		"Body Rewrite":   "响应体",
		"Script":         "脚本",
		"MITM":           "MITM",
		"Panel":          "面板",
		"General":        "常规",
		"Host":           "主机",
	}

	trackedFields = []string{
		"name", "description", "version", "updatedAt", "categoryId",
		"rawUrl", "platforms", "requirements", "capabilities", "riskFlags", "status",
	}
)

// SectionDiff counts added/removed significant lines in a module section.
type SectionDiff struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// ModuleMetaFile is the optional JSON file holding per-module section hashes
// and extracted external script URLs.
type ModuleMetaFile struct {
	SchemaVersion int                            `json:"schemaVersion"`
	GeneratedAt   string                         `json:"generatedAt"`
	SectionsByID  map[string]map[string][]string `json:"sectionsById"`
	ScriptURLs    []string                       `json:"scriptUrls"`
}

// ParseSectionHashes reduces each non-blank, non-comment line inside every
// [Section] block to a 12-hex-char SHA-256 digest.
func ParseSectionHashes(text string) map[string][]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	sets := make(map[string]map[string]struct{})
	cur := ""
	hasSection := false

	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if m := sectionRe.FindStringSubmatch(line); m != nil {
			cur = strings.TrimSpace(m[1])
			hasSection = true
			if _, ok := sets[cur]; !ok {
				sets[cur] = make(map[string]struct{})
			}
			continue
		}
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if hasSection {
			sum := sha256.Sum256([]byte(line))
			sets[cur][hex.EncodeToString(sum[:])[:12]] = struct{}{}
		}
	}

	out := make(map[string][]string, len(sets))
	for sec, hashes := range sets {
		list := make([]string, 0, len(hashes))
		for h := range hashes {
			list = append(list, h)
		}
		sort.Strings(list)
		out[sec] = list
	}
	return out
}

// ExtractScriptURLs returns sorted unique https:// script-path URLs in text.
func ExtractScriptURLs(text string) []string {
	seen := make(map[string]struct{})
	for _, m := range scriptPathRe.FindAllStringSubmatch(text, -1) {
		u := strings.TrimRight(strings.TrimSpace(m[1]), ")")
		if strings.HasPrefix(u, "https://") {
			seen[u] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for u := range seen {
		out = append(out, u)
	}
	sort.Strings(out)
	return out
}

func sectionRank(name string) int {
	if idx := slices.Index(sectionOrder, name); idx >= 0 {
		return idx
	}
	return len(sectionOrder)
}

// DiffSectionHashes computes added/removed line counts per section.
func DiffSectionHashes(prev, curr map[string][]string) map[string]SectionDiff {
	keys := make(map[string]struct{}, len(prev)+len(curr))
	for k := range prev {
		keys[k] = struct{}{}
	}
	for k := range curr {
		keys[k] = struct{}{}
	}
	sortedKeys := make([]string, 0, len(keys))
	for k := range keys {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Slice(sortedKeys, func(i, j int) bool {
		ri, rj := sectionRank(sortedKeys[i]), sectionRank(sortedKeys[j])
		if ri != rj {
			return ri < rj
		}
		return sortedKeys[i] < sortedKeys[j]
	})

	diff := make(map[string]SectionDiff)
	for _, sec := range sortedKeys {
		a := toSet(prev[sec])
		b := toSet(curr[sec])
		added := 0
		for h := range b {
			if _, ok := a[h]; !ok {
				added++
			}
		}
		removed := 0
		for h := range a {
			if _, ok := b[h]; !ok {
				removed++
			}
		}
		if added > 0 || removed > 0 {
			diff[sec] = SectionDiff{Added: added, Removed: removed}
		}
	}
	return diff
}

// FormatSectionDiff formats a compact Chinese summary (e.g. "规则 +0 -11 · 脚本 +1 -0").
func FormatSectionDiff(diff map[string]SectionDiff) string {
	keys := make([]string, 0, len(diff))
	for k := range diff {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ri, rj := sectionRank(keys[i]), sectionRank(keys[j])
		if ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, len(keys))
	for _, sec := range keys {
		label := sectionLabels[sec]
		if label == "" {
			label = sec
		}
		d := diff[sec]
		parts = append(parts, fmt.Sprintf("%s +%d -%d", label, d.Added, d.Removed))
	}
	return strings.Join(parts, " · ")
}

func toSet(items []string) map[string]struct{} {
	s := make(map[string]struct{}, len(items))
	for _, it := range items {
		s[it] = struct{}{}
	}
	return s
}

func utcNow() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func readJSONMap(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func loadModules(snapshotDir string) (map[string]any, map[string]map[string]any, error) {
	idx, err := readJSONMap(filepath.Join(snapshotDir, "catalog-index.json"))
	if err != nil {
		return nil, nil, fmt.Errorf("read catalog-index.json in %s: %w", snapshotDir, err)
	}
	modules := make(map[string]map[string]any)
	shards, _ := idx["shards"].([]any)
	for _, rawEntry := range shards {
		entry, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		fileName, _ := entry["file"].(string)
		if fileName == "" {
			continue
		}
		shard, err := readJSONMap(filepath.Join(snapshotDir, fileName))
		if err != nil {
			continue
		}
		rawFields, _ := shard["fields"].([]any)
		fields := make([]string, len(rawFields))
		for i, f := range rawFields {
			fields[i], _ = f.(string)
		}
		rows, _ := shard["rows"].([]any)
		for _, rawRow := range rows {
			row, ok := rawRow.([]any)
			if !ok || len(row) != len(fields) {
				continue
			}
			item := make(map[string]any, len(fields))
			for i, name := range fields {
				item[name] = row[i]
			}
			if id, _ := item["id"].(string); id != "" {
				modules[id] = item
			}
		}
	}
	return idx, modules, nil
}

func strVal(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func sourceNameKey(m map[string]any) string {
	sid := strings.TrimSpace(strVal(m, "sourceId"))
	name := strings.ToLower(strings.TrimSpace(strVal(m, "name")))
	if sid == "" || name == "" {
		return ""
	}
	return sid + "\x00" + name
}

func summarizeChange(prev, curr map[string]any, changed []string) string {
	if slices.Contains(changed, "version") {
		pv := strVal(prev, "version")
		if pv == "" {
			pv = "无版本"
		}
		cv := strVal(curr, "version")
		if cv == "" {
			cv = "无版本"
		}
		return fmt.Sprintf("版本 %s → %s", pv, cv)
	}
	onlyDesc := len(changed) > 0
	for _, f := range changed {
		if f != "description" && f != "name" && f != "categoryId" && f != "updatedAt" {
			onlyDesc = false
			break
		}
	}
	if onlyDesc {
		return "仅说明信息变化"
	}
	if slices.Contains(changed, "capabilities") || slices.Contains(changed, "riskFlags") {
		return "能力或风险标记变化"
	}
	if slices.Contains(changed, "requirements") || slices.Contains(changed, "platforms") {
		return "平台或依赖变化"
	}
	if slices.Contains(changed, "status") {
		return fmt.Sprintf("状态 %s → %s", strVal(prev, "status"), strVal(curr, "status"))
	}
	if slices.Contains(changed, "rawUrl") {
		return "上游链接变更"
	}
	return "元数据更新"
}

// TrackOptions configures TrackUpdates.
type TrackOptions struct {
	OutDir       string
	PrevDir      string
	MetaFile     string
	PrevMetaFile string
}

// TrackResult summarizes one changelog/status update run.
type TrackResult struct {
	Added          int
	Updated        int
	Removed        int
	Backfilled     int
	PurgedBackfill int
	Kept           int
}

// isBackfillOnlyUpdate suppresses pure parser/schema backfill noise so bulk
// metadata backfills cannot evict genuine upstream update events from changelog.json.
func isBackfillOnlyUpdate(prev, curr map[string]any, changed []string, secDiff map[string]SectionDiff) bool {
	if len(secDiff) > 0 {
		return false
	}
	if slices.Contains(changed, "status") || slices.Contains(changed, "rawUrl") {
		return false
	}
	prevSHA := strVal(prev, "blobSha")
	currSHA := strVal(curr, "blobSha")
	if prevSHA != "" && currSHA != "" && prevSHA == currSHA {
		return true
	}
	if len(changed) > 0 {
		allUpdatedAt := true
		for _, f := range changed {
			if f != "updatedAt" {
				allUpdatedAt = false
				break
			}
		}
		if allUpdatedAt && strVal(prev, "updatedAt") == "" {
			return true
		}
	}
	return false
}

// isLegacyBackfillNoiseEvent identifies historical pure-updatedAt backfill noise
// events in changelog.json so they can be purged on the next TrackUpdates run.
func isLegacyBackfillNoiseEvent(ev map[string]any) bool {
	if strVal(ev, "kind") != "updated" {
		return false
	}
	if rawSec, ok := ev["sectionDiff"]; ok && rawSec != nil {
		switch sd := rawSec.(type) {
		case map[string]any:
			if len(sd) > 0 {
				return false
			}
		case map[string]SectionDiff:
			if len(sd) > 0 {
				return false
			}
		default:
			return false
		}
	}
	switch fc := ev["fieldsChanged"].(type) {
	case []any:
		if len(fc) != 1 {
			return false
		}
		s, ok := fc[0].(string)
		if !ok || s != "updatedAt" {
			return false
		}
	case []string:
		if len(fc) != 1 || fc[0] != "updatedAt" {
			return false
		}
	default:
		return false
	}
	return strVal(ev, "prevVersion") == strVal(ev, "version")
}

func isHighValueEvent(ev map[string]any) bool {
	kind := strVal(ev, "kind")
	if kind == "added" || kind == "removed" {
		return true
	}
	if _, hasSec := ev["sectionDiff"]; hasSec {
		return true
	}
	if fields, ok := ev["fieldsChanged"].([]string); ok {
		for _, f := range fields {
			if f == "version" || f == "status" || f == "rawUrl" {
				return true
			}
		}
	}
	return false
}

func sortEventsByDateDescID(events []map[string]any) {
	sort.Slice(events, func(i, j int) bool {
		di := strVal(events[i], "updatedAt")
		dj := strVal(events[j], "updatedAt")
		if di != dj {
			if di == "" {
				return false
			}
			if dj == "" {
				return true
			}
			return di > dj
		}
		return strVal(events[i], "id") < strVal(events[j], "id")
	})
}

// TrackUpdates diffs OutDir against PrevDir (plus optional section hash files)
// and writes status.json and changelog.json into OutDir.
func TrackUpdates(opts TrackOptions) (TrackResult, error) {
	idx, currMods, err := loadModules(opts.OutDir)
	if err != nil {
		return TrackResult{}, err
	}

	var prevMods map[string]map[string]any
	prevStatus := map[string]any{}
	prevEvents := []any{}
	if opts.PrevDir != "" {
		if _, err := os.Stat(filepath.Join(opts.PrevDir, "catalog-index.json")); err == nil {
			_, prevMods, err = loadModules(opts.PrevDir)
			if err != nil {
				return TrackResult{}, err
			}
			if st, err := readJSONMap(filepath.Join(opts.PrevDir, "status.json")); err == nil && st != nil {
				prevStatus = st
			}
			if cl, err := readJSONMap(filepath.Join(opts.PrevDir, "changelog.json")); err == nil && cl != nil {
				if ev, ok := cl["events"].([]any); ok {
					prevEvents = ev
				}
			}
		}
	}

	var currSections, prevSections map[string]map[string][]string
	if opts.MetaFile != "" {
		if raw, err := os.ReadFile(opts.MetaFile); err == nil {
			var mf ModuleMetaFile
			if json.Unmarshal(raw, &mf) == nil {
				currSections = mf.SectionsByID
			}
		}
	}
	if opts.PrevMetaFile != "" {
		if raw, err := os.ReadFile(opts.PrevMetaFile); err == nil {
			var mf ModuleMetaFile
			if json.Unmarshal(raw, &mf) == nil {
				prevSections = mf.SectionsByID
			}
		}
	}

	now := strVal(idx, "generatedAt")
	if now == "" {
		now = utcNow()
	}

	var res TrackResult
	var newEvents []any

	if len(prevMods) > 0 {
		ids := make([]string, 0, len(currMods))
		currSourceNames := make(map[string]struct{}, len(currMods))
		for id, m := range currMods {
			ids = append(ids, id)
			if k := sourceNameKey(m); k != "" {
				currSourceNames[k] = struct{}{}
			}
		}
		sort.Strings(ids)

		prevSourceNames := make(map[string]struct{}, len(prevMods))
		for _, m := range prevMods {
			if k := sourceNameKey(m); k != "" {
				prevSourceNames[k] = struct{}{}
			}
		}

		// Added
		for _, id := range ids {
			if _, existed := prevMods[id]; existed {
				continue
			}
			m := currMods[id]
			if k := sourceNameKey(m); k != "" {
				if _, renamed := prevSourceNames[k]; renamed {
					continue
				}
			}
			res.Added++
			newEvents = append(newEvents, map[string]any{
				"id":            id,
				"kind":          "added",
				"detectedAt":    now,
				"name":          strVal(m, "name"),
				"sourceId":      strVal(m, "sourceId"),
				"sourceName":    strVal(m, "sourceName"),
				"categoryId":    strVal(m, "categoryId"),
				"sourceUrl":     strVal(m, "sourceUrl"),
				"rawUrl":        strVal(m, "rawUrl"),
				"version":       strVal(m, "version"),
				"updatedAt":     strVal(m, "updatedAt"),
				"changeSummary": "新增收录",
				"fieldsChanged": []string{},
			})
		}

		// Removed
		prevIDs := make([]string, 0, len(prevMods))
		for id := range prevMods {
			prevIDs = append(prevIDs, id)
		}
		sort.Strings(prevIDs)
		for _, id := range prevIDs {
			if _, still := currMods[id]; still {
				continue
			}
			m := prevMods[id]
			if k := sourceNameKey(m); k != "" {
				if _, renamed := currSourceNames[k]; renamed {
					continue
				}
			}
			res.Removed++
			newEvents = append(newEvents, map[string]any{
				"id":            id,
				"kind":          "removed",
				"detectedAt":    now,
				"name":          strVal(m, "name"),
				"sourceId":      strVal(m, "sourceId"),
				"sourceName":    strVal(m, "sourceName"),
				"categoryId":    strVal(m, "categoryId"),
				"sourceUrl":     strVal(m, "sourceUrl"),
				"rawUrl":        strVal(m, "rawUrl"),
				"prevVersion":   strVal(m, "version"),
				"version":       "",
				"updatedAt":     strVal(m, "updatedAt"),
				"changeSummary": "上游已移除",
				"fieldsChanged": []string{},
			})
		}

		// Updated
		for _, id := range ids {
			pm, existed := prevMods[id]
			if !existed {
				continue
			}
			cm := currMods[id]
			var changed []string
			for _, f := range trackedFields {
				if !reflect.DeepEqual(pm[f], cm[f]) {
					changed = append(changed, f)
				}
			}
			var secDiff map[string]SectionDiff
			if currSections != nil && prevSections != nil {
				if cs, ok1 := currSections[id]; ok1 {
					if ps, ok2 := prevSections[id]; ok2 {
						if d := DiffSectionHashes(ps, cs); len(d) > 0 {
							secDiff = d
						}
					}
				}
			}
			if len(changed) == 0 && len(secDiff) == 0 {
				continue
			}
			if isBackfillOnlyUpdate(pm, cm, changed, secDiff) {
				res.Backfilled++
				continue
			}
			res.Updated++
			summaryText := summarizeChange(pm, cm, changed)
			if len(secDiff) > 0 {
				diffText := FormatSectionDiff(secDiff)
				if len(changed) == 0 || summaryText == "元数据更新" {
					summaryText = diffText
				} else {
					summaryText = fmt.Sprintf("%s（%s）", summaryText, diffText)
				}
			}
			if changed == nil {
				changed = []string{}
			}
			ev := map[string]any{
				"id":            id,
				"kind":          "updated",
				"detectedAt":    now,
				"name":          strVal(cm, "name"),
				"sourceId":      strVal(cm, "sourceId"),
				"sourceName":    strVal(cm, "sourceName"),
				"categoryId":    strVal(cm, "categoryId"),
				"sourceUrl":     strVal(cm, "sourceUrl"),
				"rawUrl":        strVal(cm, "rawUrl"),
				"prevVersion":   strVal(pm, "version"),
				"version":       strVal(cm, "version"),
				"updatedAt":     strVal(cm, "updatedAt"),
				"changeSummary": summaryText,
				"fieldsChanged": changed,
			}
			if len(secDiff) > 0 {
				ev["sectionDiff"] = secDiff
			}
			newEvents = append(newEvents, ev)
		}
	}

	var tier0New, tier1New []map[string]any
	for _, rawEv := range newEvents {
		ev, ok := rawEv.(map[string]any)
		if !ok {
			continue
		}
		if isHighValueEvent(ev) {
			tier0New = append(tier0New, ev)
		} else {
			tier1New = append(tier1New, ev)
		}
	}
	sortEventsByDateDescID(tier0New)
	sortEventsByDateDescID(tier1New)
	if len(tier1New) > MaxMetadataOnlyEventsPerRun {
		tier1New = tier1New[:MaxMetadataOnlyEventsPerRun]
	}

	orderedNew := make([]any, 0, len(tier0New)+len(tier1New))
	for _, ev := range tier0New {
		orderedNew = append(orderedNew, ev)
	}
	for _, ev := range tier1New {
		orderedNew = append(orderedNew, ev)
	}

	filteredPrev := make([]any, 0, len(prevEvents))
	for _, rawEv := range prevEvents {
		if ev, ok := rawEv.(map[string]any); ok && isLegacyBackfillNoiseEvent(ev) {
			res.PurgedBackfill++
			continue
		}
		filteredPrev = append(filteredPrev, rawEv)
	}

	merged := make([]any, 0, min(len(orderedNew)+len(filteredPrev), MaxChangelogEvents))
	merged = append(merged, orderedNew...)
	merged = append(merged, filteredPrev...)
	if len(merged) > MaxChangelogEvents {
		merged = merged[:MaxChangelogEvents]
	}
	res.Kept = len(merged)

	changelog := map[string]any{
		"schemaVersion": 1,
		"generatedAt":   now,
		"events":        merged,
	}
	if err := writeJSON(filepath.Join(opts.OutDir, "changelog.json"), changelog); err != nil {
		return TrackResult{}, err
	}

	summary, _ := idx["summary"].(map[string]any)
	fallbacks, _ := summary["fallbackSources"].([]any)
	isolated, _ := summary["isolatedSources"].([]any)
	status := make(map[string]any, len(prevStatus)+2)
	for k, v := range prevStatus {
		status[k] = v
	}
	status["schemaVersion"] = 1
	// A fallback is a completed check, not proof that every source succeeded.
	lastSuccess := now
	if len(fallbacks)+len(isolated) > 0 {
		lastSuccess = ""
		if prior, ok := prevStatus["catalog"].(map[string]any); ok {
			lastSuccess = strVal(prior, "lastSuccessAt")
		}
	}
	status["catalog"] = map[string]any{
		"lastCheckedAt":   now,
		"lastSuccessAt":   lastSuccess,
		"snapshotVersion": strVal(idx, "snapshotVersion"),
		"totalSources":    intFromAny(summary["totalSources"]),
		"totalModules":    intFromAny(summary["totalModules"]),
		"fallbackSources": len(fallbacks),
		"isolatedSources": len(isolated),
		"degradedSources": len(fallbacks) + len(isolated),
		"unmappedCount":   intFromAny(summary["unmappedCount"]),
		"added":           res.Added,
		"updated":         res.Updated,
		"removed":         res.Removed,
	}
	if err := writeJSON(filepath.Join(opts.OutDir, "status.json"), status); err != nil {
		return TrackResult{}, err
	}
	return res, nil
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

// LinkCheckOptions configures CheckScriptLinks.
type LinkCheckOptions struct {
	URLsFile   string
	StatusFile string
	Workers    int
	Timeout    time.Duration
	Client     *http.Client
}

// LinkCheckResult summarizes external script URL probe results.
type LinkCheckResult struct {
	Probed  int
	OK      int
	Dead    int
	Unknown int
}

// ProbeURL performs HEAD with GET fallback on HTTP 405 or network error.
func ProbeURL(client *http.Client, target string) string {
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequest(method, target, nil)
		if err != nil {
			return "unknown"
		}
		req.Header.Set("User-Agent", linkCheckUA)
		resp, err := client.Do(req)
		if err != nil {
			if method == http.MethodHead {
				continue
			}
			return "unknown"
		}
		_ = resp.Body.Close()
		code := resp.StatusCode
		if code == http.StatusMethodNotAllowed && method == http.MethodHead {
			continue
		}
		if code >= 200 && code < 400 {
			return "ok"
		}
		if code == http.StatusNotFound || code == http.StatusGone || code == http.StatusUnavailableForLegalReasons {
			return "dead"
		}
		return "unknown"
	}
	return "unknown"
}

// CheckScriptLinks probes all https:// URLs in URLsFile and updates status.json's linkCheck slice.
func CheckScriptLinks(opts LinkCheckOptions) (LinkCheckResult, error) {
	raw, err := os.ReadFile(opts.URLsFile)
	if err != nil {
		return LinkCheckResult{}, err
	}
	var doc ModuleMetaFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return LinkCheckResult{}, err
	}
	seen := make(map[string]struct{}, len(doc.ScriptURLs))
	urls := make([]string, 0, len(doc.ScriptURLs))
	for _, u := range doc.ScriptURLs {
		if strings.HasPrefix(u, "https://") {
			if _, ok := seen[u]; !ok {
				seen[u] = struct{}{}
				urls = append(urls, u)
			}
		}
	}
	sort.Strings(urls)

	workers := opts.Workers
	if workers <= 0 {
		workers = 16
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}

	var mu sync.Mutex
	res := LinkCheckResult{Probed: len(urls)}
	var deadURLs []string
	if len(urls) > 0 {
		jobs := make(chan string, len(urls))
		for _, u := range urls {
			jobs <- u
		}
		close(jobs)

		var wg sync.WaitGroup
		n := min(workers, len(urls))
		for range n {
			wg.Go(func() {
				for u := range jobs {
					outcome := ProbeURL(client, u)
					mu.Lock()
					switch outcome {
					case "ok":
						res.OK++
					case "dead":
						res.Dead++
						deadURLs = append(deadURLs, u)
					default:
						res.Unknown++
					}
					mu.Unlock()
				}
			})
		}
		wg.Wait()
	}
	sort.Strings(deadURLs)
	if deadURLs == nil {
		deadURLs = []string{}
	}

	now := utcNow()
	status := map[string]any{"schemaVersion": 1}
	if prev, err := readJSONMap(opts.StatusFile); err == nil && prev != nil {
		status = prev
	}
	status["schemaVersion"] = 1
	status["linkCheck"] = map[string]any{
		"lastSuccessAt": now,
		"probed":        res.Probed,
		"ok":            res.OK,
		"dead":          res.Dead,
		"unknown":       res.Unknown,
		"note":          "链接可达不代表脚本或模块功能有效。",
	}
	if err := writeJSON(opts.StatusFile, status); err != nil {
		return LinkCheckResult{}, err
	}
	deadPath := filepath.Join(filepath.Dir(opts.StatusFile), "dead-links.json")
	if err := writeJSON(deadPath, map[string]any{
		"schemaVersion": 1,
		"generatedAt":   now,
		"count":         len(deadURLs),
		"deadUrls":      deadURLs,
	}); err != nil {
		return LinkCheckResult{}, err
	}
	return res, nil
}
