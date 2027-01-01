package catalogsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

func semanticRow(row []any) []any {
	i := slices.Index(ShardFields, "fetchedAt")
	out := append([]any{}, row[:i]...)
	return append(out, row[i+1:]...)
}

func preservePublishedTimestamps(previous, source string, records []map[string]any, now string) {
	_, raws := loadPreviousShards(previous, source)
	old := map[string][]any{}
	for _, raw := range raws {
		var shard struct {
			Fields []string `json:"fields"`
			Rows   [][]any  `json:"rows"`
		}
		if json.Unmarshal(raw, &shard) != nil || !slices.Equal(shard.Fields, ShardFields) {
			continue
		}
		for _, row := range shard.Rows {
			if len(row) == len(ShardFields) {
				old[fmt.Sprint(row[0])] = row
			}
		}
	}
	for _, rec := range records {
		row := make([]any, len(ShardFields))
		for i, f := range ShardFields {
			row[i] = rec[f]
		}
		rec["fetchedAt"] = now
		prior := old[fmt.Sprint(rec["id"])]
		if prior == nil {
			continue
		}
		a, _ := canonicalJSONBytes(semanticRow(row), true)
		b, _ := canonicalJSONBytes(semanticRow(prior), true)
		if bytes.Equal(a, b) {
			rec["fetchedAt"] = prior[slices.Index(ShardFields, "fetchedAt")]
		}
	}
}

// SemanticDigest ignores observation timestamps and source tree/health metadata.
// Actual shard bytes are verified first. Registry/author inputs are bound from
// the same checkout, and blob identities cover script-only changes. This
// digest is not the immutable manifest identity of stage B.
func SemanticDigest(dir, registry, authors string) (string, error) {
	idx, err := VerifySnapshot(dir)
	if err != nil {
		return "", err
	}
	sourceRows := map[string][][]any{}
	for _, entry := range idx.Shards {
		raw, err := os.ReadFile(filepath.Join(dir, entry.File))
		if err != nil {
			return "", err
		}
		var shard struct {
			Rows [][]any `json:"rows"`
		}
		if err := json.Unmarshal(raw, &shard); err != nil {
			return "", err
		}
		if _, ok := sourceRows[entry.SourceID]; !ok {
			sourceRows[entry.SourceID] = [][]any{}
		}
		for _, row := range shard.Rows {
			sourceRows[entry.SourceID] = append(sourceRows[entry.SourceID], semanticRow(row))
		}
	}
	for _, rows := range sourceRows {
		sort.Slice(rows, func(i, j int) bool { return fmt.Sprint(rows[i][0]) < fmt.Sprint(rows[j][0]) })
	}
	var registryDoc, authorsDoc, blobHeads any
	for _, item := range []struct {
		path string
		dest *any
	}{{registry, &registryDoc}, {authors, &authorsDoc}, {filepath.Join(dir, "module-blobs.json"), &blobHeads}} {
		raw, err := os.ReadFile(item.path)
		if err != nil {
			return "", err
		}
		if err = json.Unmarshal(raw, item.dest); err != nil {
			return "", err
		}
	}
	inputs := map[string]any{
		"taxonomySha256": idx.TaxonomySHA256,
		"registry":       registryDoc, "authors": authorsDoc, "sources": sourceRows,
		"moduleBlobs": blobHeads, "parserVersion": blobCacheVersion,
	}
	// Consumers pin the commit that last changed producer-manifest.json. Policy
	// changes must advance that pin even when the upstream shards are identical.
	// Omit missing keys to preserve the digest of pre-policy snapshots.
	for _, name := range []string{"aliases.json", "provenance.json", "icon-overrides.json", "legacy-id-aliases.json"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(registry), name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		var doc map[string]any
		if err := json.Unmarshal(data, &doc); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		if doc["schemaVersion"] != float64(1) {
			return "", fmt.Errorf("%s: expected schemaVersion 1", name)
		}
		inputs[name] = doc
	}
	raw, err := canonicalJSONBytes(inputs, true)
	if err != nil {
		return "", err
	}
	return sha256Hex(raw), nil
}
