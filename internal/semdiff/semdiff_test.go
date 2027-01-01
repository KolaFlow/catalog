package semdiff

import (
	"testing"
)

func TestCompareTimestampOnlyNoop(t *testing.T) {
	prev := []byte(`{"b":1,"a":2,"lastCheckedAt":"2026-12-31T00:00:00Z","nested":{"lastSuccessAt":"2026-12-31T00:00:00Z","status":"ok"}}`)
	curr := []byte(`{"a":2,"lastCheckedAt":"2027-01-01T00:00:00Z","b":1,"nested":{"status":"ok","lastSuccessAt":"2027-01-01T00:00:00Z"}}`)

	res, err := CompareJSONBytes(prev, curr)
	if err != nil {
		t.Fatalf("CompareJSONBytes failed: %v", err)
	}
	if res.Changed {
		t.Fatalf("expected timestamp-only and key-order diff to be unchanged, got %+v", res)
	}
	if res.PrevHash != res.CurrHash {
		t.Fatalf("expected identical hashes, got %s != %s", res.PrevHash, res.CurrHash)
	}
}

func TestCompareDetectsRealChanges(t *testing.T) {
	cases := []struct {
		name string
		prev string
		curr string
	}{
		{"value change", `{"status":"ok","lastCheckedAt":"t1"}`, `{"status":"isolated","lastCheckedAt":"t2"}`},
		{"field added", `{"a":1}`, `{"a":1,"b":2}`},
		{"field removed", `{"a":1,"b":2}`, `{"a":1}`},
		{"list element changed", `{"deadUrls":["https://a"]}`, `{"deadUrls":["https://b"]}`},
		{"numeric change", `{"count":10}`, `{"count":11}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := CompareJSONBytes([]byte(tc.prev), []byte(tc.curr))
			if err != nil {
				t.Fatalf("CompareJSONBytes failed: %v", err)
			}
			if !res.Changed {
				t.Fatalf("expected change for %s, got unchanged (%s)", tc.name, res.CurrHash)
			}
		})
	}
}

func TestCanonicalJSONNoHTMLEscape(t *testing.T) {
	out, err := CanonicalJSON(map[string]any{"url": "https://a.example/x?a=1&b=2", "zh": "中文"})
	if err != nil {
		t.Fatalf("CanonicalJSON failed: %v", err)
	}
	want := "{\"url\":\"https://a.example/x?a=1&b=2\",\"zh\":\"中文\"}\n"
	if string(out) != want {
		t.Fatalf("got %q, want %q", string(out), want)
	}
}

func TestHashExactIncludesTimestamps(t *testing.T) {
	a := map[string]any{"lastCheckedAt": "2026-12-31T00:00:00Z", "v": 1}
	b := map[string]any{"lastCheckedAt": "2027-01-01T00:00:00Z", "v": 1}
	ha, err := HashExact(a)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := HashExact(b)
	if err != nil {
		t.Fatal(err)
	}
	if ha == hb {
		t.Fatalf("expected HashExact to differ on timestamp change")
	}
}

func BenchmarkHash(b *testing.B) {
	doc := map[string]any{
		"schemaVersion": 1,
		"lastCheckedAt": "2027-01-01T00:00:00Z",
		"lastSuccessAt": "2027-01-01T00:00:00Z",
		"sources": map[string]any{
			"src-a": map[string]any{"status": "ok", "count": 42, "lastCheckedAt": "2027-01-01T00:00:00Z"},
			"src-b": map[string]any{"status": "ok", "count": 17, "lastCheckedAt": "2027-01-01T00:00:00Z"},
			"src-c": map[string]any{"status": "isolated", "count": 0, "lastCheckedAt": "2027-01-01T00:00:00Z"},
		},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Hash(doc); err != nil {
			b.Fatal(err)
		}
	}
}
