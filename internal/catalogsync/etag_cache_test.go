package catalogsync

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestGitHubClientETag304(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sha":"abc123","tree":[]}`))
	}))
	defer srv.Close()

	cache := NewETagCache()
	gh := &GitHubClient{Client: srv.Client(), ETags: cache}

	doc1, err := gh.getJSON(srv.URL + "/tree")
	if err != nil {
		t.Fatalf("first fetch failed: %v", err)
	}
	if doc1["sha"] != "abc123" {
		t.Fatalf("unexpected doc1: %+v", doc1)
	}

	doc2, err := gh.getJSON(srv.URL + "/tree")
	if err != nil {
		t.Fatalf("second fetch (304) failed: %v", err)
	}
	if doc2["sha"] != "abc123" {
		t.Fatalf("unexpected doc2: %+v", doc2)
	}

	stats := cache.Stats()
	if stats.NotModified304 != 1 || stats.Fetches != 2 {
		t.Fatalf("unexpected ETag stats: %+v", stats)
	}

	// Verify persistence round-trip.
	p := filepath.Join(t.TempDir(), "etag.json")
	if err := cache.Save(p); err != nil {
		t.Fatal(err)
	}
	loaded := LoadETagCache(p)
	e, ok := loaded.Get(srv.URL + "/tree")
	if !ok || e.ETag != `"v1"` {
		t.Fatalf("persisted ETag missing: ok=%v entry=%+v", ok, e)
	}
}

func TestLoadETagCacheJSONNullNoPanic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "null.json")
	if err := os.WriteFile(p, []byte("null"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadETagCache(p)
	c.Set("https://example.com/a", `"v1"`, `{"ok":true}`)
	if e, ok := c.Get("https://example.com/a"); !ok || e.ETag != `"v1"` {
		t.Fatalf("expected stored entry after loading null JSON, got ok=%v entry=%+v", ok, e)
	}
}
