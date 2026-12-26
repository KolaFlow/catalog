package catalogsync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const AliasesSchemaVersion = 1

var ValidAliasStatuses = []string{"active"}

// AliasesBaseline records the snapshot baseline and reconciliation counts for catalog/aliases.json.
type AliasesBaseline struct {
	BaselineCommit           string `json:"baselineCommit"`
	SourceCount              int    `json:"sourceCount"`
	DisplayModuleCount       int    `json:"displayModuleCount"`
	UniqueBlobCount          int    `json:"uniqueBlobCount"`
	ExactDuplicateGroupCount int    `json:"exactDuplicateGroupCount"`
	FoldedAliasCount         int    `json:"foldedAliasCount"`
	PostFoldCount            int    `json:"postFoldCount"`
}

// AliasGroup represents one exact-duplicate blob group and its retained canonical module.
type AliasGroup struct {
	BlobSHA     string   `json:"blobSha"`
	CanonicalID string   `json:"canonicalId"`
	Aliases     []string `json:"aliases"`
	Reason      string   `json:"reason"`
}

// AliasEntry represents one flat oldId -> canonicalId alias mapping.
type AliasEntry struct {
	OldID       string `json:"oldId"`
	CanonicalID string `json:"canonicalId"`
	BlobSHA     string `json:"blobSha"`
	Reason      string `json:"reason"`
	Status      string `json:"status"`
}

// TombstoneEntry permanently revokes a moduleId; revoked IDs cannot be resurrected by rollback.
type TombstoneEntry struct {
	ModuleID    string `json:"moduleId"`
	Reason      string `json:"reason"`
	RevokedAt   string `json:"revokedAt"`
	NoResurrect bool   `json:"noResurrect"`
}

// SourceRetirementEntry tracks a source retirement record after consumer alias folding lands.
type SourceRetirementEntry struct {
	SourceID            string `json:"sourceId"`
	Reason              string `json:"reason"`
	ReplacementSourceID string `json:"replacementSourceId"`
	Status              string `json:"status"`
}

// NormalizedCandidateEntry reserves the schema for future normalized-content duplicate candidates.
// Candidates must include verified semantic diff evidence before folding.
type NormalizedCandidateEntry struct {
	CandidateGroupID string   `json:"candidateGroupId"`
	ModuleIDs        []string `json:"moduleIds"`
	SemanticDiff     string   `json:"semanticDiff"`
	Decision         string   `json:"decision"`
	ReviewedBy       string   `json:"reviewedBy"`
	ReviewedAt       string   `json:"reviewedAt"`
}

// AliasesDoc is the top-level structure of catalog/aliases.json.
type AliasesDoc struct {
	SchemaVersion        int                        `json:"schemaVersion"`
	Baseline             AliasesBaseline            `json:"baseline"`
	Notes                map[string]string          `json:"notes,omitempty"`
	Groups               []AliasGroup               `json:"groups"`
	Aliases              []AliasEntry               `json:"aliases"`
	Tombstones           []TombstoneEntry           `json:"tombstones"`
	SourceRetirements    []SourceRetirementEntry    `json:"sourceRetirements"`
	NormalizedCandidates []NormalizedCandidateEntry `json:"normalizedCandidates"`
}

// LoadAliases reads and parses an aliases JSON document.
func LoadAliases(path string) (*AliasesDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc AliasesDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse aliases %s: %w", path, err)
	}
	return &doc, nil
}

type ledgerModuleBlob struct {
	SourceID string `json:"sourceId"`
	ModuleID string `json:"moduleId"`
	BlobSHA  string `json:"blobSha"`
}

type ledgerBlobDoc struct {
	TotalSources int                `json:"totalSources"`
	TotalModules int                `json:"totalModules"`
	Modules      []ledgerModuleBlob `json:"modules"`
}

