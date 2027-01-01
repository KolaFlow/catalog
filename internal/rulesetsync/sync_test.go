package rulesetsync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestRunConcurrentAndSemanticNoop(t *testing.T) {
	var body atomic.Value
	body.Store("DOMAIN-SUFFIX,example.com\nDOMAIN,a.example.com\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body.Load().(string)))
	}))
	defer srv.Close()

	dir := t.TempDir()
	srcFile := filepath.Join(dir, "sources.json")
	outFile := filepath.Join(dir, "ruleset-index.json")
	statusFile := filepath.Join(dir, "status.json")

	src := SourcesDoc{
		SchemaVersion: 1,
		Sources: []SourceGroup{{
			SourceID: "demo",
			Name:     "Demo",
			License:  "MIT",
			Enabled:  true,
			Rulesets: []SourceItem{
				{ID: "demo:1", Name: "One", Category: "adblock", Format: "RULE-SET", URL: srv.URL + "/1"},
				{ID: "demo:2", Name: "Two", Category: "adblock", Format: "RULE-SET", URL: srv.URL + "/2"},
			},
		}},
	}
	raw, _ := json.Marshal(src)
	_ = os.WriteFile(srcFile, raw, 0o644)

	// First run creates initial index.
	doc1, err := Run(Options{SourcesPath: srcFile, OutFile: outFile, StatusFile: statusFile, Workers: 4, Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if doc1.OKCount != 2 || doc1.TotalRulesets != 2 {
		t.Fatalf("unexpected doc1: %+v", doc1)
	}

	// Second run with identical upstream body preserves generatedAt & checkedAt.
	doc2, err := Run(Options{SourcesPath: srcFile, OutFile: outFile, PrevOutFile: outFile, StatusFile: statusFile, Workers: 4, Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if doc2.GeneratedAt != doc1.GeneratedAt {
		t.Fatalf("expected unchanged generatedAt %s, got %s", doc1.GeneratedAt, doc2.GeneratedAt)
	}
	if doc2.Rulesets[0].CheckedAt != doc1.Rulesets[0].CheckedAt {
		t.Fatalf("expected unchanged checkedAt %s, got %s", doc1.Rulesets[0].CheckedAt, doc2.Rulesets[0].CheckedAt)
	}
}
