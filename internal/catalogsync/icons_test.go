package catalogsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeTrustedIconURL(t *testing.T) {
	allowed := map[string]string{
		"https://raw.githubusercontent.com/o/r/main/icon.png":                   "https://raw.githubusercontent.com/o/r/main/icon.png",
		"https://github.com/o/r/raw/main/icon.PNG":                              "https://raw.githubusercontent.com/o/r/main/icon.PNG",
		`"https://is1-ssl.mzstatic.com/image/thumb/Purple116/v4/a/AppIcon.png"`: "https://is1-ssl.mzstatic.com/image/thumb/Purple116/v4/a/AppIcon.png",
		"https://avatars.githubusercontent.com/u/1234?s=80":                     "https://avatars.githubusercontent.com/u/1234?s=80",
		"https://cdn.jsdelivr.net/gh/o/r@main/icon.webp":                        "https://cdn.jsdelivr.net/gh/o/r@main/icon.webp",
		"https://fastly.jsdelivr.net/gh/o/r@main/icon.svg":                      "https://fastly.jsdelivr.net/gh/o/r@main/icon.svg",
		"https://gcore.jsdelivr.net/gh/o/r@main/icon.ico":                       "https://gcore.jsdelivr.net/gh/o/r@main/icon.ico",
	}
	for raw, want := range allowed {
		if got := NormalizeTrustedIconURL(raw); got != want {
			t.Errorf("NormalizeTrustedIconURL(%q) = %q, want %q", raw, got, want)
		}
	}
	rejected := []string{
		"",
		"http://raw.githubusercontent.com/o/r/main/icon.png",
		"https://raw.githubusercontent.com:443/o/r/main/icon.png",
		"https://user@raw.githubusercontent.com/o/r/main/icon.png",
		"https://user:pass@raw.githubusercontent.com/o/r/main/icon.png",
		"https://evil.example/icon.png",
		"https://raw.githubusercontent.com.evil.example/o/r/main/icon.png",
		"https://raw.githubusercontent.com/o/r/../icon.png",
		"https://raw.githubusercontent.com/o/r/%2e%2e/icon.png",
		"https://raw.githubusercontent.com/o/r/main/icon.js",
		"https://raw.githubusercontent.com/o/r/main/icon",
		"https://raw.githubusercontent.com/o/r/icon.png",
		"https://raw.githubusercontent.com/",
		"https://github.com/o/r/blob/main/icon.png",
		"https://cdn.jsdelivr.net/gh/o/r@main/icon.sgmodule",
		"https://is1-ssl.mzstatic.com/",
		"https://avatars.githubusercontent.com/u/1#frag",
		"data:image/png;base64,AAAA",
		"javascript:alert(1)",
		"https://raw.githubusercontent.com/o/r/main/icon.png\nX",
		"https://raw.githubusercontent.com/o/r/main/icon.png ",
		"https://raw.githubusercontent.com/" + strings.Repeat("a", 500) + ".png",
	}
	for _, raw := range rejected {
		if got := NormalizeTrustedIconURL(raw); got != "" {
			t.Errorf("NormalizeTrustedIconURL(%q) = %q, want rejected", raw, got)
		}
	}
	if len(allowed) == 0 || len(rejected) == 0 {
		t.Fatal("empty test table")
	}
}

func iconTestRow(values map[string]any) []any {
	row := make([]any, len(ShardFields))
	for i, field := range ShardFields {
		switch field {
		case "tags", "platforms", "requirements", "capabilities", "riskFlags":
			row[i] = []any{}
		default:
			row[i] = ""
		}
	}
	for field, value := range values {
		for i, name := range ShardFields {
			if name == field {
				row[i] = value
			}
		}
	}
	return row
}

