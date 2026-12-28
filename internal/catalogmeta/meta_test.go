package catalogmeta

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseAndDiffSectionHashes(t *testing.T) {
	oldMod := `[Rule]
# comment ignored
DOMAIN,a.com,REJECT
DOMAIN,b.com,REJECT
[Script]
foo = type=http-response,script-path=https://example.com/a.js
`
	newMod := `[Rule]
DOMAIN,a.com,REJECT
[Script]
foo = type=http-response,script-path=https://example.com/b.js
`
	diff := DiffSectionHashes(ParseSectionHashes(oldMod), ParseSectionHashes(newMod))
	if diff["Rule"] != (SectionDiff{Added: 0, Removed: 1}) {
		t.Fatalf("unexpected Rule diff: %+v", diff["Rule"])
	}
	if diff["Script"] != (SectionDiff{Added: 1, Removed: 1}) {
		t.Fatalf("unexpected Script diff: %+v", diff["Script"])
	}
	got := FormatSectionDiff(diff)
	if got != "规则 +0 -1 · 脚本 +1 -1" {
		t.Fatalf("unexpected format: %q", got)
	}
}

func TestExtractScriptURLs(t *testing.T) {
	mod := `foo = script-path=https://example.com/a.js, requires-body=1
bar = script-path = https://example.com/b.js
dup = script-path=https://example.com/a.js
`
	urls := ExtractScriptURLs(mod)
	if len(urls) != 2 || urls[0] != "https://example.com/a.js" || urls[1] != "https://example.com/b.js" {
		t.Fatalf("unexpected urls: %v", urls)
	}
}

func TestProbeURL(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
		case "/dead":
			w.WriteHeader(http.StatusNotFound)
		case "/head405":
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	client := srv.Client()
	client.Timeout = 5 * time.Second
	if got := ProbeURL(client, srv.URL+"/ok"); got != "ok" {
		t.Fatalf("/ok => %q", got)
	}
	if got := ProbeURL(client, srv.URL+"/dead"); got != "dead" {
		t.Fatalf("/dead => %q", got)
	}
	if got := ProbeURL(client, srv.URL+"/head405"); got != "ok" {
		t.Fatalf("/head405 => %q", got)
	}
	if got := ProbeURL(client, srv.URL+"/forbidden"); got != "unknown" {
		t.Fatalf("/forbidden => %q", got)
	}
}

