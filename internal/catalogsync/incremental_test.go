package catalogsync

import (
	"testing"
)

func TestSourceWatchCanShortCircuit(t *testing.T) {
	cfg := SourceConfig{
		SourceID: "alpha",
		Adapter:  "github-repo",
		Repo:     "owner/repo",
		Branch:   "main",
	}

	// Matching repo, branch, defaultBranch, and tree OID -> short-circuit!
	w := &sourceWatch{
		baseline:        branchBaseline{Repo: "owner/repo", Branch: "main", DefaultBranch: "main"},
		observed:        "main",
		observedTreeOID: "aaa111",
		priorSourceHead: "aaa111",
	}
	if !w.canShortCircuit(cfg) {
		t.Fatalf("expected short-circuit when tree OID matches priorSourceHead")
	}

	// Different tree OID -> must fetch.
	wChanged := *w
	wChanged.observedTreeOID = "bbb222"
	if wChanged.canShortCircuit(cfg) {
		t.Fatalf("expected no short-circuit when tree OID changed")
	}

	// Default branch changed -> must not short-circuit.
	wBranch := *w
	wBranch.observed = "master"
	if wBranch.canShortCircuit(cfg) {
		t.Fatalf("expected no short-circuit when default branch changed")
	}

	// Release adapter -> handled separately, not by tree OID.
	cfgRel := cfg
	cfgRel.Adapter = AdapterGitHubRelease
	if w.canShortCircuit(cfgRel) {
		t.Fatalf("expected no short-circuit for github-release adapter")
	}
}
