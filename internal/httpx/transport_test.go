package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTransportETagAndLastModified304(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"abc"` && r.Header.Get("If-Modified-Since") == "Wed, 01 Jan 2027 00:00:00 GMT" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"abc"`)
		w.Header().Set("Last-Modified", "Wed, 01 Jan 2027 00:00:00 GMT")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	cache := NewConditionalCache()
	client, rt := NewClient(Options{
		Cache:     cache,
		RateLimit: 50,
		BaseDelay: 5 * time.Millisecond,
	})

	resp1, err := client.Get(srv.URL + "/data")
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := io.ReadAll(resp1.Body)
	_ = resp1.Body.Close()

	resp2, err := client.Get(srv.URL + "/data")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()

	if string(b1) != `{"ok":true}` || string(b2) != `{"ok":true}` {
		t.Fatalf("unexpected bodies: %q / %q", b1, b2)
	}
	st := rt.Stats()
	if st.Requests != 2 || st.NotModified304 != 1 {
		t.Fatalf("unexpected stats: %+v", st)
	}

	p := filepath.Join(t.TempDir(), "http-cache.json")
	if err := cache.Save(p); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadConditionalCache(p)
	if _, ok := reloaded.get(srv.URL + "/data"); !ok {
		t.Fatalf("expected persisted cache entry")
	}
}

func TestTransportRetryOn503(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`ok`))
	}))
	defer srv.Close()

	client, rt := NewClient(Options{MaxRetries: 3, BaseDelay: 5 * time.Millisecond})
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if rt.Stats().Retries != 2 {
		t.Fatalf("expected 2 retries, got %+v", rt.Stats())
	}
}

func TestTransportRetryPOSTResetsBody(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"query":"ok"}` {
			t.Errorf("attempt %d received corrupted/empty body: %q", attempts.Load()+1, string(body))
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`ok`))
	}))
	defer srv.Close()

	client, rt := NewClient(Options{MaxRetries: 2, BaseDelay: 5 * time.Millisecond})
	resp, err := client.Post(srv.URL, "application/json", strings.NewReader(`{"query":"ok"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || rt.Stats().Retries != 1 {
		t.Fatalf("unexpected result: status=%d stats=%+v", resp.StatusCode, rt.Stats())
	}
}

func TestLoadConditionalCacheJSONNullNoPanic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "null.json")
	if err := os.WriteFile(p, []byte("null"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadConditionalCache(p)
	c.set("https://example.com/a", CacheEntry{ETag: `"v1"`, Body: []byte("ok")})
	if _, ok := c.get("https://example.com/a"); !ok {
		t.Fatalf("expected cache entry after loading JSON null")
	}
}