func TestTrackUpdates(t *testing.T) {
	tmp := t.TempDir()
	prev := filepath.Join(tmp, "prev")
	curr := filepath.Join(tmp, "curr")
	_ = os.MkdirAll(prev, 0o755)
	_ = os.MkdirAll(curr, 0o755)

	writeSnap := func(dir, ver, desc string) {
		idx := map[string]any{
			"snapshotVersion": "snap-test",
			"generatedAt":     "2026-12-23T10:00:00Z",
			"shards":          []any{map[string]any{"file": "catalog-a.json"}},
			"summary": map[string]any{
				"totalSources":    1,
				"totalModules":    1,
				"fallbackSources": []any{},
				"unmappedCount":   0,
			},
		}
		shard := map[string]any{
			"fields": []any{"id", "name", "version", "description"},
			"rows":   []any{[]any{"a:mod1", "Mod 1", ver, desc}},
		}
		b1, _ := json.Marshal(idx)
		b2, _ := json.Marshal(shard)
		_ = os.WriteFile(filepath.Join(dir, "catalog-index.json"), b1, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "catalog-a.json"), b2, 0o644)
	}

	writeSnap(prev, "1.0.0", "old desc")
	writeSnap(curr, "1.1.0", "new desc")

	res, err := TrackUpdates(TrackOptions{OutDir: curr, PrevDir: prev})
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 0 || res.Updated != 1 || res.Removed != 0 || res.Kept != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	// A first-time source failure is not a successful complete crawl.
	prior := map[string]any{"catalog": map[string]any{"lastSuccessAt": "2026-12-23T00:00:00Z"}}
	if err := writeJSON(filepath.Join(prev, "status.json"), prior); err != nil {
		t.Fatal(err)
	}
	idx, err := os.ReadFile(filepath.Join(curr, "catalog-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(idx, &doc); err != nil {
		t.Fatal(err)
	}
	doc["summary"].(map[string]any)["isolatedSources"] = []any{"bad"}
	if err := writeJSON(filepath.Join(curr, "catalog-index.json"), doc); err != nil {
		t.Fatal(err)
	}
	if _, err := TrackUpdates(TrackOptions{OutDir: curr, PrevDir: prev}); err != nil {
		t.Fatal(err)
	}
	var status map[string]any
	raw, err := os.ReadFile(filepath.Join(curr, "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &status); err != nil {
		t.Fatal(err)
	}
	c := status["catalog"].(map[string]any)
	if c["lastSuccessAt"] != "2026-12-23T00:00:00Z" || c["isolatedSources"] != float64(1) || c["fallbackSources"] != float64(0) {
		t.Fatalf("bad degradation status: %v", c)
	}
}

func TestTrackUpdatesFiltersBackfillNoiseAndPreservesRealEvents(t *testing.T) {
	tmp := t.TempDir()
	prev := filepath.Join(tmp, "prev")
	curr := filepath.Join(tmp, "curr")
	_ = os.MkdirAll(prev, 0o755)
	_ = os.MkdirAll(curr, 0o755)

	fields := []any{"id", "name", "version", "updatedAt", "description", "blobSha"}
	prevRows := make([]any, 0, 603)
	currRows := make([]any, 0, 603)
	for i := 0; i < 600; i++ {
		id := "s:mod-" + string(rune('a'+(i%26))) + "-" + jsonNumber(i)
		prevRows = append(prevRows, []any{id, "Backfill", "", "", "desc", ""})
		currRows = append(currRows, []any{id, "Backfill", "", "2026-12-20", "desc", ""})
	}
	// Real update 1: version bump (NodeSeek)
	prevRows = append(prevRows, []any{"s:nodeseek", "NodeSeek签到", "1.9.0", "2026-12-01", "d", "sha-old-1"})
	currRows = append(currRows, []any{"s:nodeseek", "NodeSeek签到", "2.0.0", "2026-12-24", "d", "sha-new-1"})
	// Real update 2: sectionDiff (Hey News)
	prevRows = append(prevRows, []any{"s:heynews", "Hey News!", "6", "2026-12-20", "d", "sha-old-2"})
	currRows = append(currRows, []any{"s:heynews", "Hey News!", "7", "2026-12-24", "d", "sha-new-2"})
	// Reparse with identical blobSha must be suppressed
	prevRows = append(prevRows, []any{"s:reparse", "Reparse", "1.0.0", "", "old", "sha-same"})
	currRows = append(currRows, []any{"s:reparse", "Reparse", "1.0.0", "2026-12-24", "new", "sha-same"})

	writeSnap := func(dir string, rows []any) {
		idx := map[string]any{
			"snapshotVersion": "snap-test",
			"generatedAt":     "2026-12-24T17:00:00Z",
			"shards":          []any{map[string]any{"file": "catalog-s.json"}},
			"summary":         map[string]any{"totalSources": 1, "totalModules": len(rows), "fallbackSources": []any{}, "unmappedCount": 0},
		}
		b1, _ := json.Marshal(idx)
		b2, _ := json.Marshal(map[string]any{"fields": fields, "rows": rows})
		_ = os.WriteFile(filepath.Join(dir, "catalog-index.json"), b1, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "catalog-s.json"), b2, 0o644)
	}
	writeSnap(prev, prevRows)
	writeSnap(curr, currRows)

	prior := map[string]any{
		"schemaVersion": 1,
		"events": []any{
			map[string]any{"id": "s:heynews-prev", "kind": "updated", "changeSummary": "历史记录"},
		},
	}
	if err := writeJSON(filepath.Join(prev, "changelog.json"), prior); err != nil {
		t.Fatal(err)
	}
	prevMeta := filepath.Join(tmp, "prev-meta.json")
	currMeta := filepath.Join(tmp, "curr-meta.json")
	_ = writeJSON(prevMeta, ModuleMetaFile{SectionsByID: map[string]map[string][]string{"s:heynews": {"Rule": {"aaa"}}}})
	_ = writeJSON(currMeta, ModuleMetaFile{SectionsByID: map[string]map[string][]string{"s:heynews": {"Rule": {"aaa", "bbb"}}}})

	res, err := TrackUpdates(TrackOptions{OutDir: curr, PrevDir: prev, MetaFile: currMeta, PrevMetaFile: prevMeta})
	if err != nil {
		t.Fatal(err)
	}
	if res.Backfilled != 601 {
		t.Fatalf("Backfilled = %d, want 601", res.Backfilled)
	}
	if res.Updated != 2 {
		t.Fatalf("Updated = %d, want 2", res.Updated)
	}
	if res.Kept != 3 {
		t.Fatalf("Kept = %d, want 3 (2 new + 1 history)", res.Kept)
	}
	cl, err := readJSONMap(filepath.Join(curr, "changelog.json"))
	if err != nil {
		t.Fatal(err)
	}
	events := cl["events"].([]any)
	seen := map[string]bool{}
	for _, raw := range events {
		seen[strVal(raw.(map[string]any), "id")] = true
	}
	for _, wantID := range []string{"s:nodeseek", "s:heynews", "s:heynews-prev"} {
		if !seen[wantID] {
			t.Fatalf("missing expected event %q in %v", wantID, seen)
		}
	}
}