// LoadLedgerModuleBlobs reads moduleId -> blobSha mappings from catalog/provenance-ledger.json.
func LoadLedgerModuleBlobs(path string) (map[string]string, int, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, 0, err
	}
	var doc ledgerBlobDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, 0, 0, fmt.Errorf("parse provenance ledger %s: %w", path, err)
	}
	blobs := make(map[string]string, len(doc.Modules))
	sources := make(map[string]struct{})
	for _, m := range doc.Modules {
		if m.ModuleID == "" {
			return nil, 0, 0, fmt.Errorf("provenance ledger %s contains empty moduleId", path)
		}
		if _, dup := blobs[m.ModuleID]; dup {
			return nil, 0, 0, fmt.Errorf("provenance ledger %s contains duplicate moduleId %q", path, m.ModuleID)
		}
		blobs[m.ModuleID] = strings.TrimSpace(m.BlobSHA)
		if m.SourceID != "" {
			sources[m.SourceID] = struct{}{}
		}
	}
	srcCount := doc.TotalSources
	if srcCount == 0 {
		srcCount = len(sources)
	}
	modCount := doc.TotalModules
	if modCount == 0 {
		modCount = len(blobs)
	}
	return blobs, srcCount, modCount, nil
}

type shardTable struct {
	Fields []string `json:"fields"`
	Rows   [][]any  `json:"rows"`
}

// LoadShardModuleBlobs reads moduleId -> blobSha mappings across all shards referenced by catalog-index.json.
func LoadShardModuleBlobs(distDir string) (map[string]string, int, int, error) {
	indexPath := filepath.Join(distDir, "catalog-index.json")
	rawIdx, err := os.ReadFile(indexPath)
	if err != nil {
		return nil, 0, 0, err
	}
	var idx IndexDoc
	if err := json.Unmarshal(rawIdx, &idx); err != nil {
		return nil, 0, 0, fmt.Errorf("parse catalog index %s: %w", indexPath, err)
	}
	blobs := make(map[string]string, idx.Summary.TotalModules)
	sources := make(map[string]struct{})
	for _, sm := range idx.Shards {
		shardPath := filepath.Join(distDir, sm.File)
		rawShard, err := os.ReadFile(shardPath)
		if err != nil {
			return nil, 0, 0, err
		}
		var st shardTable
		if err := json.Unmarshal(rawShard, &st); err != nil {
			return nil, 0, 0, fmt.Errorf("parse shard %s: %w", shardPath, err)
		}
		idIdx, shaIdx, sidIdx := -1, -1, -1
		for i, f := range st.Fields {
			switch f {
			case "id":
				idIdx = i
			case "blobSha":
				shaIdx = i
			case "sourceId":
				sidIdx = i
			}
		}
		if idIdx < 0 || shaIdx < 0 || sidIdx < 0 {
			return nil, 0, 0, fmt.Errorf("shard %s missing required fields (id/blobSha/sourceId)", shardPath)
		}
		for _, row := range st.Rows {
			if len(row) <= idIdx || len(row) <= shaIdx || len(row) <= sidIdx {
				return nil, 0, 0, fmt.Errorf("shard %s contains truncated row", shardPath)
			}
			modID, _ := row[idIdx].(string)
			blobSHA, _ := row[shaIdx].(string)
			srcID, _ := row[sidIdx].(string)
			if modID == "" {
				return nil, 0, 0, fmt.Errorf("shard %s contains empty module id", shardPath)
			}
			if _, dup := blobs[modID]; dup {
				return nil, 0, 0, fmt.Errorf("shards contain duplicate moduleId %q", modID)
			}
			blobs[modID] = strings.TrimSpace(blobSHA)
			if srcID != "" {
				sources[srcID] = struct{}{}
			}
		}
	}
	return blobs, len(sources), len(blobs), nil
}

func validateModuleIDFormat(scope, modID string) error {
	sid, slug, ok := strings.Cut(modID, ":")
	if !ok || sid == "" || slug == "" || strings.Contains(slug, ":") {
		return fmt.Errorf("%s: moduleId %q must match <sourceId>:<slug>", scope, modID)
	}
	return nil
}

