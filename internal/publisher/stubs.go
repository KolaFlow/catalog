package publisher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// PagesPublisher is reserved for future GitHub Pages direct artifact deployment.
// When DryRun is true, it stages files and emits pages-manifest.json so future
// migration can be verified without changing the core Go engine.
type PagesPublisher struct {
	StageDir string
	DryRun   bool
}

func (p *PagesPublisher) Name() string { return "pages" }

func (p *PagesPublisher) Publish(_ context.Context, set ArtifactSet) (PublishResult, error) {
	if !p.DryRun {
		return PublishResult{}, ErrNotEnabled
	}
	return stageManifest(p.Name(), p.StageDir, "pages-manifest.json", set)
}

// ReleasePublisher is reserved for future GitHub Release Asset snapshots and rollback.
// When DryRun is true, it stages files and emits release-manifest.json.
type ReleasePublisher struct {
	StageDir string
	DryRun   bool
}

func (p *ReleasePublisher) Name() string { return "release" }

func (p *ReleasePublisher) Publish(_ context.Context, set ArtifactSet) (PublishResult, error) {
	if !p.DryRun {
		return PublishResult{}, ErrNotEnabled
	}
	return stageManifest(p.Name(), p.StageDir, "release-manifest.json", set)
}

type stagedFile struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func stageManifest(target, stageDir, manifestName string, set ArtifactSet) (PublishResult, error) {
	if stageDir == "" {
		var err error
		stageDir, err = os.MkdirTemp("", "catalog-"+target+"-*")
		if err != nil {
			return PublishResult{}, err
		}
	}
	if err := applyArtifacts(stageDir, set); err != nil {
		return PublishResult{}, err
	}
	var entries []stagedFile
	err := filepath.WalkDir(stageDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(stageDir, path)
		if err != nil {
			return err
		}
		if rel == manifestName {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		entries = append(entries, stagedFile{
			Path:   filepath.ToSlash(rel),
			Bytes:  int64(len(raw)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		return nil
	})
	if err != nil {
		return PublishResult{}, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	doc := map[string]any{
		"schemaVersion": 1,
		"target":        target,
		"tag":           set.Tag,
		"message":       set.Message,
		"files":         entries,
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return PublishResult{}, err
	}
	if err := os.WriteFile(filepath.Join(stageDir, manifestName), append(raw, '\n'), 0o644); err != nil {
		return PublishResult{}, err
	}
	return PublishResult{
		Target:  target,
		Ref:     stageDir,
		Skipped: false,
		Reason:  "dry-run-staged",
	}, nil
}
