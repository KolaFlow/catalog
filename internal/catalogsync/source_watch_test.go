package catalogsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The configured main branch remains readable even when the upstream default
// changes. A second source exercises GraphQL partial results and independent updates.
type watchFixture struct {
	t             *testing.T
	opts          BuildOptions
	authors       string
	defaultBranch string
	healthyHead   string
	trees         map[string]map[string]any
}

func (f *watchFixture) tree(head, blob string, otherPaths ...string) {
	items := []map[string]string{{"type": "blob", "path": "Surge/live.sgmodule", "sha": blob}}
	for _, path := range otherPaths {
		items = append(items, map[string]string{"type": "blob", "path": path, "sha": "forbidden"})
	}
	f.trees[head] = map[string]any{"sha": head, "tree": items}
	f.trees["main"] = f.trees[head]
}

func (f *watchFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	path := req.URL.Path
	doc := map[string]any{}
	switch {
	case path == "/graphql":
		body, _ := io.ReadAll(req.Body)
		if bytes.Contains(body, []byte("defaultBranchRef")) {
			branch := func(name string) map[string]any {
				return map[string]any{"defaultBranchRef": map[string]string{"name": name}}
			}
			data := map[string]any{"s0": branch(f.defaultBranch), "s1": branch("main")}
			if f.defaultBranch == "" {
				data["s0"] = nil
				doc["errors"] = []map[string]string{{"message": "repository unavailable"}}
			}
			doc["data"] = data
		}
	case strings.HasPrefix(path, "/repos/funnyzak/network-rules/git/trees/"):
		doc = f.trees[filepath.Base(path)]
		if doc == nil {
			f.t.Errorf("unexpected tree %s", path)
		}
	case path == "/repos/org/healthy/git/trees/main":
		doc["sha"] = f.healthyHead
		doc["tree"] = []map[string]string{{"type": "blob", "path": "good.sgmodule", "sha": f.healthyHead}}
	case strings.Contains(path, "/git/blobs/"):
		if filepath.Base(path) == "forbidden" {
			f.t.Errorf("downloaded out-of-scope blob: %s", path)
		}
		doc["encoding"], doc["content"] = "utf-8", "#!name="+filepath.Base(path)+"\n"
	default:
		f.t.Errorf("unexpected request: %s", req.URL)
	}
	raw, _ := json.Marshal(doc)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
}

