package health

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMergeSemanticSkipTimestampOnly(t *testing.T) {
	dir := t.TempDir()
	healthFile := filepath.Join(dir, "health.json")
	statusFile := filepath.Join(dir, "status.json")
	auditFile := filepath.Join(dir, "catalog-audit.json")

	initial := `{
  "schemaVersion": 1,
  "status": {
    "schemaVersion": 1,
    "catalog": {
      "snapshotVersion": "snap-1",
      "totalModules": 10,
      "totalSources": 2,
      "lastCheckedAt": "2026-12-31T00:00:00Z",
      "lastSuccessAt": "2026-12-31T00:00:00Z"
    }
  },
  "sourceHealth": {
    "alpha": {
      "status": "ok",
      "sourceHead": "abc123",
      "lastCheckedAt": "2026-12-31T00:00:00Z",
      "lastSuccessAt": "2026-12-31T00:00:00Z"
    }
  },
  "deadUrls": []
}
`
	if err := os.WriteFile(healthFile, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	// Only timestamps advanced; business & sourceHealth state identical.
	if err := os.WriteFile(statusFile, []byte(`{"catalog":{"snapshotVersion":"snap-1","totalModules":10,"totalSources":2,"lastCheckedAt":"2027-01-01T03:00:00Z","lastSuccessAt":"2027-01-01T03:00:00Z"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(auditFile, []byte(`{"sourceHealth":{"alpha":{"status":"ok","sourceHead":"abc123","lastCheckedAt":"2027-01-01T03:00:00Z","lastSuccessAt":"2027-01-01T03:00:00Z"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Merge(MergeOptions{
		Mode:         "sync",
		HealthFile:   healthFile,
		StatusFile:   statusFile,
		AuditFile:    auditFile,
		SemanticSkip: true,
	})
	if err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if res.Changed || res.SemanticChanged || res.SkippedReason != "semantic-noop" {
		t.Fatalf("expected semantic-noop skip, got %+v", res)
	}
	got, _ := os.ReadFile(healthFile)
	if string(got) != initial {
		t.Fatalf("expected health.json to remain untouched on timestamp-only update")
	}

	// Now change sourceHealth status -> must write!
	if err := os.WriteFile(auditFile, []byte(`{"sourceHealth":{"alpha":{"status":"isolated","sourceHead":"abc123","lastCheckedAt":"2027-01-01T06:00:00Z","lastSuccessAt":"2027-01-01T03:00:00Z"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, err := Merge(MergeOptions{
		Mode:         "sync",
		HealthFile:   healthFile,
		StatusFile:   statusFile,
		AuditFile:    auditFile,
		SemanticSkip: true,
	})
	if err != nil {
		t.Fatalf("Merge 2 failed: %v", err)
	}
	if !res2.Changed || !res2.SemanticChanged {
		t.Fatalf("expected real status change to write health.json, got %+v", res2)
	}
}

func TestMergeLinkCheckMonotonicAndSemantic(t *testing.T) {
	dir := t.TempDir()
	healthFile := filepath.Join(dir, "health.json")
	statusFile := filepath.Join(dir, "status.json")
	deadFile := filepath.Join(dir, "dead-links.json")

	initial := `{"schemaVersion":1,"status":{"schemaVersion":1,"linkCheck":{"probed":100,"ok":90,"dead":10,"unknown":0,"lastSuccessAt":"2027-01-01T01:00:00Z"}},"sourceHealth":{},"deadUrls":["https://dead.example/a"]}`
	_ = os.WriteFile(healthFile, []byte(initial), 0o644)
	_ = os.WriteFile(deadFile, []byte(`{"deadUrls":["https://dead.example/a"]}`), 0o644)

	// Older timestamp -> skipped.
	_ = os.WriteFile(statusFile, []byte(`{"linkCheck":{"probed":100,"ok":89,"dead":11,"unknown":0,"lastSuccessAt":"2026-12-31T23:00:00Z"}}`), 0o644)
	res, err := Merge(MergeOptions{Mode: "link-check", HealthFile: healthFile, StatusFile: statusFile, DeadLinksFile: deadFile, SemanticSkip: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.SkippedReason != "older-timestamp" {
		t.Fatalf("expected older-timestamp skip, got %+v", res)
	}

	// Newer timestamp, identical counts & deadUrls -> semantic-noop.
	_ = os.WriteFile(statusFile, []byte(`{"linkCheck":{"probed":100,"ok":90,"dead":10,"unknown":0,"lastSuccessAt":"2027-01-02T01:00:00Z"}}`), 0o644)
	res2, err := Merge(MergeOptions{Mode: "link-check", HealthFile: healthFile, StatusFile: statusFile, DeadLinksFile: deadFile, SemanticSkip: true})
	if err != nil {
		t.Fatal(err)
	}
	if res2.SkippedReason != "semantic-noop" {
		t.Fatalf("expected semantic-noop skip, got %+v", res2)
	}
}
