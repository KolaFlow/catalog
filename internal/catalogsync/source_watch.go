package catalogsync

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Persist only the last accepted observation, separately from the semantic
// digest. Some sources intentionally track a non-default branch.
type branchBaseline struct {
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	DefaultBranch string `json:"defaultBranch"`
	Tree          string `json:"tree,omitempty"`
}

type sourceWatch struct {
	baseline        branchBaseline
	observed        string
	observedTreeOID string
	priorSourceHead string
	drift           map[string]any
}

// canShortCircuit reports whether a github-repo source's upstream tree OID is
// unchanged from the last accepted snapshot, enabling zero REST calls.
func (w *sourceWatch) canShortCircuit(cfg SourceConfig) bool {
	if w == nil || cfg.Adapter != "github-repo" {
		return false
	}
	if w.observed == "" || w.observedTreeOID == "" || w.priorSourceHead == "" {
		return false
	}
	if w.baseline.DefaultBranch != "" && w.baseline.DefaultBranch != w.observed {
		return false
	}
	if w.baseline.Repo != cfg.Repo || w.baseline.Branch != cfg.Branch {
		return false
	}
	return w.observedTreeOID == w.priorSourceHead
}

func loadWatches(gh *GitHubClient, sources []SourceConfig, previousHealth string) (map[string]*sourceWatch, error) {
	if previousHealth == "" {
		return nil, nil
	}
	if gh.GraphQLURL == "" {
		return nil, fmt.Errorf("source monitoring requires GitHub GraphQL access")
	}
	raw, err := readJSONRaw(previousHealth)
	if err != nil {
		return nil, err
	}
	var previous struct {
		SchemaVersion int `json:"schemaVersion"`
		Health        map[string]struct {
			Watch      branchBaseline `json:"watch"`
			SourceHead string         `json:"sourceHead"`
		} `json:"sourceHealth"`
	}
	if json.Unmarshal(raw, &previous) != nil || previous.SchemaVersion != 1 || previous.Health == nil {
		return nil, fmt.Errorf("invalid previous source health")
	}
	watches := make(map[string]*sourceWatch)
	var enabled []SourceConfig
	for _, cfg := range sources {
		if cfg.Enabled && cfg.Adapter == "github-repo" {
			enabled = append(enabled, cfg)
		}
	}
	// A missing repository can produce GraphQL errors alongside valid data for
	// the remaining aliases. Fetch defaultBranchRef AND current branch tree OID
	// in the same batched query so unchanged sources skip all REST requests.
	for batch := range slices.Chunk(enabled, 40) {
		var q strings.Builder
		q.WriteString("query {")
		for i, cfg := range batch {
			owner, name, _ := strings.Cut(cfg.Repo, "/")
			qname := "refs/heads/" + cfg.Branch
			fmt.Fprintf(&q, " s%d: repository(owner:%q, name:%q) { defaultBranchRef { name } ref(qualifiedName:%q) { target { ... on Commit { tree { oid } } } } }", i, owner, name, qname)
		}
		q.WriteString(" }")
		response, _ := gh.postGraphQL(q.String(), nil)
		data, _ := response["data"].(map[string]any)
		for i, cfg := range batch {
			repo, _ := data[fmt.Sprintf("s%d", i)].(map[string]any)
			ref, _ := repo["defaultBranchRef"].(map[string]any)
			observed, _ := ref["name"].(string)
			bref, _ := repo["ref"].(map[string]any)
			target, _ := bref["target"].(map[string]any)
			treeObj, _ := target["tree"].(map[string]any)
			treeOID, _ := treeObj["oid"].(string)
			prior := previous.Health[cfg.SourceID]
			base := prior.Watch
			if base.Repo != cfg.Repo || base.Branch != cfg.Branch {
				base = branchBaseline{Repo: cfg.Repo, Branch: cfg.Branch}
				if prior.Watch.Repo == "" && len(cfg.Paths) != 0 {
					// Bootstrap from the last successful tree, not today's list of
					// out-of-scope files. Existing unselected modules are normal.
					base.Tree = prior.SourceHead
				}
			}
			watches[cfg.SourceID] = &sourceWatch{
				baseline:        base,
				observed:        observed,
				observedTreeOID: treeOID,
				priorSourceHead: prior.SourceHead,
			}
		}
	}
	return watches, nil
}

