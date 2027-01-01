package manifest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildManifestAndPointer(t *testing.T) {
	root := t.TempDir()
	reg := filepath.Join(root, "catalog")
	out := filepath.Join(root, "dist")
	if err := os.MkdirAll(reg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, f := range []string{"sources.json", "authors.json", "taxonomy.json"} {
		if err := os.WriteFile(filepath.Join(reg, f), []byte(`{"schemaVersion":1}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(out, "catalog-index.json"), []byte(`{"snapshotVersion":"snap-123","shards":[{"file":"catalog-alpha.json"}]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		"catalog-alpha.json", "catalog-audit.json", "changelog.json",
		"module-notes.json", "module-blobs.json", "status.json", "dead-links.json",
		"script-urls.json", // operational sidecar: must be excluded
	} {
		if err := os.WriteFile(filepath.Join(out, f), []byte(`{"ok":true}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(out, "semantic-digest.txt"), []byte("deadbeef\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "authorization.json"), []byte(`{"ids":{}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	commit := "0123456789abcdef0123456789abcdef01234567"
	sha, err := Build(out, reg, commit)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	mRaw, err := os.ReadFile(filepath.Join(out, "producer-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m ProducerManifest
	if err := json.Unmarshal(mRaw, &m); err != nil {
		t.Fatal(err)
	}
	if m.RegistryCommit != commit {
		t.Fatalf("registryCommit mismatch: %s", m.RegistryCommit)
	}
	if _, excluded := m.Files["script-urls.json"]; excluded {
		t.Fatalf("script-urls.json must be excluded from producer-manifest.json")
	}
	if _, ok := m.Files["authorization.json"]; !ok {
		t.Fatalf("optional authorization.json must be included when present")
	}

	pRaw, err := os.ReadFile(filepath.Join(out, "public-release.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p PublicRelease
	if err := json.Unmarshal(pRaw, &p); err != nil {
		t.Fatal(err)
	}
	if p.ProducerManifestSHA256 != sha || p.ProducerManifestBytes != len(mRaw) {
		t.Fatalf("public-release.json does not match producer-manifest.json: %+v", p)
	}
}

func TestBuildParityWithCheckedInDist(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	distDir := filepath.Join(repoRoot, "catalog", "dist")
	regDir := filepath.Join(repoRoot, "catalog")
	origManifest, err := os.ReadFile(filepath.Join(distDir, "producer-manifest.json"))
	if os.IsNotExist(err) {
		t.Skip("catalog/dist/producer-manifest.json not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	origPointer, err := os.ReadFile(filepath.Join(distDir, "public-release.json"))
	if err != nil {
		t.Fatal(err)
	}
	var origM ProducerManifest
	if err := json.Unmarshal(origManifest, &origM); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	entries, err := os.ReadDir(distDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(distDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, e.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Build(tmp, regDir, origM.RegistryCommit); err != nil {
		t.Fatalf("Build parity failed: %v", err)
	}
	gotManifest, _ := os.ReadFile(filepath.Join(tmp, "producer-manifest.json"))
	gotPointer, _ := os.ReadFile(filepath.Join(tmp, "public-release.json"))
	if !bytes.Equal(gotManifest, origManifest) {
		t.Fatalf("producer-manifest.json differs from checked-in Python output\ngot len=%d want len=%d", len(gotManifest), len(origManifest))
	}
	if !bytes.Equal(gotPointer, origPointer) {
		t.Fatalf("public-release.json differs from checked-in Python output\ngot=%s\nwant=%s", gotPointer, origPointer)
	}
}