func TestTrackUpdatesGenuineDateChangeAndTier1Cap(t *testing.T) {
	tmp := t.TempDir()
	prev := filepath.Join(tmp, "prev")
	curr := filepath.Join(tmp, "curr")
	_ = os.MkdirAll(prev, 0o755)
	_ = os.MkdirAll(curr, 0o755)

	fields := []any{"id", "name", "version", "updatedAt", "description", "blobSha"}
	prevRows := []any{}
	currRows := []any{}
	// 150 Tier 1 metadata-only description updates
	for i := 0; i < 150; i++ {
		id := "s:desc-" + jsonNumber(i)
		prevRows = append(prevRows, []any{id, "Desc", "1.0.0", "2026-12-01", "old", "sha-a-" + jsonNumber(i)})
		currRows = append(currRows, []any{id, "Desc", "1.0.0", "2026-12-01", "new", "sha-b-" + jsonNumber(i)})
	}
	// Genuine updatedAt change with different blobSha
	prevRows = append(prevRows, []any{"s:date", "DateMod", "1.0.0", "2025-01-01", "d", "sha-d1"})
	currRows = append(currRows, []any{"s:date", "DateMod", "1.0.0", "2026-12-24", "d", "sha-d2"})
	// High-value Tier 0 version update
	prevRows = append(prevRows, []any{"s:ver", "VerMod", "1.0.0", "2026-12-01", "d", "sha-v1"})
	currRows = append(currRows, []any{"s:ver", "VerMod", "1.1.0", "2026-12-24", "d", "sha-v2"})

	writeSnap := func(dir string, rows []any) {
		idx := map[string]any{
			"snapshotVersion": "snap-test",
			"generatedAt":     "2026-12-24T17:00:00Z",
			"shards":          []any{map[string]any{"file": "catalog-s.json"}},
			"summary":         map[string]any{"totalSources": 1, "totalModules": len(rows), "fallbackSources": []any{}, "unmappedCount": 0},
		}
		b1, _ := json.Marshal(idx)
		b2, _ := json.Marshal(map[string]any{"fields": fields, "rows": rows})
		_ = os.WriteFile(filepath.Join(dir, "catalog-index.json"), b1, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "catalog-s.json"), b2, 0o644)
	}
	writeSnap(prev, prevRows)
	writeSnap(curr, currRows)

	res, err := TrackUpdates(TrackOptions{OutDir: curr, PrevDir: prev})
	if err != nil {
		t.Fatal(err)
	}
	if res.Backfilled != 0 {
		t.Fatalf("Backfilled = %d, want 0", res.Backfilled)
	}
	if res.Updated != 152 {
		t.Fatalf("Updated = %d, want 152", res.Updated)
	}
	if res.Kept != MaxMetadataOnlyEventsPerRun+1 {
		t.Fatalf("Kept = %d, want %d (1 Tier0 + %d capped Tier1)", res.Kept, MaxMetadataOnlyEventsPerRun+1, MaxMetadataOnlyEventsPerRun)
	}
	cl, err := readJSONMap(filepath.Join(curr, "changelog.json"))
	if err != nil {
		t.Fatal(err)
	}
	events := cl["events"].([]any)
	firstID := strVal(events[0].(map[string]any), "id")
	if firstID != "s:ver" {
		t.Fatalf("first event = %q, want Tier0 s:ver", firstID)
	}
	secondID := strVal(events[1].(map[string]any), "id")
	if secondID != "s:date" {
		t.Fatalf("second event = %q, want genuine updatedAt s:date", secondID)
	}
}

