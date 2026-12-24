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
