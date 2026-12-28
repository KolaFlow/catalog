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

func TestCleanAuthorDirtyPatterns(t *testing.T) {
	cases := []struct{ in, want string }{
		{"VirgilClyne[https://github.com/VirgilClyne]", "VirgilClyne"},
		{"xream https://t.me/zhetengsha", "xream"},
		{"可莉🅥[https://github.com/luestr/ProxyResource/blob/main/README.md]", "可莉🅥"},
		{"keywos @xream https://t.me/zhetengsha", "keywos, xream"},
		{"VirgilClyne[https://github.com/VirgilClyne],WordlessEcho[https://github.com/WordlessEcho],001[https://github.com/001],hhh2210[https://github.com/hhh]", "VirgilClyne, WordlessEcho, 001, hhh2210"},
		{"未提供（Minis 转换）", "fallback"},
		{"未注明 (Minis 转换)", "fallback"},
		{"6otho（Minis 转换）", "6otho"},
		{"KELI@litieyin", "KELI, litieyin"},
		{"TG@ZenMoFiShi", "ZenMoFiShi"},
		{"[Name](https://example.com)", "Name"},
		{"N/A", "fallback"},
		{"", "fallback"},
	}
	for _, tc := range cases {
		if got := cleanAuthor(tc.in, "fallback"); got != tc.want {
			t.Errorf("cleanAuthor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// Parenthesized porting note is stripped cleanly before '+' splitting.
	if got := cleanAuthor("Minis (移植自 6otho/Loon_tool + chxm1023/Rewrite)", "fallback"); got != "Minis" {
		t.Errorf("porting note = %q, want Minis", got)
	}
	v2Cases := [][2]string{
		{"DivineEngine + app2smile + Maasea", "DivineEngine, app2smile, Maasea"},
		{"Yjwj205 / 许舟（Surge 移植）", "Yjwj205, 许舟"},
		{"VirgilClyne (optimized by Minis)", "VirgilClyne"},
		{"TG@ZenMoFiShi（QX 原版）/ mickeu（Surge 移植）", "ZenMoFiShi, mickeu"},
		{"wf021325, githubdulong, mw418（原作者）；mickeu（脚本自托管）", "wf021325, githubdulong, mw418, mickeu"},
		{"@hututu0 & Everyone in the community", "hututu0"},
		{"Foo github.com/bar/repo Baz t.me/chan", "Foo Baz"},
	}
	for _, tc := range v2Cases {
		if got := cleanAuthor(tc[0], "fallback"); got != tc[1] {
			t.Errorf("cleanAuthor(%q) = %q, want %q", tc[0], got, tc[1])
		}
		if again := cleanAuthor(tc[1], "fallback"); again != tc[1] {
			t.Errorf("cleanAuthor not idempotent on %q: got %q", tc[1], again)
		}
	}
	// Long list capped at 5 authors.
	got := cleanAuthor("a1,a2,a3,a4,a5,a6,a7", "fallback")
	if got != "a1, a2, a3, a4, a5" {
		t.Errorf("author cap = %q", got)
	}
}

func TestCleanAuthorVersionAndEditionLabels(t *testing.T) {
	rejected := []string{
		"综合优化版 v7 纯净稳定版",
		"综合优化版",
		"定制版 v1.3",
		"完整版 v3.1",
		"v8.1",
		"1.0",
		"v2.3.1",
		"稳定版",
		"适配版",
		"加速版",
		"纯净稳定版",
		"流量触发版",
		"增强版",
		"优化版",
		"精简版",
		"去广告版",
		"测试版",
		"正式版",
	}
	for _, in := range rejected {
		if got := cleanAuthor(in, "ty7817"); got != "ty7817" {
			t.Errorf("cleanAuthor(%q, \"ty7817\") = %q, want \"ty7817\"", in, got)
		}
	}

	preserved := []string{
		"vfelix7",
		"001",
		"89996462",
		"可莉🅥",
		"奶思",
	}
	for _, in := range preserved {
		if got := cleanAuthor(in, "ty7817"); got != in {
			t.Errorf("cleanAuthor(%q, \"ty7817\") = %q, want %q", in, got, in)
		}
	}

	// Mixed list strips version/edition tokens while keeping real authors.
	if got := cleanAuthor("奶思, v8.1, 定制版 v1.3, 可莉🅥", "ty7817"); got != "奶思, 可莉🅥" {
		t.Errorf("cleanAuthor mixed = %q, want \"奶思, 可莉🅥\"", got)
	}
}

func TestParseSGModuleCommentHeaderFallback(t *testing.T) {
	cfg := SourceConfig{SourceID: "demo", SourceType: "third_party", Name: "Demo", Repo: "alice/demo", Branch: "main"}
	text := "# 版本：3.3\n# 更新日期：2024.09.09\n#!name=Demo\n#!loon_version=1.0.0\n[Rule]\n# 版本：99.9.9\nDOMAIN,example.com,DIRECT\n"
	rec := ParseSGModule(text, "m.sgmodule", cfg, "2026-12-25T00:00:00Z", "abc")
	if rec["version"] != "3.3" {
		t.Fatalf("comment version = %v, want 3.3", rec["version"])
	}
	if rec["updatedAt"] != "2024-09-09" {
		t.Fatalf("comment date = %v, want 2024-09-09", rec["updatedAt"])
	}

	// Explicit #!version/#!date win over comment lines; body comments never apply.
	explicit := "# 版本：3.3\n#!version=v1.2.0\n[Rule]\n# 版本：9.9.9\n"
	rec2 := ParseSGModule(explicit, "m2.sgmodule", cfg, "2026-12-25T00:00:00Z", "abc")
	if rec2["version"] != "1.2.0" {
		t.Fatalf("explicit version = %v, want 1.2.0", rec2["version"])
	}
	if rec2["updatedAt"] != "" {
		t.Fatalf("unexpected updatedAt = %v", rec2["updatedAt"])
	}
}
