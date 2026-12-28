package catalogsync

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func cloneAliases(t *testing.T, src *AliasesDoc) *AliasesDoc {
	t.Helper()
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal aliases: %v", err)
	}
	var cp AliasesDoc
	if err := json.Unmarshal(raw, &cp); err != nil {
		t.Fatalf("unmarshal aliases copy: %v", err)
	}
	return &cp
}

func TestRealCatalogAliasesValid(t *testing.T) {
	root := filepath.Join("..", "..")
	aliases, err := LoadAliases(filepath.Join(root, "catalog", "aliases.json"))
	if err != nil {
		t.Fatalf("LoadAliases failed: %v", err)
	}

	ledgerBlobs, ledgerSources, ledgerModules, err := LoadLedgerModuleBlobs(filepath.Join(root, "catalog", "provenance-ledger.json"))
	if err != nil {
		t.Fatalf("LoadLedgerModuleBlobs failed: %v", err)
	}
	shardBlobs, shardSources, shardModules, err := LoadShardModuleBlobs(filepath.Join(root, "catalog", "dist"))
	if err != nil {
		t.Fatalf("LoadShardModuleBlobs failed: %v", err)
	}

	if err := ValidateAliases(aliases, ledgerBlobs, ledgerSources); err != nil {
		t.Fatalf("ValidateAliases failed against ledger: %v", err)
	}

	// Verify expected reconciliation baseline explicitly against the pinned provenance-ledger.json.
	if aliases.Baseline.SourceCount != 79 ||
		aliases.Baseline.DisplayModuleCount != 1779 ||
		aliases.Baseline.UniqueBlobCount != 1762 ||
		aliases.Baseline.ExactDuplicateGroupCount != 12 ||
		aliases.Baseline.FoldedAliasCount != 17 ||
		aliases.Baseline.PostFoldCount != 1762 {
		t.Fatalf("unexpected baseline counts: %+v", aliases.Baseline)
	}
	if len(aliases.Groups) != 12 {
		t.Fatalf("expected 12 groups, got %d", len(aliases.Groups))
	}
	if len(aliases.Aliases) != 17 {
		t.Fatalf("expected 17 flat aliases, got %d", len(aliases.Aliases))
	}
	// A7 (miniapp-server#145) 撤销实证落地后允许真实墓碑；退役候选与标准化候选仍须为空。
	if len(aliases.Tombstones) != 2 {
		t.Fatalf("expected exactly 2 tombstones, got %d", len(aliases.Tombstones))
	}
	wantTombstones := []struct {
		moduleID  string
		revokedAt string
	}{
		{moduleID: "blankmagic:module--block--advertisingplus", revokedAt: "2026-12-23"},
		{moduleID: "nekosayax-simplelive:simplelive", revokedAt: "2026-12-25"},
	}
	for i, want := range wantTombstones {
		tb := aliases.Tombstones[i]
		if tb.ModuleID != want.moduleID || !tb.NoResurrect ||
			tb.RevokedAt != want.revokedAt || strings.TrimSpace(tb.Reason) == "" {
			t.Fatalf("unexpected tombstone entry[%d]: %+v", i, tb)
		}
	}
	if len(aliases.SourceRetirements) != 0 || len(aliases.NormalizedCandidates) != 0 {
		t.Fatalf("expected empty sourceRetirements/normalizedCandidates until retirement evaluation lands")
	}

	// When live catalog/dist/ still matches the pinned baseline, enforce full byte-for-byte parity.
	// When live catalog/dist/ advances beyond baseline (e.g. after catalog-sync.yml adds new sources),
	// keep verifying non-regression and alias endpoint health without failing CI on growth alone.
	if shardSources == ledgerSources && shardModules == ledgerModules {
		if len(ledgerBlobs) != len(shardBlobs) {
			t.Fatalf("ledger vs shard module map len mismatch: %d vs %d", len(ledgerBlobs), len(shardBlobs))
		}
		for id, lsha := range ledgerBlobs {
			ssha, ok := shardBlobs[id]
			if !ok {
				t.Fatalf("module %q present in ledger but missing from shards", id)
			}
			if lsha != ssha {
				t.Fatalf("module %q blobSha mismatch ledger=%q shard=%q", id, lsha, ssha)
			}
		}
		if err := ValidateAliases(aliases, shardBlobs, shardSources); err != nil {
			t.Fatalf("ValidateAliases failed against shards: %v", err)
		}
	} else {
		if shardSources < ledgerSources {
			t.Fatalf("live shards regressed below baseline source count: shards=%d baseline=%d",
				shardSources, ledgerSources)
		}
		for _, a := range aliases.Aliases {
			csha, ok := shardBlobs[a.CanonicalID]
			if !ok {
				t.Fatalf("alias canonicalId %q missing from live shards", a.CanonicalID)
			}
			if csha == "" {
				t.Fatalf("alias canonicalId %q has empty blobSha in live shards", a.CanonicalID)
			}
			if osha, ok := shardBlobs[a.OldID]; ok && osha == "" {
				t.Fatalf("alias oldId %q has empty blobSha in live shards", a.OldID)
			}
		}
	}
}

