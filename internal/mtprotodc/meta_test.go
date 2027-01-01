package mtprotodc

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSemanticEqualIgnoresDateAndExpires(t *testing.T) {
	a := Config{
		Date:    1000,
		Expires: 2000,
		ThisDC:  2,
		Version: 1,
		Options: []Option{
			{Flags: 16, ID: 1, IP: "149.154.175.50", Port: 443},
			{Flags: 17, ID: 1, IP: "2001:b28:f23d:f001::a", Port: 443},
		},
	}
	b := a
	b.Date = 9999
	b.Expires = 10999
	if !SemanticEqual(a, b) {
		t.Fatalf("expected date/expires-only change to be semantically equal")
	}

	c := a
	c.Options = []Option{
		{Flags: 16, ID: 1, IP: "149.154.175.54", Port: 443},
		{Flags: 17, ID: 1, IP: "2001:b28:f23d:f001::a", Port: 443},
	}
	if SemanticEqual(a, c) {
		t.Fatalf("expected endpoint IP change to be semantically different")
	}
}

func TestBuildAndWriteMeta(t *testing.T) {
	cfg := Config{
		Date: 1798764535,
		Options: []Option{
			{ID: 1, IP: "149.154.175.54", Port: 443},
			{ID: 1, IP: "2001:b28:f23d:f001::a", Port: 443},
		},
	}
	meta := BuildMeta(cfg, MetaOptions{
		GeneratorCommit: "1a9cac3",
		Repository:      "KolaFlow/catalog",
		RunID:           "42",
		Now:             time.Date(2027, 1, 1, 0, 49, 0, 0, time.UTC),
	})
	if meta.Endpoints != 2 || meta.IPv4 != 1 || meta.IPv6 != 1 {
		t.Fatalf("unexpected counts: %+v", meta)
	}
	p := filepath.Join(t.TempDir(), "meta.json")
	if err := WriteMeta(p, meta); err != nil {
		t.Fatalf("WriteMeta failed: %v", err)
	}
}
