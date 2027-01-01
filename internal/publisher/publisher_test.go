package publisher

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitPublisherOrphanAndIdempotent(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v: %s", err, out)
	}

	srcDir := t.TempDir()
	dataFile := filepath.Join(srcDir, "public-release.json")
	if err := os.WriteFile(dataFile, []byte(`{"snapshotVersion":"snap-1"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pub := &GitPublisher{
		RepoURL:         bare,
		Branch:          "data",
		BootstrapOrphan: true,
	}

	// 1. First publish creates orphan "data" branch.
	res1, err := pub.Publish(context.Background(), ArtifactSet{
		Files:   []ArtifactFile{{Src: dataFile, Dest: "catalog/dist/public-release.json"}},
		Message: "chore(data): bootstrap data branch",
	})
	if err != nil {
		t.Fatalf("first publish failed: %v", err)
	}
	if res1.Skipped || res1.Commit == "" {
		t.Fatalf("expected commit on first publish, got %+v", res1)
	}

	// 2. Identical publish must be idempotent no-op (0 new commits).
	res2, err := pub.Publish(context.Background(), ArtifactSet{
		Files:   []ArtifactFile{{Src: dataFile, Dest: "catalog/dist/public-release.json"}},
		Message: "chore(data): noop",
	})
	if err != nil {
		t.Fatalf("second publish failed: %v", err)
	}
	if !res2.Skipped || res2.Commit != res1.Commit {
		t.Fatalf("expected skipped no-op with same commit %s, got %+v", res1.Commit, res2)
	}

	// 3. Real content change must advance commit.
	if err := os.WriteFile(dataFile, []byte(`{"snapshotVersion":"snap-2"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res3, err := pub.Publish(context.Background(), ArtifactSet{
		Files:   []ArtifactFile{{Src: dataFile, Dest: "catalog/dist/public-release.json"}},
		Message: "chore(data): update snap-2",
	})
	if err != nil {
		t.Fatalf("third publish failed: %v", err)
	}
	if res3.Skipped || res3.Commit == res1.Commit {
		t.Fatalf("expected new commit on update, got %+v", res3)
	}

	// Verify commit count on data branch is exactly 2.
	out, err := exec.Command("git", "-C", bare, "rev-list", "--count", "refs/heads/data").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "2" {
		t.Fatalf("expected 2 commits on data branch, got %s", got)
	}
}

func TestReservedPublishers(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a.json")
	_ = os.WriteFile(src, []byte(`{"ok":true}`+"\n"), 0o644)

	pagesLive := &PagesPublisher{}
	if _, err := pagesLive.Publish(context.Background(), ArtifactSet{}); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("expected ErrNotEnabled for live PagesPublisher, got %v", err)
	}
	relLive := &ReleasePublisher{}
	if _, err := relLive.Publish(context.Background(), ArtifactSet{}); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("expected ErrNotEnabled for live ReleasePublisher, got %v", err)
	}

	stagePages := t.TempDir()
	pagesDry := &PagesPublisher{StageDir: stagePages, DryRun: true}
	if res, err := pagesDry.Publish(context.Background(), ArtifactSet{
		Files:   []ArtifactFile{{Src: src, Dest: "a.json"}},
		Message: "dry run pages",
	}); err != nil || res.Reason != "dry-run-staged" {
		t.Fatalf("pages dry-run failed: res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(filepath.Join(stagePages, "pages-manifest.json")); err != nil {
		t.Fatalf("expected pages-manifest.json: %v", err)
	}

	stageRel := t.TempDir()
	relDry := &ReleasePublisher{StageDir: stageRel, DryRun: true}
	if res, err := relDry.Publish(context.Background(), ArtifactSet{
		Files:   []ArtifactFile{{Src: src, Dest: "a.json"}},
		Tag:     "snap-1",
		Message: "dry run release",
	}); err != nil || res.Reason != "dry-run-staged" {
		t.Fatalf("release dry-run failed: res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(filepath.Join(stageRel, "release-manifest.json")); err != nil {
		t.Fatalf("expected release-manifest.json: %v", err)
	}
}
