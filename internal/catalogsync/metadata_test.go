package catalogsync

import "testing"

func TestNormalizeVersionAndDateAndAuthor(t *testing.T) {
	if got := normalizeVersion("vv1.2.3"); got != "1.2.3" {
		t.Fatalf("normalizeVersion(vv1.2.3) = %q, want 1.2.3", got)
	}
	if got := normalizeVersion("V2.0.0"); got != "2.0.0" {
		t.Fatalf("normalizeVersion(V2.0.0) = %q, want 2.0.0", got)
	}
	if got := normalizeVersion("N/A"); got != "" {
		t.Fatalf("normalizeVersion(N/A) = %q, want empty", got)
	}

	if got := normalizeDate("2026-12-20"); got != "2026-12-20" {
		t.Fatalf("normalizeDate ISO = %q", got)
	}
	if got := normalizeDate("2026/1/5 12:30:00"); got != "2026-01-05" {
		t.Fatalf("normalizeDate slash = %q", got)
	}
	if got := normalizeDate("2026.9.10"); got != "2026-09-10" {
		t.Fatalf("normalizeDate dot = %q", got)
	}
	if got := normalizeDate("invalid"); got != "" {
		t.Fatalf("normalizeDate invalid = %q, want empty", got)
	}

	if got := cleanAuthor("  @Foo   Bar ", "owner"); got != "Foo Bar" {
		t.Fatalf("cleanAuthor = %q", got)
	}
	if got := cleanAuthor("unknown", "owner"); got != "owner" {
		t.Fatalf("cleanAuthor fallback = %q", got)
	}
}

func TestParseSGModuleBackfillsVersionAndDate(t *testing.T) {
	text := "#!name=Demo\n#!desc=Sample\n#!author= @Alice  Dev \n#!version=vv1.4.0\n#!date=2026/12/20 08:00:00\n[Rule]\nDOMAIN,example.com,DIRECT\n"
	cfg := SourceConfig{
		SourceID:   "demo",
		SourceType: "third_party",
		Name:       "Demo",
		Repo:       "alice/demo",
		Branch:     "main",
	}
	rec := ParseSGModule(text, "modules/demo.sgmodule", cfg, "2026-12-24T00:00:00Z", "abc123")
	if rec["version"] != "1.4.0" {
		t.Fatalf("version = %v, want 1.4.0", rec["version"])
	}
	if rec["updatedAt"] != "2026-12-20" {
		t.Fatalf("updatedAt = %v, want 2026-12-20", rec["updatedAt"])
	}
	if rec["author"] != "Alice Dev" {
		t.Fatalf("author = %v, want Alice Dev", rec["author"])
	}
}