func TestTrackUpdatesLifecycleTransitionsNotSuppressedBySameBlobSHA(t *testing.T) {
	tmp := t.TempDir()
	prev := filepath.Join(tmp, "prev")
	curr := filepath.Join(tmp, "curr")
	_ = os.MkdirAll(prev, 0o755)
	_ = os.MkdirAll(curr, 0o755)

	fields := []any{"id", "name", "version", "updatedAt", "description", "status", "rawUrl", "blobSha"}
	prevRows := []any{
		[]any{"s:dep", "DepMod", "1.0.0", "2026-12-01", "d", "active", "https://example.com/dep.sgmodule", "sha-same-1"},
		[]any{"s:url", "URLMod", "1.0.0", "2026-12-01", "d", "active", "https://example.com/old.sgmodule", "sha-same-2"},
		[]any{"s:meta", "MetaMod", "1.0.0", "2026-12-01", "old desc", "active", "https://example.com/meta.sgmodule", "sha-same-3"},
	}
	currRows := []any{
		[]any{"s:dep", "DepMod", "1.0.0", "2026-12-01", "d", "deprecated", "https://example.com/dep.sgmodule", "sha-same-1"},
		[]any{"s:url", "URLMod", "1.0.0", "2026-12-01", "d", "active", "https://example.com/new.sgmodule", "sha-same-2"},
		[]any{"s:meta", "MetaMod", "1.0.0", "2026-12-28", "new desc", "active", "https://example.com/meta.sgmodule", "sha-same-3"},
	}

	writeSnap := func(dir string, rows []any) {
		idx := map[string]any{
			"snapshotVersion": "snap-test",
			"generatedAt":     "2026-12-28T08:00:00Z",
			"shards":          []any{map[string]any{"file": "catalog-s.json"}},
			"summary":         map[string]any{"totalSources": 1, "totalModules": len(rows), "fallbackSources": []any{}, "unmappedCount": 0},
		}
		b1, _ := json.Marshal(idx)
		b2, _ := json.Marshal(map[string]any{"fields": fields, "rows": rows})
		_ = os.WriteFile(filepath.Join(dir, "catalog-index.json"), b1, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "catalog-s.json"), b2, 0o644)
	}
	writeSnap(prev, prevRows)
	writeSnap(curr, currRows)

	res, err := TrackUpdates(TrackOptions{OutDir: curr, PrevDir: prev})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 2 {
		t.Fatalf("Updated = %d, want 2 (status + rawUrl transitions)", res.Updated)
	}
	if res.Backfilled != 1 {
		t.Fatalf("Backfilled = %d, want 1 (same blobSha desc/updatedAt only)", res.Backfilled)
	}
	if res.Kept != 2 {
		t.Fatalf("Kept = %d, want 2", res.Kept)
	}

	cl, err := readJSONMap(filepath.Join(curr, "changelog.json"))
	if err != nil {
		t.Fatal(err)
	}
	events := cl["events"].([]any)
	if len(events) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(events))
	}
	// Both status and rawUrl events are Tier 0 and sorted by date desc, id asc.
	first := events[0].(map[string]any)
	second := events[1].(map[string]any)
	if strVal(first, "id") != "s:dep" || strVal(first, "changeSummary") != "状态 active → deprecated" {
		t.Fatalf("unexpected first event: %v", first)
	}
	if strVal(second, "id") != "s:url" || strVal(second, "changeSummary") != "上游链接变更" {
		t.Fatalf("unexpected second event: %v", second)
	}
}