func (w *sourceWatch) checkBranch() error {
	if w == nil {
		return nil
	}
	if w.observed == "" || len(w.observed) > 255 {
		return fmt.Errorf("default branch unavailable")
	}
	// Record the first valid branch observation even when a path check or
	// blob fetch later falls back. The approved tree advances only on success.
	if w.baseline.DefaultBranch == "" {
		w.baseline.DefaultBranch = w.observed
	}
	if expected := w.baseline.DefaultBranch; expected != w.observed {
		w.drift = map[string]any{"kind": "default-branch", "expected": expected, "observed": w.observed}
		return fmt.Errorf("upstream default branch changed")
	}
	return nil
}

func (w *sourceWatch) attach(health map[string]any, cfg SourceConfig) {
	if w == nil {
		return
	}
	if health["status"] == "ok" {
		if len(cfg.Paths) > 0 {
			w.baseline.Tree, _ = health["sourceHead"].(string)
		} else {
			w.baseline.Tree = ""
		}
	}
	health["watch"] = w.baseline
	if w.drift != nil {
		health["drift"] = w.drift
	}
}

// Only report new module paths outside the approved scope. A policy exclusion
// is intentional. Never request a blob or infer a replacement URL for a hit.
func (w *sourceWatch) checkPaths(gh *GitHubClient, cfg SourceConfig, current string, tree []any) error {
	if w == nil || len(cfg.Paths) == 0 || w.baseline.Tree == "" || w.baseline.Tree == current {
		return nil
	}
	outside := make(map[string]bool)
	for _, raw := range tree {
		item, _ := raw.(map[string]any)
		path, _ := item["path"].(string)
		if item["type"] == "blob" && pathAllowed(path, nil, cfg.Exclude) && !pathAllowed(path, cfg.Paths, nil) {
			outside[path] = true
		}
	}
	if len(outside) == 0 {
		return nil
	}
	previous, err := gh.getTree(cfg.Repo, w.baseline.Tree)
	if err != nil {
		return fmt.Errorf("previous source tree unavailable")
	}
	old, ok := previous["tree"].([]any)
	if !ok || previous["sha"] != w.baseline.Tree {
		return fmt.Errorf("invalid previous source tree")
	}
	for _, raw := range old {
		item, _ := raw.(map[string]any)
		if item["type"] == "blob" {
			path, _ := item["path"].(string)
			delete(outside, path)
		}
	}
	if len(outside) == 0 {
		return nil
	}
	paths := make([]string, 0, len(outside))
	for p := range outside {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	encoded, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	digest := sha256Hex(encoded)
	sample := paths[:min(3, len(paths))]
	for i, p := range sample {
		runes := []rune(p)
		sample[i] = string(runes[:min(160, len(runes))])
	}
	w.drift = map[string]any{"kind": "outside-paths", "count": len(paths), "paths": sample, "digest": digest}
	return fmt.Errorf("new modules outside approved paths")
}

// loadPreviousShards has already checked the digest and exact field order.
func canReuseShards(cfg SourceConfig, raws [][]byte) bool {
	prefix := "https://raw.githubusercontent.com/" + cfg.Repo + "/" + url.PathEscape(cfg.Branch) + "/"
	col := slices.Index(ShardFields, "rawUrl")
	for _, raw := range raws {
		var shard struct {
			Rows [][]any `json:"rows"`
		}
		if json.Unmarshal(raw, &shard) != nil {
			return false
		}
		for _, row := range shard.Rows {
			if len(row) != len(ShardFields) {
				return false
			}
			location, _ := row[col].(string)
			suffix, ok := strings.CutPrefix(location, prefix)
			path, err := url.PathUnescape(suffix)
			if !ok || err != nil || !pathAllowed(path, cfg.Paths, cfg.Exclude) {
				return false
			}
		}
	}
	return true
}
