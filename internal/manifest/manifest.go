// Package manifest binds a validated catalog snapshot to its input registry
// commit and emits producer-manifest.json and public-release.json without any
// self-referential commit SHA.
//
// It is a 100% byte-for-byte compatible Go replacement for scripts/publish_manifest.py.
package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	shaRe   = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
	shardRe = regexp.MustCompile(`^catalog-[a-z0-9-]+\.json$`)
)

// AUXFiles lists the 11 core files always hashed into producer-manifest.json.
var AUXFiles = []string{
	"catalog-index.json",
	"catalog-audit.json",
	"registry.json",
	"authors.json",
	"taxonomy.json",
	"changelog.json",
	"module-notes.json",
	"module-blobs.json",
	"semantic-digest.txt",
	"status.json",
	"dead-links.json",
}

// OptionalAUXFiles lists sidecars hashed only when emitted as regular files.
var OptionalAUXFiles = []string{
	"module-icons.json",
	"authorization.json",
	"aliases.json",
	"legacy-id-aliases.json",
	"source-contract.json",
	"provenance.json",
	"catalog-bundle.json",
	"catalog-meta-bundle.json",
}

var registryFileCopies = map[string]string{
	"registry.json": "sources.json",
	"authors.json":  "authors.json",
	"taxonomy.json": "taxonomy.json",
}

// FileDigest records the SHA-256 hex digest and byte length of one artifact file.
type FileDigest struct {
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// ProducerManifest is written to producer-manifest.json.
type ProducerManifest struct {
	Files           map[string]FileDigest `json:"files"`
	RegistryCommit  string                `json:"registryCommit"`
	SchemaVersion   int                   `json:"schemaVersion"`
	SemanticDigest  string                `json:"semanticDigest"`
	SnapshotVersion string                `json:"snapshotVersion"`
}

// PublicRelease is the lightweight version pointer written to public-release.json.
type PublicRelease struct {
	ProducerManifestBytes  int    `json:"producerManifestBytes"`
	ProducerManifestSHA256 string `json:"producerManifestSha256"`
	RegistryCommit         string `json:"registryCommit"`
	SchemaVersion          int    `json:"schemaVersion"`
	SemanticDigest         string `json:"semanticDigest"`
	SnapshotVersion        string `json:"snapshotVersion"`
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func canonicalBytes(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Build copies registry files into outDir, hashes all AUX, present OPTIONAL_AUX,
// and shard files, writes producer-manifest.json and public-release.json, and
// returns the producer-manifest.json SHA-256 hex digest.
func Build(outDir, registryDir, commit string) (string, error) {
	if !shaRe.MatchString(commit) {
		return "", fmt.Errorf("invalid registry commit: %q", commit)
	}
	for dst, src := range registryFileCopies {
		raw, err := os.ReadFile(filepath.Join(registryDir, src))
		if err != nil {
			return "", fmt.Errorf("read registry %s: %w", src, err)
		}
		if err := os.WriteFile(filepath.Join(outDir, dst), raw, 0o644); err != nil {
			return "", fmt.Errorf("copy registry %s -> %s: %w", src, dst, err)
		}
	}

	idxRaw, err := os.ReadFile(filepath.Join(outDir, "catalog-index.json"))
	if err != nil {
		return "", fmt.Errorf("read catalog-index.json: %w", err)
	}
	var idx struct {
		SnapshotVersion string `json:"snapshotVersion"`
		Shards          []struct {
			File string `json:"file"`
		} `json:"shards"`
	}
	if err := json.Unmarshal(idxRaw, &idx); err != nil {
		return "", fmt.Errorf("parse catalog-index.json: %w", err)
	}

	nameSet := make(map[string]bool, len(AUXFiles)+len(OptionalAUXFiles)+len(idx.Shards))
	for _, name := range AUXFiles {
		nameSet[name] = true
	}
	for _, name := range OptionalAUXFiles {
		p := filepath.Join(outDir, name)
		fi, err := os.Lstat(p)
		if err == nil && fi.Mode().IsRegular() {
			nameSet[name] = true
		}
	}
	for _, entry := range idx.Shards {
		if !shardRe.MatchString(entry.File) {
			return "", fmt.Errorf("invalid shard filename: %q", entry.File)
		}
		nameSet[entry.File] = true
	}

	digestRaw, err := os.ReadFile(filepath.Join(outDir, "semantic-digest.txt"))
	if err != nil {
		return "", fmt.Errorf("read semantic-digest.txt: %w", err)
	}
	semDigest := strings.TrimSpace(string(digestRaw))

	names := make([]string, 0, len(nameSet))
	for n := range nameSet {
		names = append(names, n)
	}
	sort.Strings(names)

	files := make(map[string]FileDigest, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil {
			return "", fmt.Errorf("read %s: %w", name, err)
		}
		files[name] = FileDigest{
			Bytes:  len(raw),
			SHA256: sha256Hex(raw),
		}
	}

	manifestDoc := ProducerManifest{
		SchemaVersion:   1,
		RegistryCommit:  commit,
		SemanticDigest:  semDigest,
		SnapshotVersion: idx.SnapshotVersion,
		Files:           files,
	}
	manifestBytes, err := canonicalBytes(manifestDoc)
	if err != nil {
		return "", fmt.Errorf("encode producer-manifest.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "producer-manifest.json"), manifestBytes, 0o644); err != nil {
		return "", fmt.Errorf("write producer-manifest.json: %w", err)
	}

	manifestSHA := sha256Hex(manifestBytes)
	pointer := PublicRelease{
		SchemaVersion:          1,
		SnapshotVersion:        idx.SnapshotVersion,
		SemanticDigest:         semDigest,
		RegistryCommit:         commit,
		ProducerManifestSHA256: manifestSHA,
		ProducerManifestBytes:  len(manifestBytes),
	}
	pointerBytes, err := canonicalBytes(pointer)
	if err != nil {
		return "", fmt.Errorf("encode public-release.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "public-release.json"), pointerBytes, 0o644); err != nil {
		return "", fmt.Errorf("write public-release.json: %w", err)
	}
	return manifestSHA, nil
}