func TestTrackUpdatesPurgesLegacyBackfillNoiseEvents(t *testing.T) {
	tmp := t.TempDir()
	prev := filepath.Join(tmp, "prev")
	curr := filepath.Join(tmp, "curr")
	_ = os.MkdirAll(prev, 0o755)
	_ = os.MkdirAll(curr, 0o755)

	fields := []any{"id", "name", "version", "updatedAt", "description", "blobSha"}
	rows := []any{
		[]any{"s:keep", "KeepMod", "1.0.0", "2026-12-01", "d", "sha-1"},
	}
	writeSnap := func(dir string) {
		idx := map[string]any{
			"snapshotVersion": "snap-test",
			"generatedAt":     "2026-12-28T08:00:00Z",
			"shards":          []any{map[string]any{"file": "catalog-s.json"}},
			"summary":         map[string]any{"totalSources": 1, "totalModules": len(rows), "fallbackSources": []any{}, "unmappedCount": 0},
		}
		b1, _ := json.Marshal(idx)
		b2, _ := json.Marshal(map[string]any{"fields": fields, "rows": rows})
		_ = os.WriteFile(filepath.Join(dir, "catalog-index.json"), b1, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "catalog-s.json"), b2, 0o644)
	}
	writeSnap(prev)
	writeSnap(curr)

	genuine := []map[string]any{
		{"id": "s:added-1", "kind": "added", "prevVersion": "", "version": "1.0.0", "fieldsChanged": []any{}},
		{"id": "s:removed-1", "kind": "removed", "prevVersion": "1.0.0", "version": "", "fieldsChanged": []any{}},
		{"id": "s:secdiff-1", "kind": "updated", "prevVersion": "1.0.0", "version": "1.0.0", "fieldsChanged": []any{"updatedAt"}, "sectionDiff": map[string]any{"Rule": map[string]any{"added": 1, "removed": 0}}},
		{"id": "s:ver-1", "kind": "updated", "prevVersion": "1.0.0", "version": "1.1.0", "fieldsChanged": []any{"updatedAt"}},
	}
	prevEvents := make([]any, 0, 466+len(genuine))
	prevEvents = append(prevEvents, genuine[0], genuine[1])
	for i := 0; i < 466; i++ {
		ev := map[string]any{
			"id":            "s:noise-" + jsonNumber(i),
			"kind":          "updated",
			"prevVersion":   "1.0.0",
			"version":       "1.0.0",
			"fieldsChanged": []any{"updatedAt"},
		}
		if i%3 == 0 {
			ev["sectionDiff"] = map[string]any{}
		} else if i%3 == 1 {
			ev["sectionDiff"] = nil
		}
		prevEvents = append(prevEvents, ev)
	}
	prevEvents = append(prevEvents, genuine[2], genuine[3])

	if err := writeJSON(filepath.Join(prev, "changelog.json"), map[string]any{"schemaVersion": 1, "events": prevEvents}); err != nil {
		t.Fatal(err)
	}

	res, err := TrackUpdates(TrackOptions{OutDir: curr, PrevDir: prev})
	if err != nil {
		t.Fatal(err)
	}
	if res.PurgedBackfill != 466 {
		t.Fatalf("PurgedBackfill = %d, want 466", res.PurgedBackfill)
	}
	if res.Kept != len(genuine) {
		t.Fatalf("Kept = %d, want %d", res.Kept, len(genuine))
	}

	cl, err := readJSONMap(filepath.Join(curr, "changelog.json"))
	if err != nil {
		t.Fatal(err)
	}
	events := cl["events"].([]any)
	wantIDs := []string{"s:added-1", "s:removed-1", "s:secdiff-1", "s:ver-1"}
	if len(events) != len(wantIDs) {
		t.Fatalf("len(events) = %d, want %d", len(events), len(wantIDs))
	}
	for i, wantID := range wantIDs {
		gotID := strVal(events[i].(map[string]any), "id")
		if gotID != wantID {
			t.Fatalf("events[%d].id = %q, want %q", i, gotID, wantID)
		}
	}
}

func jsonNumber(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