func writeIconTestSnapshot(t *testing.T, rows [][]any) string {
	t.Helper()
	dir := t.TempDir()
	raw, err := encodeShardRows("demo", rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "catalog-demo.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256Hex(raw)
	index := map[string]any{
		"schemaVersion":   1,
		"snapshotVersion": "snap-icons-test",
		"taxonomySha256":  strings.Repeat("a", 64),
		"shards": []map[string]any{{
			"sourceId": "demo", "sourceType": "third_party", "name": "Demo",
			"file": "catalog-demo.json", "count": len(rows), "bytes": len(raw), "sha256": sum,
		}},
		"summary": map[string]any{
			"totalModules": len(rows), "totalSources": 1, "unmappedCount": 0,
			"excludedByReview": 0, "fallbackSources": []string{}, "isolatedSources": []string{},
		},
	}
	idxRaw, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "catalog-index.json"), idxRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBuildModuleIconsPriorityAndStats(t *testing.T) {
	const mzIcon = "https://is1-ssl.mzstatic.com/image/thumb/Purple116/v4/bili.png"
	rows := [][]any{
		iconTestRow(map[string]any{
			"id": "demo:wechat", "sourceId": "demo", "name": "微信 去广告", "categoryId": "adblock",
			"rawUrl":       "https://raw.githubusercontent.com/demo/repo/main/wechat.sgmodule",
			"capabilities": []any{"MITM"},
		}),
		iconTestRow(map[string]any{
			"id": "demo:bili", "sourceId": "demo", "name": "哔哩哔哩 净化", "categoryId": "purify",
			"rawUrl": "https://raw.githubusercontent.com/demo/repo/main/bili.sgmodule",
		}),
		iconTestRow(map[string]any{
			"id": "demo:panel", "sourceId": "demo", "name": "网络面板", "categoryId": "utility",
			"rawUrl":       "https://raw.githubusercontent.com/demo/repo/main/panel.sgmodule",
			"capabilities": []any{"Panel"},
		}),
		iconTestRow(map[string]any{
			"id": "demo:unknown", "sourceId": "demo", "name": "未知工具", "categoryId": "utility",
			"rawUrl": "https://raw.githubusercontent.com/demo/repo/main/unknown.sgmodule",
		}),
		iconTestRow(map[string]any{
			"id": "demo:exact", "sourceId": "demo", "name": "微信 特殊版", "categoryId": "enhance",
			"rawUrl": "https://raw.githubusercontent.com/demo/repo/main/exact.sgmodule",
		}),
		iconTestRow(map[string]any{
			"id": "demo:badheader", "sourceId": "demo", "name": "无图模块", "categoryId": "enhance",
			"rawUrl": "https://raw.githubusercontent.com/demo/repo/main/badheader.sgmodule",
		}),
	}
	snapshot := writeIconTestSnapshot(t, rows)

	headerIcons := map[string]string{
		"demo:wechat":    "https://github.com/demo/icons/raw/main/wechat.png",
		"demo:badheader": "http://evil.example/x.png",
	}
	headerRaw, _ := json.Marshal(headerIcons)
	headerPath := filepath.Join(t.TempDir(), "header-icons.json")
	if err := os.WriteFile(headerPath, headerRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	overrides := map[string]any{
		"schemaVersion": 1,
		"appRules": []map[string]any{
			{"match": []string{"微信"}, "u": "https://raw.githubusercontent.com/demo/icons/main/wechat-fallback.png", "i": "brand-telegram", "t": "blue"},
			{"match": []string{"哔哩哔哩"}, "u": mzIcon, "i": "player-play", "t": "plum"},
		},
		"semanticRules": []map[string]any{
			{"regex": "面板", "i": "chart-bar", "t": "blue"},
		},
		"modules": map[string]any{
			"demo:exact": map[string]any{"u": "https://cdn.jsdelivr.net/gh/demo/icons@main/exact.png", "i": "key", "t": "amber"},
		},
	}
	overridesRaw, _ := json.Marshal(overrides)
	overridesPath := filepath.Join(t.TempDir(), "icon-overrides.json")
	if err := os.WriteFile(overridesPath, overridesRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), "module-icons.json")
	stats, err := BuildModuleIcons(snapshot, headerPath, overridesPath, outPath)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 6 || stats.HeaderIcons != 1 || stats.OverrideIcons != 2 || stats.RemoteIcons != 3 || stats.SemanticOnly != 3 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc ModuleIconsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 1 || doc.Count != 6 || doc.HeaderCount != 1 || doc.OverrideCount != 2 || len(doc.Icons) != 6 {
		t.Fatalf("unexpected doc header: %+v", doc)
	}
	expect := func(id string, url, icon, tone string) {
		t.Helper()
		got, ok := doc.Icons[id]
		if !ok {
			t.Fatalf("missing icon for %s", id)
		}
		if got.URL != url || got.Icon != icon || got.Tone != tone {
			t.Errorf("%s = %+v, want {%q %q %q}", id, got, url, icon, tone)
		}
		if !allowedIconIDs[got.Icon] || !allowedIconTones[got.Tone] {
			t.Errorf("%s has non-allowlisted icon/tone: %+v", id, got)
		}
	}
	// Native #!icon= wins over the rule URL; app rule still supplies i/t.
	expect("demo:wechat", "https://raw.githubusercontent.com/demo/icons/main/wechat.png", "brand-telegram", "blue")
	// App rule supplies the remote App Store icon and semantic icon/tone.
	expect("demo:bili", mzIcon, "player-play", "plum")
	// Semantic regex rule matched on name.
	expect("demo:panel", "", "chart-bar", "blue")
	// Unknown module falls back to the deterministic default.
	expect("demo:unknown", "", "package", "teal")
	// Exact module override wins over app rules.
	expect("demo:exact", "https://cdn.jsdelivr.net/gh/demo/icons@main/exact.png", "key", "amber")
	// Rejected header URL is ignored and enhance fallback applies.
	expect("demo:badheader", "", "code", "teal")
}

func TestBuildModuleIconsRejectsInvalidOverrides(t *testing.T) {
	snapshot := writeIconTestSnapshot(t, [][]any{iconTestRow(map[string]any{
		"id": "demo:a", "sourceId": "demo", "name": "A", "categoryId": "utility",
		"rawUrl": "https://raw.githubusercontent.com/demo/repo/main/a.sgmodule",
	})})
	cases := []string{
		`{"schemaVersion":2}`,
		`{"schemaVersion":1,"appRules":[{"match":["a"],"u":"https://evil.example/a.png","i":"key","t":"teal"}]}`,
		`{"schemaVersion":1,"appRules":[{"match":["a"],"u":"https://raw.githubusercontent.com/o/r/main/a.png","i":"not-an-icon","t":"teal"}]}`,
		`{"schemaVersion":1,"appRules":[{"match":["a"],"u":"https://raw.githubusercontent.com/o/r/main/a.png","i":"key"}]}`,
		`{"schemaVersion":1,"appRules":[{"regex":"("}]}`,
		`{"schemaVersion":1,"semanticRules":[{"match":["a"],"i":"star"}]}`,
		`{"schemaVersion":1,"semanticRules":[{"match":["a"],"u":"https://raw.githubusercontent.com/o/r/main/a.png","i":"star","t":"teal"}]}`,
		`{"schemaVersion":1,"modules":{"demo:a":{"u":"http://raw.githubusercontent.com/o/r/main/a.png"}}}`,
		`{"schemaVersion":1,"modules":{"demo:a":{"t":"pink"}}}`,
	}
	for i, doc := range cases {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("overrides-%d.json", i))
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := BuildModuleIcons(snapshot, "", path, filepath.Join(t.TempDir(), "out.json")); err == nil {
			t.Errorf("case %d accepted invalid overrides: %s", i, doc)
		}
	}
}