// ValidateAliases strictly validates schema, graph invariants (no duplicates, self-aliases,
// chains, cycles, or tombstone conflicts), blobSha parity against moduleBlobs, group/flat
// consistency, and baseline count reconciliation.
func ValidateAliases(doc *AliasesDoc, moduleBlobs map[string]string, sourceCount int) error {
	if doc == nil {
		return fmt.Errorf("aliases doc is nil")
	}
	if len(moduleBlobs) == 0 {
		return fmt.Errorf("moduleBlobs map is empty")
	}
	if doc.SchemaVersion != AliasesSchemaVersion {
		return fmt.Errorf("unsupported aliases schemaVersion %d (want %d)", doc.SchemaVersion, AliasesSchemaVersion)
	}
	if doc.Groups == nil {
		return fmt.Errorf("aliases groups must be a JSON array")
	}
	if doc.Aliases == nil {
		return fmt.Errorf("aliases list must be a JSON array")
	}
	if doc.Tombstones == nil {
		return fmt.Errorf("aliases tombstones must be a JSON array")
	}
	if doc.SourceRetirements == nil {
		return fmt.Errorf("aliases sourceRetirements must be a JSON array")
	}
	if doc.NormalizedCandidates == nil {
		return fmt.Errorf("aliases normalizedCandidates must be a JSON array")
	}
	if strings.TrimSpace(doc.Baseline.BaselineCommit) == "" {
		return fmt.Errorf("baseline.baselineCommit must be non-empty")
	}
	if sourceCount > 0 && doc.Baseline.SourceCount != sourceCount {
		return fmt.Errorf("baseline.sourceCount %d does not match actual source count %d", doc.Baseline.SourceCount, sourceCount)
	}
	if doc.Baseline.DisplayModuleCount != len(moduleBlobs) {
		return fmt.Errorf("baseline.displayModuleCount %d does not match actual module count %d", doc.Baseline.DisplayModuleCount, len(moduleBlobs))
	}

	uniqueBlobSet := make(map[string]struct{}, len(moduleBlobs))
	for modID, sha := range moduleBlobs {
		if trimmed := strings.TrimSpace(sha); trimmed != "" {
			uniqueBlobSet[trimmed] = struct{}{}
		} else {
			return fmt.Errorf("module %q has empty blobSha", modID)
		}
	}
	actualUniqueBlobs := len(uniqueBlobSet)
	if doc.Baseline.UniqueBlobCount != actualUniqueBlobs {
		return fmt.Errorf("baseline.uniqueBlobCount %d does not match actual unique blob count %d", doc.Baseline.UniqueBlobCount, actualUniqueBlobs)
	}
	if doc.Baseline.ExactDuplicateGroupCount != len(doc.Groups) {
		return fmt.Errorf("baseline.exactDuplicateGroupCount %d does not match groups length %d", doc.Baseline.ExactDuplicateGroupCount, len(doc.Groups))
	}
	if doc.Baseline.FoldedAliasCount != len(doc.Aliases) {
		return fmt.Errorf("baseline.foldedAliasCount %d does not match aliases length %d", doc.Baseline.FoldedAliasCount, len(doc.Aliases))
	}
	expectedPostFold := doc.Baseline.DisplayModuleCount - doc.Baseline.FoldedAliasCount
	if doc.Baseline.PostFoldCount != expectedPostFold {
		return fmt.Errorf("baseline.postFoldCount %d does not equal displayModuleCount (%d) - foldedAliasCount (%d) = %d",
			doc.Baseline.PostFoldCount, doc.Baseline.DisplayModuleCount, doc.Baseline.FoldedAliasCount, expectedPostFold)
	}
	if expectedPostFold != doc.Baseline.UniqueBlobCount {
		return fmt.Errorf("count reconciliation failed: displayModuleCount (%d) - foldedAliasCount (%d) = %d != uniqueBlobCount (%d)",
			doc.Baseline.DisplayModuleCount, doc.Baseline.FoldedAliasCount, expectedPostFold, doc.Baseline.UniqueBlobCount)
	}

	// Validate tombstones.
	tombstones := make(map[string]struct{}, len(doc.Tombstones))
	for i, tb := range doc.Tombstones {
		scope := fmt.Sprintf("tombstones[%d]", i)
		if err := validateModuleIDFormat(scope, tb.ModuleID); err != nil {
			return err
		}
		if _, dup := tombstones[tb.ModuleID]; dup {
			return fmt.Errorf("%s: duplicate tombstone moduleId %q", scope, tb.ModuleID)
		}
		if strings.TrimSpace(tb.Reason) == "" {
			return fmt.Errorf("%s: reason must be non-empty", scope)
		}
		if strings.TrimSpace(tb.RevokedAt) == "" {
			return fmt.Errorf("%s: revokedAt must be non-empty", scope)
		}
		if !tb.NoResurrect {
			return fmt.Errorf("%s: noResurrect must be true", scope)
		}
		tombstones[tb.ModuleID] = struct{}{}
	}

	// Validate flat aliases.
	aliasByOld := make(map[string]AliasEntry, len(doc.Aliases))
	oldToCanonical := make(map[string]string, len(doc.Aliases))
	for i, entry := range doc.Aliases {
		scope := fmt.Sprintf("aliases[%d]", i)
		if err := validateModuleIDFormat(scope+".oldId", entry.OldID); err != nil {
			return err
		}
		if err := validateModuleIDFormat(scope+".canonicalId", entry.CanonicalID); err != nil {
			return err
		}
		if strings.TrimSpace(entry.BlobSHA) == "" {
			return fmt.Errorf("%s: blobSha must be non-empty", scope)
		}
		if strings.TrimSpace(entry.Reason) == "" {
			return fmt.Errorf("%s: reason must be non-empty", scope)
		}
		if !slices.Contains(ValidAliasStatuses, entry.Status) {
			return fmt.Errorf("%s: invalid status %q", scope, entry.Status)
		}
		if entry.OldID == entry.CanonicalID {
			return fmt.Errorf("%s: self-alias detected for %q", scope, entry.OldID)
		}
		if _, dup := aliasByOld[entry.OldID]; dup {
			return fmt.Errorf("%s: duplicate oldId %q", scope, entry.OldID)
		}
		if _, revoked := tombstones[entry.OldID]; revoked {
			return fmt.Errorf("%s: oldId %q conflicts with tombstone", scope, entry.OldID)
		}
		if _, revoked := tombstones[entry.CanonicalID]; revoked {
			return fmt.Errorf("%s: canonicalId %q is tombstoned", scope, entry.CanonicalID)
		}
		oldSHA, ok := moduleBlobs[entry.OldID]
		if !ok {
			return fmt.Errorf("%s: oldId %q not found in catalog modules", scope, entry.OldID)
		}
		canSHA, ok := moduleBlobs[entry.CanonicalID]
		if !ok {
			return fmt.Errorf("%s: canonicalId %q not found in catalog modules", scope, entry.CanonicalID)
		}
		if oldSHA == "" || canSHA == "" {
			return fmt.Errorf("%s: empty blobSha in catalog for %q or %q", scope, entry.OldID, entry.CanonicalID)
		}
		if oldSHA != entry.BlobSHA {
			return fmt.Errorf("%s: oldId %q blobSha %q does not match alias blobSha %q", scope, entry.OldID, oldSHA, entry.BlobSHA)
		}
		if canSHA != entry.BlobSHA {
			return fmt.Errorf("%s: canonicalId %q blobSha %q does not match alias blobSha %q", scope, entry.CanonicalID, canSHA, entry.BlobSHA)
		}
		aliasByOld[entry.OldID] = entry
		oldToCanonical[entry.OldID] = entry.CanonicalID
	}

	// Detect cycles first, then chained aliases.
	for _, entry := range doc.Aliases {
		seen := map[string]struct{}{entry.OldID: {}}
		curr := entry.CanonicalID
		for {
			if _, inCycle := seen[curr]; inCycle {
				return fmt.Errorf("alias cycle detected involving %q -> %q", entry.OldID, curr)
			}
			next, hasNext := oldToCanonical[curr]
			if !hasNext {
				break
			}
			seen[curr] = struct{}{}
			curr = next
		}
	}
	for i, entry := range doc.Aliases {
		if _, isOld := oldToCanonical[entry.CanonicalID]; isOld {
			return fmt.Errorf("aliases[%d]: chained alias detected (%q -> %q is itself an oldId)", i, entry.OldID, entry.CanonicalID)
		}
	}

	// Validate groups and verify 1:1 consistency with flat aliases.
	groupSHAs := make(map[string]struct{}, len(doc.Groups))
	seenInGroups := make(map[string]struct{}, len(doc.Aliases))
	for i, g := range doc.Groups {
		scope := fmt.Sprintf("groups[%d]", i)
		if strings.TrimSpace(g.BlobSHA) == "" {
			return fmt.Errorf("%s: blobSha must be non-empty", scope)
		}
		if _, dup := groupSHAs[g.BlobSHA]; dup {
			return fmt.Errorf("%s: duplicate group blobSha %q", scope, g.BlobSHA)
		}
		groupSHAs[g.BlobSHA] = struct{}{}
		if err := validateModuleIDFormat(scope+".canonicalId", g.CanonicalID); err != nil {
			return err
		}
		if strings.TrimSpace(g.Reason) == "" {
			return fmt.Errorf("%s: reason must be non-empty", scope)
		}
		if len(g.Aliases) == 0 {
			return fmt.Errorf("%s: aliases must be non-empty", scope)
		}
		if _, revoked := tombstones[g.CanonicalID]; revoked {
			return fmt.Errorf("%s: canonicalId %q is tombstoned", scope, g.CanonicalID)
		}
		canSHA, ok := moduleBlobs[g.CanonicalID]
		if !ok {
			return fmt.Errorf("%s: canonicalId %q not found in catalog modules", scope, g.CanonicalID)
		}
		if canSHA != g.BlobSHA {
			return fmt.Errorf("%s: canonicalId %q blobSha %q does not match group blobSha %q", scope, g.CanonicalID, canSHA, g.BlobSHA)
		}
		prev := ""
		for j, oldID := range g.Aliases {
			if j > 0 && oldID <= prev {
				return fmt.Errorf("%s: aliases must be sorted and unique (got %q after %q)", scope, oldID, prev)
			}
			prev = oldID
			if oldID == g.CanonicalID {
				return fmt.Errorf("%s: self-alias detected for %q", scope, oldID)
			}
			entry, exists := aliasByOld[oldID]
			if !exists {
				return fmt.Errorf("%s: alias %q missing from flat aliases array", scope, oldID)
			}
			if entry.CanonicalID != g.CanonicalID {
				return fmt.Errorf("%s: alias %q canonicalId %q does not match group canonicalId %q", scope, oldID, entry.CanonicalID, g.CanonicalID)
			}
			if entry.BlobSHA != g.BlobSHA {
				return fmt.Errorf("%s: alias %q blobSha %q does not match group blobSha %q", scope, oldID, entry.BlobSHA, g.BlobSHA)
			}
			if _, dup := seenInGroups[oldID]; dup {
				return fmt.Errorf("%s: alias %q appears in multiple groups", scope, oldID)
			}
			seenInGroups[oldID] = struct{}{}
		}
	}
	for _, entry := range doc.Aliases {
		if _, ok := seenInGroups[entry.OldID]; !ok {
			return fmt.Errorf("flat alias %q is not referenced by any group", entry.OldID)
		}
	}

	return nil
}
