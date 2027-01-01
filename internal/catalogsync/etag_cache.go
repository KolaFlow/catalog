package catalogsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// ETagEntry stores a cached HTTP ETag and its raw JSON response body.
type ETagEntry struct {
	ETag string `json:"etag"`
	Body string `json:"body"`
}

// ETagStats snapshots cache activity counters for structured logging and benchmarks.
type ETagStats struct {
	Fetches        int64 `json:"fetches"`
	NotModified304 int64 `json:"notModified304"`
	Stored         int64 `json:"stored"`
}

// ETagCache is a concurrency-safe HTTP conditional-request cache persisted to JSON.
type ETagCache struct {
	mu      sync.RWMutex
	entries map[string]ETagEntry
	fetches atomic.Int64
	hits304 atomic.Int64
	stored  atomic.Int64
}

// NewETagCache creates an empty ETagCache.
func NewETagCache() *ETagCache {
	return &ETagCache{entries: make(map[string]ETagEntry)}
}

// LoadETagCache reads an ETag cache JSON file, returning an empty cache if missing or corrupt.
func LoadETagCache(path string) *ETagCache {
	c := NewETagCache()
	if path == "" {
		return c
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var m map[string]ETagEntry
	if err := json.Unmarshal(raw, &m); err != nil {
		return c
	}
	if m != nil {
		c.entries = m
	}
	return c
}

// Save writes the ETag cache atomically to path.
func (c *ETagCache) Save(path string) error {
	if c == nil || path == "" {
		return nil
	}
	c.mu.RLock()
	raw, err := json.Marshal(c.entries)
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Get returns the cached ETag entry for url, if any.
func (c *ETagCache) Get(endpoint string) (ETagEntry, bool) {
	if c == nil {
		return ETagEntry{}, false
	}
	c.mu.RLock()
	e, ok := c.entries[endpoint]
	c.mu.RUnlock()
	return e, ok
}

// Set stores an ETag entry for endpoint.
func (c *ETagCache) Set(endpoint, etag, body string) {
	if c == nil || etag == "" {
		return
	}
	c.mu.Lock()
	c.entries[endpoint] = ETagEntry{ETag: etag, Body: body}
	c.mu.Unlock()
	c.stored.Add(1)
}

// RecordFetch increments the outbound fetch counter.
func (c *ETagCache) RecordFetch() {
	if c != nil {
		c.fetches.Add(1)
	}
}

// Record304 increments the HTTP 304 Not Modified hit counter.
func (c *ETagCache) Record304() {
	if c != nil {
		c.hits304.Add(1)
	}
}

// Stats returns a snapshot of cache counters.
func (c *ETagCache) Stats() ETagStats {
	if c == nil {
		return ETagStats{}
	}
	return ETagStats{
		Fetches:        c.fetches.Load(),
		NotModified304: c.hits304.Load(),
		Stored:         c.stored.Load(),
	}
}