func TestBuildSnapshotExportsHeaderIcons(t *testing.T) {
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
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(registry, SourcesDoc{SchemaVersion: 1, Sources: []SourceConfig{cfg}})
	write(authors, map[string]any{"authors": []any{}})
	blob := "#!name=知乎净化\n#!icon=https://github.com/example/icons/raw/main/zhihu.png\n[Rule]\nDOMAIN,example.com,REJECT"
	tr := &staticTransport{
		head:  "tree-one",
		tree:  []map[string]any{{"type": "blob", "path": "zhihu.sgmodule", "sha": "b1"}},
		blobs: map[string]string{"b1": blob},
	}
	out := filepath.Join(dir, "out")
	iconsPath := filepath.Join(dir, "cache", "header-icons.json")
	if _, err := BuildSnapshot(BuildOptions{
		TaxonomyPath: taxonomy, SourcesPath: registry, OutDir: out,
		HeaderIconsOut: iconsPath, Workers: 1, Client: &http.Client{Transport: tr},
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(iconsPath)
	if err != nil {
		t.Fatal(err)
	}
	var icons map[string]string
	if err := json.Unmarshal(raw, &icons); err != nil {
		t.Fatal(err)
	}
	if got := icons["demo:zhihu"]; got != "https://raw.githubusercontent.com/example/icons/main/zhihu.png" {
		t.Fatalf("header icon = %q", got)
	}
	// Shard rows must never carry the internal _icon field.
	shardRaw, err := os.ReadFile(filepath.Join(out, "catalog-demo.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(shardRaw, []byte("_icon")) {
		t.Fatalf("shard leaked internal _icon field")
	}
}