func TestValidateAliasesRejectsInvalidCases(t *testing.T) {
	const shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	blobs := map[string]string{
		"orig:mod1": shaA,
		"dup1:mod1": shaA,
		"dup2:mod1": shaA,
		"other:mod": shaB,
	}
	base := &AliasesDoc{
		SchemaVersion: 1,
		Baseline: AliasesBaseline{
			BaselineCommit:           "deadbeef",
			SourceCount:              4,
			DisplayModuleCount:       4,
			UniqueBlobCount:          2,
			ExactDuplicateGroupCount: 1,
			FoldedAliasCount:         2,
			PostFoldCount:            2,
		},
		Groups: []AliasGroup{
			{
				BlobSHA:     shaA,
				CanonicalID: "orig:mod1",
				Aliases:     []string{"dup1:mod1", "dup2:mod1"},
				Reason:      "keep original",
			},
		},
		Aliases: []AliasEntry{
			{OldID: "dup1:mod1", CanonicalID: "orig:mod1", BlobSHA: shaA, Reason: "dup 1", Status: "active"},
			{OldID: "dup2:mod1", CanonicalID: "orig:mod1", BlobSHA: shaA, Reason: "dup 2", Status: "active"},
		},
		Tombstones:           []TombstoneEntry{},
		SourceRetirements:    []SourceRetirementEntry{},
		NormalizedCandidates: []NormalizedCandidateEntry{},
	}

	if err := ValidateAliases(base, blobs, 4); err != nil {
		t.Fatalf("expected valid baseline aliases doc, got: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(d *AliasesDoc)
		want   string
	}{
		{
			name:   "bad schemaVersion",
			mutate: func(d *AliasesDoc) { d.SchemaVersion = 2 },
			want:   "schemaVersion",
		},
		{
			name: "duplicate oldId",
			mutate: func(d *AliasesDoc) {
				d.Aliases[1].OldID = "dup1:mod1"
			},
			want: "duplicate oldId",
		},
		{
			name: "self alias",
			mutate: func(d *AliasesDoc) {
				d.Aliases[0].OldID = "orig:mod1"
				d.Groups[0].Aliases = []string{"dup2:mod1", "orig:mod1"}
			},
			want: "self-alias",
		},
		{
			name: "chained alias",
			mutate: func(d *AliasesDoc) {
				d.Aliases[1].CanonicalID = "dup1:mod1"
			},
			want: "chained alias",
		},
		{
			name: "cycle",
			mutate: func(d *AliasesDoc) {
				d.Aliases[0].OldID = "dup1:mod1"
				d.Aliases[0].CanonicalID = "dup2:mod1"
				d.Aliases[1].OldID = "dup2:mod1"
				d.Aliases[1].CanonicalID = "dup1:mod1"
			},
			want: "cycle",
		},
		{
			name: "target is tombstone",
			mutate: func(d *AliasesDoc) {
				d.Tombstones = []TombstoneEntry{
					{ModuleID: "orig:mod1", Reason: "revoked", RevokedAt: "2026-12-26", NoResurrect: true},
				}
			},
			want: "tombstoned",
		},
		{
			name: "oldId conflicts with tombstone",
			mutate: func(d *AliasesDoc) {
				d.Tombstones = []TombstoneEntry{
					{ModuleID: "dup1:mod1", Reason: "revoked", RevokedAt: "2026-12-26", NoResurrect: true},
				}
			},
			want: "conflicts with tombstone",
		},
		{
			name: "mismatched blobSha",
			mutate: func(d *AliasesDoc) {
				d.Aliases[0].BlobSHA = shaB
			},
			want: "blobSha",
		},
		{
			name: "missing oldId in catalog",
			mutate: func(d *AliasesDoc) {
				d.Aliases[0].OldID = "ghost:missing"
				d.Groups[0].Aliases = []string{"dup2:mod1", "ghost:missing"}
			},
			want: "not found in catalog",
		},
		{
			name: "missing canonicalId in catalog",
			mutate: func(d *AliasesDoc) {
				d.Aliases[0].CanonicalID = "ghost:missing"
			},
			want: "not found in catalog",
		},
		{
			name: "bad count reconciliation",
			mutate: func(d *AliasesDoc) {
				d.Baseline.DisplayModuleCount = 5
				d.Baseline.PostFoldCount = 3
			},
			want: "displayModuleCount",
		},
		{
			name: "postFold reconciliation mismatch",
			mutate: func(d *AliasesDoc) {
				d.Baseline.PostFoldCount = 99
			},
			want: "postFoldCount",
		},
		{
			name: "group and flat alias mismatch",
			mutate: func(d *AliasesDoc) {
				d.Groups[0].Aliases = []string{"dup1:mod1"}
			},
			want: "not referenced by any group",
		},
		{
			name: "invalid status",
			mutate: func(d *AliasesDoc) {
				d.Aliases[0].Status = "deprecated"
			},
			want: "invalid status",
		},
		{
			name: "unsorted group aliases",
			mutate: func(d *AliasesDoc) {
				d.Groups[0].Aliases = []string{"dup2:mod1", "dup1:mod1"}
			},
			want: "sorted and unique",
		},
		{
			name: "tombstone without noResurrect",
			mutate: func(d *AliasesDoc) {
				d.Tombstones = []TombstoneEntry{
					{ModuleID: "other:mod", Reason: "revoked", RevokedAt: "2026-12-26", NoResurrect: false},
				}
			},
			want: "noResurrect",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := cloneAliases(t, base)
			tc.mutate(doc)
			err := ValidateAliases(doc, blobs, 4)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %q", tc.want, err.Error())
			}
		})
	}

	// Verify reconciliation failure specifically when actual blobs match baseline numbers except unique count.
	t.Run("reconciliation display minus folded != unique", func(t *testing.T) {
		doc := cloneAliases(t, base)
		badBlobs := map[string]string{
			"orig:mod1": shaA,
			"dup1:mod1": shaA,
			"dup2:mod1": shaA,
			"other:mod": shaA, // unique blobs is now 1 instead of 2
		}
		doc.Baseline.UniqueBlobCount = 1
		doc.Baseline.PostFoldCount = 2
		err := ValidateAliases(doc, badBlobs, 4)
		if err == nil || !strings.Contains(err.Error(), "count reconciliation failed") {
			t.Fatalf("expected count reconciliation error, got %v", err)
		}
	})
}
