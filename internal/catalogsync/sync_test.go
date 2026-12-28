package catalogsync

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type selectiveFailTransport struct {
	fail map[string]bool
}

func (s *selectiveFailTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	path := req.URL.Path
	for repo := range s.fail {
		if s.fail[repo] && strings.Contains(path, "/repos/"+repo+"/") {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader([]byte(`{"message":"Not Found"}`))), Header: make(http.Header)}, nil
		}
	}
	var body []byte
	if strings.Contains(path, "/git/trees/") {
		repo := strings.SplitN(strings.TrimPrefix(path, "/repos/"), "/git/", 2)[0]
		body, _ = json.Marshal(map[string]any{
			"sha":  "head-" + repo,
			"tree": []map[string]any{{"type": "blob", "path": "m.sgmodule", "sha": "blob-" + repo}},
		})
	} else {
		body, _ = json.Marshal(map[string]any{"encoding": "base64", "content": "IyFuYW1lPU1vZAo="})
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
}

func TestIsolatedAndFallbackSourcesInIndex(t *testing.T) {
	dir := t.TempDir()
	taxonomy := filepath.Join("..", "..", "catalog", "taxonomy.json")
	good := SourceConfig{SourceID: "good", SourceType: "third_party", Adapter: "github-repo", Name: "Good", Repo: "org/good", Branch: "main", Enabled: true}
	bad := SourceConfig{SourceID: "bad", SourceType: "third_party", Adapter: "github-repo", Name: "Bad", Repo: "org/bad", Branch: "main", Enabled: true}
	registry := filepath.Join(dir, "sources.json")
	writeRegistry := func(srcs ...SourceConfig) {
		t.Helper()
		raw, err := json.Marshal(SourcesDoc{SchemaVersion: 1, Sources: srcs})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(registry, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tr := &selectiveFailTransport{fail: map[string]bool{}}
	client := &http.Client{Transport: tr}
	writeRegistry(good)
	base := filepath.Join(dir, "base")
	idx, err := BuildSnapshot(BuildOptions{TaxonomyPath: taxonomy, SourcesPath: registry, OutDir: base, Workers: 1, Client: client})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(base, "catalog-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var indexDoc map[string]any
	if err := json.Unmarshal(raw, &indexDoc); err != nil {
		t.Fatal(err)
	}
	iso, ok := indexDoc["summary"].(map[string]any)["isolatedSources"].([]any)
	if !ok || iso == nil || len(iso) != 0 {
		t.Fatalf("expected isolatedSources to serialize as [], got: %T %v", indexDoc["summary"].(map[string]any)["isolatedSources"], iso)
	}
	prevRef := idx.Inputs["good"]
	if prevRef == "" || idx.Inputs["good"] == "fallback" {
		t.Fatalf("expected upstream ref in inputs, got %q", prevRef)
	}

	// Unseen source failure is isolated rather than marked fallback and does not enter inputs.
	writeRegistry(good, bad)
	tr.fail["org/bad"] = true
	fbDir := filepath.Join(dir, "fallback")
	fb, err := BuildSnapshot(BuildOptions{TaxonomyPath: taxonomy, SourcesPath: registry, OutDir: fbDir, PreviousDir: base, Workers: 1, Client: client})
	if err != nil {
		t.Fatal(err)
	}
	if len(fb.Summary.IsolatedSources) != 1 || fb.Summary.IsolatedSources[0] != "bad" {
		t.Fatalf("expected bad source isolated, got %+v", fb.Summary)
	}
	if len(fb.Summary.FallbackSources) != 0 {
		t.Fatalf("new unseen source must not be marked fallback: %+v", fb.Summary.FallbackSources)
	}
	if _, ok := fb.Inputs["bad"]; ok {
		t.Fatalf("isolated source must not appear in inputs: %+v", fb.Inputs)
	}
	if _, err := VerifySnapshot(fbDir); err != nil {
		t.Fatalf("snapshot with isolated source failed verification: %v", err)
	}

	// Known source failure falls back to previous shards and keeps inputs pointed at previous ref.
	writeRegistry(good)
	tr.fail["org/good"] = true
	fbKnown := filepath.Join(dir, "fallback-known")
	fk, err := BuildSnapshot(BuildOptions{TaxonomyPath: taxonomy, SourcesPath: registry, OutDir: fbKnown, PreviousDir: base, Workers: 1, Client: client})
	if err != nil {
		t.Fatal(err)
	}
	if len(fk.Summary.FallbackSources) != 1 || fk.Summary.FallbackSources[0] != "good" || len(fk.Summary.IsolatedSources) != 0 {
		t.Fatalf("unexpected fallback summary: %+v", fk.Summary)
	}
	if fk.Inputs["good"] != prevRef {
		t.Fatalf("fallback inputs ref = %q, want previous ref %q", fk.Inputs["good"], prevRef)
	}
}

func TestMakeSourceModuleID(t *testing.T) {
	if got := MakeSourceModuleID("Surge/Zhihu.sgmodule"); got != "surge--zhihu" {
		t.Fatalf("got %q", got)
	}
	if got := MakeSourceModuleID("中文模块.sgmodule"); got == "" || len(got) > 64 {
		t.Fatalf("unexpected non-ascii id: %q", got)
	}
}

func TestParseSGModule(t *testing.T) {
	src := SourceConfig{
		SourceID:   "demo",
		SourceType: "third_party",
		Name:       "Demo",
		Repo:       "example/repo",
		Branch:     "main",
	}
	mod := `#!name=知乎净化
#!desc=去广告与信息流净化
#!version=1.2.3
#!system=ios
#!tags=去广告,知乎
#!icon=https://github.com/example/icons/raw/main/zhihu.png
[Rule]
DOMAIN,example.com,REJECT
[MITM]
hostname = %APPEND% example.com
`
	rec := ParseSGModule(mod, "modules/zhihu.sgmodule", src, "2026-12-23T00:00:00Z", "abc123")
	if rec["id"] != "demo:modules--zhihu" {
		t.Fatalf("unexpected id: %v", rec["id"])
	}
	if rec["version"] != "1.2.3" {
		t.Fatalf("unexpected version: %v", rec["version"])
	}
	if rec["rawUrl"] != "https://raw.githubusercontent.com/example/repo/main/modules/zhihu.sgmodule" {
		t.Fatalf("unexpected rawUrl: %v", rec["rawUrl"])
	}
	if rec["_icon"] != "https://raw.githubusercontent.com/example/icons/main/zhihu.png" {
		t.Fatalf("unexpected icon: %v", rec["_icon"])
	}
}

func TestVerifyExistingDistSnapshot(t *testing.T) {
	distDir := filepath.Join("..", "..", "catalog", "dist")
	if _, err := os.Stat(filepath.Join(distDir, "catalog-index.json")); err != nil {
		t.Skip("catalog/dist/catalog-index.json not present")
	}
	idx, err := VerifySnapshot(distDir)
	if err != nil {
		t.Fatalf("VerifySnapshot failed on real dist: %v", err)
	}
	if idx.Summary.TotalSources == 0 || idx.Summary.TotalModules == 0 {
		t.Fatalf("unexpected empty summary: %+v", idx.Summary)
	}
	t.Logf("verified real snapshot %s: %d sources, %d modules",
		idx.SnapshotVersion, idx.Summary.TotalSources, idx.Summary.TotalModules)
}
