package catalogsync

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMakeSourceModuleID(t *testing.T) {
	if got := MakeSourceModuleID("Surge/Zhihu.sgmodule"); got != "surge--zhihu" {
		t.Fatalf("got %q", got)
	}
	if got := MakeSourceModuleID("中文模块.sgmodule"); got == "" || len(got) > 64 {
		t.Fatalf("unexpected non-ascii id: %q", got)
	}
}

func TestParseSGModule(t *testing.T) {
	src := SourceConfig{
		SourceID:   "demo",
		SourceType: "third_party",
		Name:       "Demo",
		Repo:       "example/repo",
		Branch:     "main",
	}
	mod := `#!name=知乎净化
#!desc=去广告与信息流净化
#!version=1.2.3
#!system=ios
#!tags=去广告,知乎
[Rule]
DOMAIN,example.com,REJECT
[MITM]
hostname = %APPEND% example.com
`
	rec := ParseSGModule(mod, "modules/zhihu.sgmodule", src, "2026-12-23T00:00:00Z", "abc123")
	if rec["id"] != "demo:modules--zhihu" {
		t.Fatalf("unexpected id: %v", rec["id"])
	}
	if rec["version"] != "1.2.3" {
		t.Fatalf("unexpected version: %v", rec["version"])
	}
	if rec["rawUrl"] != "https://raw.githubusercontent.com/example/repo/main/modules/zhihu.sgmodule" {
		t.Fatalf("unexpected rawUrl: %v", rec["rawUrl"])
	}
}

func TestVerifyExistingDistSnapshot(t *testing.T) {
	distDir := filepath.Join("..", "..", "catalog", "dist")
	if _, err := os.Stat(filepath.Join(distDir, "catalog-index.json")); err != nil {
		t.Skip("catalog/dist/catalog-index.json not present")
	}
	idx, err := VerifySnapshot(distDir)
	if err != nil {
		t.Fatalf("VerifySnapshot failed on real dist: %v", err)
	}
	if idx.Summary.TotalSources == 0 || idx.Summary.TotalModules == 0 {
		t.Fatalf("unexpected empty summary: %+v", idx.Summary)
	}
	t.Logf("verified real snapshot %s: %d sources, %d modules",
		idx.SnapshotVersion, idx.Summary.TotalSources, idx.Summary.TotalModules)
}