func newWatchFixture(t *testing.T, restricted bool) *watchFixture {
	dir := t.TempDir()
	f := &watchFixture{t: t, defaultBranch: "rm", healthyHead: "healthy1", trees: make(map[string]map[string]any)}
	f.opts = BuildOptions{
		TaxonomyPath: filepath.Join("..", "..", "catalog", "taxonomy.json"),
		SourcesPath:  filepath.Join(dir, "sources.json"), PreviousHealth: filepath.Join(dir, "health.json"),
		GraphQLURL: "https://mock.invalid/graphql", Client: &http.Client{Transport: f}, Workers: 1,
	}
	f.authors = filepath.Join(dir, "authors.json")
	watched := SourceConfig{SourceID: "funnyzak", Repo: "funnyzak/network-rules", Branch: "main",
		SourceType: "third_party", Adapter: "github-repo", Enabled: true, MinModules: 1}
	healthy := watched
	healthy.SourceID, healthy.Repo = "healthy", "org/healthy"
	if restricted {
		watched.Paths, watched.Exclude = []string{"Surge/*.sgmodule"}, []string{"dev/"}
	}
	src, err := json.Marshal(SourcesDoc{SchemaVersion: 1, Sources: []SourceConfig{watched, healthy}})
	if err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string][]byte{
		f.opts.SourcesPath: src, f.authors: []byte("{}"),
		f.opts.PreviousHealth: []byte(`{"schemaVersion":1,"sourceHealth":{}}`),
	} {
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

type watchResult struct {
	Status                string
	Watch                 branchBaseline
	Drift                 map[string]any
	head, digest, version string
	shard                 []byte
}

func (f *watchFixture) build() watchResult {
	t := f.t
	t.Helper()
	f.opts.OutDir = t.TempDir()
	index, err := BuildSnapshot(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	if index.Inputs["healthy"] != f.healthyHead {
		t.Fatalf("healthy source did not advance: %v", index.Inputs)
	}
	digest, err := SemanticDigest(f.opts.OutDir, f.opts.SourcesPath, f.authors)
	if err != nil {
		t.Fatal(err)
	}
	f.opts.PreviousDir = f.opts.OutDir
	f.opts.PreviousHealth = filepath.Join(f.opts.OutDir, "catalog-audit.json")
	raw, err := os.ReadFile(f.opts.PreviousHealth)
	if err != nil {
		t.Fatal(err)
	}
	var audit struct{ SourceHealth map[string]watchResult }
	if err := json.Unmarshal(raw, &audit); err != nil {
		t.Fatal(err)
	}
	r := audit.SourceHealth["funnyzak"]
	r.head, r.digest, r.version = index.Inputs["funnyzak"], digest, index.SnapshotVersion
	r.shard, err = os.ReadFile(filepath.Join(f.opts.OutDir, "catalog-funnyzak.json"))
	if r.Status == "isolated" && os.IsNotExist(err) {
		return r
	}
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r watchResult) requireFallback(t *testing.T, base watchResult, drift map[string]any) {
	t.Helper()
	if r.Status != "fallback" || r.head != base.head || !bytes.Equal(r.shard, base.shard) || !reflect.DeepEqual(r.Drift, drift) {
		t.Fatalf("fallback mismatch: status=%s head=%s drift=%v, want head=%s drift=%v", r.Status, r.head, r.Drift, base.head, drift)
	}
}

func TestSourceWatchDefaultBranchChangeAndPartialQuery(t *testing.T) {
	f := newWatchFixture(t, false)
	f.tree("first", "live1")
	base := f.build()
	if base.Status != "ok" || base.Watch.Branch != "main" || base.Watch.DefaultBranch != "rm" {
		t.Fatalf("intentional non-default branch rejected: %+v", base.Watch)
	}
	f.defaultBranch = "RM"
	f.tree("second", "live2")
	for range 2 {
		r := f.build()
		r.requireFallback(t, base, map[string]any{"kind": "default-branch", "expected": "rm", "observed": "RM"})
		if r.Watch != base.Watch || r.digest != base.digest || r.version != base.version {
			t.Fatal("branch drift must not advance the accepted baseline or change business data")
		}
	}
	f.defaultBranch, f.healthyHead = "", "healthy2"
	partial := f.build()
	partial.requireFallback(t, base, nil)
	if partial.Watch != base.Watch || partial.digest == base.digest {
		t.Fatal("partial failure lost branch history or blocked healthy changes")
	}
	f.defaultBranch = "rm"
	if r := f.build(); r.Status != "ok" || r.Drift != nil || r.head != "second" || bytes.Equal(r.shard, base.shard) {
		t.Fatal("recovered branch failed to publish its pending update")
	}
}

func TestSourceWatchOutsidePathsFromPreviousHealth(t *testing.T) {
	f := newWatchFixture(t, true)
	f.opts.PreviousHealth = "" // Existing installation predates watch metadata.
	f.tree("first", "live1", "existing.sgmodule")
	base := f.build()
	paths := []string{"a.sgmodule", "z.SGMODULE"}
	encoded, _ := json.Marshal(paths)
	drift := map[string]any{"kind": "outside-paths", "count": float64(2), "paths": []any{paths[0], paths[1]}, "digest": sha256Hex(encoded)}
	for i := range 2 {
		f.tree(fmt.Sprintf("pending%d", i), "live2", "existing.sgmodule", "dev/skipped.sgmodule", "README", paths[1-i], paths[i])
		r := f.build()
		r.requireFallback(t, base, drift)
		if r.Watch.Tree != "first" || r.digest != base.digest || r.version != base.version {
			t.Fatal("unapproved path became its own baseline or changed the published snapshot")
		}
	}
	// First monitored run already fell back for a new path. The observed
	// default must still protect us when that file disappears on the next run.
	f.defaultBranch = "new-main"
	f.tree("changed", "live2", "existing.sgmodule")
	r := f.build()
	r.requireFallback(t, base, map[string]any{"kind": "default-branch", "expected": "rm", "observed": "new-main"})
	if r.Watch.Tree != "first" || r.digest != base.digest {
		t.Fatal("branch change during path isolation advanced the baseline")
	}
	f.defaultBranch = "rm"
	f.tree("final", "live2", "existing.sgmodule", "dev/skipped.sgmodule")
	if r := f.build(); r.Status != "ok" || r.Drift != nil || r.Watch.Tree != "final" || r.digest == base.digest {
		t.Fatal("existing and explicitly excluded paths should not block recovery")
	}
}

func TestSourceWatchIncompleteCurrentAndPreviousTree(t *testing.T) {
	f := newWatchFixture(t, true)
	f.tree("first", "live1", "existing.sgmodule")
	base := f.build()
	f.tree("second", "live2", "existing.sgmodule")
	for _, head := range []string{"second", "first"} {
		f.trees[head]["truncated"] = true
		r := f.build()
		r.requireFallback(t, base, nil)
		if r.Watch != base.Watch || r.digest != base.digest {
			t.Fatal("truncated tree advanced the snapshot or watch")
		}
		delete(f.trees[head], "truncated")
	}
	if r := f.build(); r.Status != "ok" || r.Watch.Tree != "second" {
		t.Fatal("complete tree failed to recover")
	}
}

func TestWatchNeverReusesOldSourceOutsideRevisedRegistry(t *testing.T) {
	for _, change := range []string{"branch", "repo", "exclude", "paths"} {
		t.Run(change, func(t *testing.T) {
			f := newWatchFixture(t, false)
			f.tree("first", "live1")
			f.build()
			raw, err := os.ReadFile(f.opts.SourcesPath)
			if err != nil {
				t.Fatal(err)
			}
			var registry SourcesDoc
			if err = json.Unmarshal(raw, &registry); err != nil {
				t.Fatal(err)
			}
			s := &registry.Sources[0]
			switch change {
			case "branch":
				s.Branch = "trunk"
			case "repo":
				s.Repo = "org/replacement"
			case "exclude":
				s.Exclude = []string{"Surge"}
			case "paths":
				s.Paths = []string{"Other/*.sgmodule"}
			}
			updated, err := json.Marshal(registry)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.opts.SourcesPath, updated, 0600); err != nil {
				t.Fatal(err)
			}
			f.defaultBranch, f.healthyHead = "", "healthy2"
			r := f.build()
			if r.Status != "isolated" || r.head != "" || r.shard != nil || r.Drift != nil {
				t.Fatalf("reused unapproved source after %s change: %s", change, r.Status)
			}
		})
	}
}
