package catalogsync

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type staticTransport struct {
	mu        sync.Mutex
	tree      []map[string]any
	head      string
	blobs     map[string]string
	blobCalls int
}

func (s *staticTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body any
	if strings.Contains(req.URL.Path, "/git/trees/") {
		body = map[string]any{"tree": s.tree, "sha": s.head}
	} else if strings.Contains(req.URL.Path, "/git/blobs/") {
		s.mu.Lock()
		s.blobCalls++
		s.mu.Unlock()
		sha := filepath.Base(req.URL.Path)
		text, ok := s.blobs[sha]
		if !ok {
			return nil, fmt.Errorf("unexpected blob: %s", sha)
		}
		body = map[string]any{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(text))}
	} else {
		return nil, fmt.Errorf("unexpected request %s", req.URL)
	}
	raw, _ := json.Marshal(body)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw)), Header: make(http.Header)}, nil
}

func TestSemanticNoopColdWarmThreeCyclesAndRealChanges(t *testing.T) {
	dir := t.TempDir()
	registry := filepath.Join(dir, "sources.json")
	authors := filepath.Join(dir, "authors.json")
	taxonomy := filepath.Join("..", "..", "catalog", "taxonomy.json")
	cfg := SourceConfig{SourceID: "demo", SourceType: "third_party", Adapter: "github-repo", Name: "Demo", Repo: "example/repo", Branch: "main", Enabled: true}
	write := func(path string, v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(registry, SourcesDoc{SchemaVersion: 1, Sources: []SourceConfig{cfg}})
	write(authors, map[string]any{"authors": []any{}})
	tr := &staticTransport{head: "tree-one", tree: []map[string]any{
		{"type": "blob", "path": "a.sgmodule", "sha": "same"},
		{"type": "blob", "path": "b.sgmodule", "sha": "same"},
	}, blobs: map[string]string{"same": "#!name=Example\n[Rule]\nDOMAIN,example.org,DIRECT", "changed": "#!name=Example\n[Rule]\nDOMAIN,example.net,DIRECT"}}
	client := &http.Client{Transport: tr}
	cache := filepath.Join(dir, "cache.json")
	build := func(name, previous, cachePath string) (string, string, *IndexDoc) {
		t.Helper()
		out := filepath.Join(dir, name)
		idx, err := BuildSnapshot(BuildOptions{TaxonomyPath: taxonomy, SourcesPath: registry, OutDir: out, PreviousDir: previous, CacheFile: cachePath, Workers: 1, Client: client})
		if err != nil {
			t.Fatal(err)
		}
		if idx.Summary.TotalModules != 2 {
			t.Fatalf("two paths with same blob must be two modules: %+v", idx.Summary)
		}
		digest, err := SemanticDigest(out, registry, authors)
		if err != nil {
			t.Fatal(err)
		}
		return out, digest, idx
	}
	base, digest, idx := build("base", "", cache)
	tr.head = "unrelated-tree"
	tr.tree[0], tr.tree[1] = tr.tree[1], tr.tree[0]
	for i, c := range []string{cache, "", cache} {
		out, next, nidx := build(fmt.Sprintf("noop%d", i), base, c)
		if next != digest || nidx.SnapshotVersion != idx.SnapshotVersion {
			t.Fatalf("false change cycle %d", i)
		}
		a, _ := os.ReadFile(filepath.Join(base, "catalog-demo.json"))
		b, _ := os.ReadFile(filepath.Join(out, "catalog-demo.json"))
		if !bytes.Equal(a, b) {
			t.Fatalf("cold/warm bytes drift %d", i)
		}
	}
	t.Run("policy-only updates", func(t *testing.T) {
		check := func() string {
			t.Helper()
			got, err := SemanticDigest(base, registry, authors)
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		write(filepath.Join(dir, "health.json"), map[string]any{"lastCheckedAt": "later"})
		if check() != digest {
			t.Fatal("health changed business digest")
		}
		for _, name := range []string{"aliases.json", "provenance.json", "icon-overrides.json", "legacy-id-aliases.json"} {
			path := filepath.Join(dir, name)
			put := func(raw string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
			}
			put(`{"schemaVersion":1,"aliases":[],"sources":{}}`)
			first := check()
			if first == digest {
				t.Fatalf("adding %s did not change digest", name)
			}
			put(`{ "sources": {}, "aliases": [], "schemaVersion": 1 }`)
			if check() != first {
				t.Fatalf("formatting %s changed digest", name)
			}
			if name == "aliases.json" {
				put(`{"schemaVersion":1,"aliases":[],"sources":{},"tombstones":[{"moduleId":"demo:a"}]}`)
			} else {
				put(`{"schemaVersion":1,"aliases":[],"sources":{"demo":{"provenanceStatus":"converted-hold"}}}`)
			}
			if check() == first {
				t.Fatalf("editing %s did not change digest", name)
			}
			for _, bad := range []string{"{", "null", `{"schemaVersion":2}`} {
				put(bad)
				if _, err := SemanticDigest(base, registry, authors); err == nil {
					t.Fatalf("accepted bad %s", name)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if check() != digest {
				t.Fatalf("removing %s did not restore digest", name)
			}
		}
	})
	// Script-only content update must publish even with identical metadata.
	tr.tree[0]["sha"] = "changed"
	_, next, _ := build("script-changed", base, cache)
	if next == digest {
		t.Fatal("script-only change was ignored")
	}
	// Identical blob, new path -> new ID and URLs; registry change also invalidates cache.
	tr.tree[0]["path"] = "c.sgmodule"
	cfg.Name = "Changed"
	write(registry, SourcesDoc{SchemaVersion: 1, Sources: []SourceConfig{cfg}})
	out, _, _ := build("rename", base, cache)
	raw, _ := os.ReadFile(filepath.Join(out, "catalog-demo.json"))
	if !bytes.Contains(raw, []byte("demo:c")) || bytes.Contains(raw, []byte("demo:b")) || !bytes.Contains(raw, []byte("Changed")) {
		t.Fatal("stale path/config metadata")
	}
}
