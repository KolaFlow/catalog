// Package contract generates and validates the public direct-read catalog
// contract files introduced by KolaFlow/catalog#41 (B1).
//
// It is a 100% byte-for-byte compatible Go replacement for
// scripts/build_public_contract.py with zero third-party dependencies.
package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/KolaFlow/catalog/internal/catalogsync"
)

const (
	MaxJSONBytes        = 4 << 20
	MaxShardBytes       = 512 * 1024
	MaxAliasDepth       = 8
	NoneLicensePolicy   = "2026-12-23 维护者确认产品内可预览、复制与导入。原作者许可仍以原文或单独授权为准。"
)

var (
	sourceIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	moduleIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}:[a-zA-Z0-9._-]{1,128}$`)
	repoRe         = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	shardFileRe    = regexp.MustCompile(`^catalog-[a-z0-9-]+\.json$`)
	sha256Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	blobSHARe      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	unsafeURLRe    = regexp.MustCompile(`[\s\x00-\x1f\x7f]`)
	badPctSyntaxRe = regexp.MustCompile(`%(?:[^0-9A-Fa-f]|.[0-9A-Fa-f]?$)`)
	badPctTokenRe  = regexp.MustCompile(`(?i)%(?:2f|5c|00|0a|0d)`)
	traversalRe    = regexp.MustCompile(`(?:^|/)\.\.(?:/|$)`)
	unsafeIconRe   = regexp.MustCompile(`[\s\x00-\x1f\x7f\\<>\"'` + "`" + `?#]`)

	reservedSourceIDs = map[string]bool{"kolaflow": true, "community": true}
	sourceTypes       = map[string]bool{"official": true, "third_party": true, "community": true}
	adapterTypes      = map[string]bool{
		"content-snapshot": true,
		"official-catalog": true,
		"github-repo":      true,
		"github-release":   true,
		"community-queue":  true,
	}
	publicAdapters = map[string]bool{"github-repo": true, "github-release": true}
	trustedIconHosts = map[string]bool{
		"raw.githubusercontent.com": true,
		"is1-ssl.mzstatic.com":      true,
		"avatars.githubusercontent.com": true,
		"cdn.jsdelivr.net":          true,
		"fastly.jsdelivr.net":       true,
		"gcore.jsdelivr.net":        true,
	}
	iconTones = map[string]bool{"teal": true, "blue": true, "green": true, "amber": true, "plum": true}

	contractFiles = []string{
		"authorization.json",
		"aliases.json",
		"legacy-id-aliases.json",
		"source-contract.json",
		"provenance.json",
		"catalog-bundle.json",
		"catalog-meta-bundle.json",
	}
	indexRequiredKeys = []string{
		"schemaVersion", "snapshotVersion", "generatedAt", "taxonomyVersion",
		"taxonomySha256", "inputs", "categories", "sourceTypes", "shards", "summary",
	}
)

// Summary reports key metrics produced by ComputeContract.
type Summary struct {
	SnapshotVersion string   `json:"snapshotVersion"`
	Modules         int      `json:"modules"`
	Sources         int      `json:"sources"`
	AuthorizedIDs   int      `json:"authorizedIds"`
	HeldModuleIDs   int      `json:"heldModuleIds"`
	RevokedModuleIDs int     `json:"revokedModuleIds"`
	ModuleAliases   int      `json:"moduleAliases"`
	LegacyAliases   int      `json:"legacyAliases"`
	MetaFiles       []string `json:"metaFiles"`
	BundleBytes     int      `json:"bundleBytes"`
	MetaBundleBytes int      `json:"metaBundleBytes"`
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

func strictLoads(data []byte, maxBytes int) (any, error) {
	if len(data) > maxBytes {
		return nil, errors.New("JSON document too large")
	}
	if !utf8.Valid(data) {
		return nil, errors.New("invalid UTF-8")
	}
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		return nil, errors.New("BOM rejected")
	}
	if bytes.ContainsRune(data, '\r') {
		return nil, errors.New("CRLF rejected; LF required")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	val, err := parseStrictValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing JSON data")
	}
	return val, nil
}

func parseStrictValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			out := make(map[string]any)
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, errors.New("object key must be string")
				}
				if _, dup := out[k]; dup {
					return nil, errors.New("duplicate JSON key: " + k)
				}
				v, err := parseStrictValue(dec)
				if err != nil {
					return nil, err
				}
				out[k] = v
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return out, nil
		case '[':
			out := make([]any, 0)
			for dec.More() {
				v, err := parseStrictValue(dec)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return out, nil
		}
	case json.Number:
		if f, err := t.Float64(); err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return nil, errors.New("invalid JSON constant")
		}
		return t, nil
	case string:
		for _, r := range t {
			if r >= 0xd800 && r <= 0xdfff {
				return nil, errors.New("invalid Unicode surrogate in string")
			}
		}
		return t, nil
	}
	return tok, nil
}

func readRegularFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("missing or symlinked file: %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}

func asInt(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil {
		return 0, false
	}
	return int(i), true
}

func isSafeHTTPSURL(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "https" || u.Host == "" {
		return false
	}
	if u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Port() != "" {
		return false
	}
	return true
}

// IsValidReleaseURL checks whether rawURL is a safe github-release download URL.
func IsValidReleaseURL(rawURL, repo string) bool {
	if rawURL == "" || unsafeURLRe.MatchString(rawURL) {
		return false
	}
	if strings.ContainsAny(rawURL, "?#\\") || !strings.HasPrefix(rawURL, "https://github.com/") {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return false
	}
	escapedPath := u.EscapedPath()
	if badPctSyntaxRe.MatchString(escapedPath) || badPctTokenRe.MatchString(escapedPath) {
		return false
	}
	prefix := "/" + repo + "/releases/latest/download/"
	if !strings.HasPrefix(escapedPath, prefix) {
		return false
	}
	asset := escapedPath[len(prefix):]
	if asset == "" || strings.ContainsAny(asset, "/\\") {
		return false
	}
	unqPath, err := url.PathUnescape(escapedPath)
	if err != nil {
		return false
	}
	unqAsset, err := url.PathUnescape(asset)
	if err != nil {
		return false
	}
	if unsafeURLRe.MatchString(unqPath) || unsafeURLRe.MatchString(unqAsset) || strings.ContainsRune(unqPath, '\\') {
		return false
	}
	for _, seg := range strings.Split(unqPath, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	if strings.ContainsAny(unqAsset, "/\\") || unqAsset == "." || unqAsset == ".." {
		return false
	}
	return strings.HasSuffix(strings.ToLower(unqAsset), ".sgmodule") && len(unqAsset) > len(".sgmodule")
}

// ValidOriginURL verifies rawURL matches the allowed origin for source.
func ValidOriginURL(rawURL string, source map[string]any) bool {
	adapter, _ := source["adapter"].(string)
	repo, _ := source["repo"].(string)
	branch, _ := source["branch"].(string)
	if adapter == "github-release" {
		return IsValidReleaseURL(rawURL, repo)
	}
	if adapter != "github-repo" {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme != "https" || u.Host != "raw.githubusercontent.com" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return false
	}
	if unsafeURLRe.MatchString(rawURL) {
		return false
	}
	escapedPath := u.EscapedPath()
	if !strings.HasPrefix(escapedPath, "/"+repo+"/"+branch+"/") {
		return false
	}
	unqPath, err := url.PathUnescape(escapedPath)
	if err != nil {
		return false
	}
	for _, seg := range strings.Split(unqPath, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func validatePublicRegistry(doc map[string]any) error {
	if len(doc) != 2 {
		return errors.New("sources config must have schemaVersion and sources")
	}
	sv, ok := asInt(doc["schemaVersion"])
	if !ok || sv != 1 {
		return errors.New("sources schemaVersion must be 1")
	}
	sources, ok := doc["sources"].([]any)
	if !ok {
		return errors.New("sources must be a list")
	}
	seen := make(map[string]bool, len(sources))
	for _, item := range sources {
		entry, ok := item.(map[string]any)
		if !ok {
			return errors.New("source entry must be an object")
		}
		for _, k := range []string{"sourceId", "sourceType", "adapter", "name", "enabled"} {
			if _, exists := entry[k]; !exists {
				return errors.New("source entry missing required field: " + k)
			}
		}
		sid, ok := entry["sourceId"].(string)
		if !ok || !sourceIDRe.MatchString(sid) {
			return fmt.Errorf("invalid sourceId: %q", sid)
		}
		if seen[sid] {
			return errors.New("duplicate sourceId: " + sid)
		}
		seen[sid] = true
		st, _ := entry["sourceType"].(string)
		if !sourceTypes[st] || st != "third_party" || reservedSourceIDs[sid] {
			return errors.New("public registry cannot contain internal source: " + sid)
		}
		ad, _ := entry["adapter"].(string)
		if !adapterTypes[ad] || !publicAdapters[ad] {
			return errors.New("public registry adapter must be public github adapter: " + sid)
		}
		if _, ok := entry["enabled"].(bool); !ok {
			return errors.New("enabled must be boolean for " + sid)
		}
		repo, ok := entry["repo"].(string)
		if !ok || !repoRe.MatchString(repo) {
			return errors.New("source requires valid owner/repo: " + sid)
		}
		if ad == "github-repo" {
			br, ok := entry["branch"].(string)
			if !ok || strings.TrimSpace(br) == "" {
				return errors.New("github-repo source requires explicit branch: " + sid)
			}
		}
	}
	return nil
}

func validateLegacyAliases(doc map[string]any) (map[string]string, error) {
	if len(doc) != 2 {
		return nil, errors.New("legacy aliases must have schemaVersion and aliases")
	}
	sv, ok := asInt(doc["schemaVersion"])
	if !ok || sv != 1 {
		return nil, errors.New("legacy aliases schemaVersion must be 1")
	}
	rawAliases, ok := doc["aliases"].(map[string]any)
	if !ok {
		return nil, errors.New("aliases must be an object")
	}
	out := make(map[string]string, len(rawAliases))
	for oldID, v := range rawAliases {
		newID, ok := v.(string)
		if !ok || !moduleIDRe.MatchString(oldID) || !moduleIDRe.MatchString(newID) {
			return nil, errors.New("invalid legacy alias entry")
		}
		if oldID == newID {
			return nil, errors.New("self-referencing legacy alias: " + oldID)
		}
		out[oldID] = newID
	}
	return out, nil
}

func validIconURL(raw string) bool {
	if raw == "" || len(raw) > 512 || raw != strings.TrimSpace(raw) {
		return false
	}
	if unsafeIconRe.MatchString(raw) || traversalRe.MatchString(raw) || !strings.HasPrefix(raw, "https://") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	return trustedIconHosts[u.Hostname()] && u.Path != "" && u.Path != "/"
}

func validateModuleIcons(doc map[string]any) error {
	sv, ok := asInt(doc["schemaVersion"])
	icons, ok2 := doc["icons"].(map[string]any)
	if !ok || sv != 1 || !ok2 {
		return errors.New("invalid module-icons contract")
	}
	for modID, raw := range icons {
		entry, ok := raw.(map[string]any)
		if modID == "" || !ok {
			return errors.New("invalid module-icons contract")
		}
		if u, exists := entry["u"]; exists && u != nil && u != "" {
			us, ok := u.(string)
			if !ok || !validIconURL(us) {
				return errors.New("invalid module-icons url")
			}
		}
		if ic, exists := entry["i"]; exists {
			is, ok := ic.(string)
			if !ok || is == "" {
				return errors.New("invalid module-icons icon")
			}
		}
		if t, exists := entry["t"]; exists {
			ts, ok := t.(string)
			if !ok || !iconTones[ts] {
				return errors.New("invalid module-icons tone")
			}
		}
	}
	return nil
}

func verifySnapshot(root string) (map[string]any, map[string]map[string]any, error) {
	idxRaw, err := readRegularFile(filepath.Join(root, "catalog-index.json"))
	if err != nil {
		return nil, nil, errors.New("missing catalog-index.json")
	}
	val, err := strictLoads(idxRaw, MaxJSONBytes)
	if err != nil {
		return nil, nil, err
	}
	idx, ok := val.(map[string]any)
	if !ok || len(idx) != len(indexRequiredKeys) {
		return nil, nil, errors.New("catalog-index.json keys mismatch")
	}
	for _, k := range indexRequiredKeys {
		if _, exists := idx[k]; !exists {
			return nil, nil, errors.New("catalog-index.json keys mismatch")
		}
	}
	if sv, ok := asInt(idx["schemaVersion"]); !ok || sv != 1 {
		return nil, nil, errors.New("invalid catalog-index schemaVersion")
	}
	if taxSHA, ok := idx["taxonomySha256"].(string); !ok || !sha256Re.MatchString(taxSHA) {
		return nil, nil, errors.New("invalid taxonomySha256")
	}
	if snap, ok := idx["snapshotVersion"].(string); !ok || snap == "" {
		return nil, nil, errors.New("invalid snapshotVersion")
	}
	shards, ok := idx["shards"].([]any)
	summary, ok2 := idx["summary"].(map[string]any)
	if !ok || !ok2 {
		return nil, nil, errors.New("invalid index shards/summary")
	}

	expectedFiles := make(map[string]bool, len(shards))
	shardDocs := make(map[string]map[string]any, len(shards))
	seenIDs := make(map[string]bool)
	seenSources := make(map[string]bool)
	total := 0
	for _, rawEntry := range shards {
		entry, ok := rawEntry.(map[string]any)
		if !ok {
			return nil, nil, errors.New("shard entry must be an object")
		}
		fname, ok := entry["file"].(string)
		if !ok || !shardFileRe.MatchString(fname) {
			return nil, nil, errors.New("invalid shard filename")
		}
		if expectedFiles[fname] {
			return nil, nil, errors.New("duplicate shard file in index: " + fname)
		}
		expectedFiles[fname] = true
		sid, ok := entry["sourceId"].(string)
		if !ok || !sourceIDRe.MatchString(sid) || reservedSourceIDs[sid] || entry["sourceType"] != "third_party" {
			return nil, nil, errors.New("public snapshot shard must be third_party: " + sid)
		}
		seenSources[sid] = true
		raw, err := readRegularFile(filepath.Join(root, fname))
		if err != nil {
			return nil, nil, errors.New("missing or symlinked shard: " + fname)
		}
		if len(raw) > MaxShardBytes {
			return nil, nil, errors.New("shard exceeds 512 KiB: " + fname)
		}
		wantBytes, ok := asInt(entry["bytes"])
		if !ok || len(raw) != wantBytes {
			return nil, nil, errors.New("shard byte size mismatch: " + fname)
		}
		if wantSHA, ok := entry["sha256"].(string); !ok || sha256Hex(raw) != wantSHA {
			return nil, nil, errors.New("shard sha256 mismatch: " + fname)
		}
		sv, err := strictLoads(raw, MaxShardBytes)
		if err != nil {
			return nil, nil, err
		}
		shard, ok := sv.(map[string]any)
		if !ok {
			return nil, nil, errors.New("invalid shard schema: " + fname)
		}
		if v, ok := asInt(shard["v"]); !ok || v != 1 || shard["sourceId"] != sid {
			return nil, nil, errors.New("invalid shard schema: " + fname)
		}
		rawFields, ok := shard["fields"].([]any)
		if !ok || len(rawFields) != len(catalogsync.ShardFields) {
			return nil, nil, errors.New("invalid shard schema: " + fname)
		}
		for i, rf := range rawFields {
			if fs, ok := rf.(string); !ok || fs != catalogsync.ShardFields[i] {
				return nil, nil, errors.New("invalid shard schema: " + fname)
			}
		}
		rows, ok := shard["rows"].([]any)
		wantCount, ok2 := asInt(entry["count"])
		if !ok || !ok2 || len(rows) != wantCount {
			return nil, nil, errors.New("shard count mismatch: " + fname)
		}
		for _, rr := range rows {
			row, ok := rr.([]any)
			if !ok || len(row) != len(catalogsync.ShardFields) {
				return nil, nil, errors.New("malformed shard row in " + fname)
			}
			mid, _ := row[0].(string)
			rSid, _ := row[1].(string)
			rType, _ := row[3].(string)
			rRawURL, _ := row[14].(string)
			rStatus, _ := row[25].(string)
			rReview, _ := row[26].(string)
			if !moduleIDRe.MatchString(mid) {
				return nil, nil, errors.New("invalid module id")
			}
			if seenIDs[mid] {
				return nil, nil, errors.New("duplicate module id across shards: " + mid)
			}
			seenIDs[mid] = true
			if rReview != "approved" || rStatus == "removed" {
				return nil, nil, errors.New("unapproved or removed module: " + mid)
			}
			if !isSafeHTTPSURL(rRawURL) {
				return nil, nil, errors.New("unsafe rawUrl in module: " + mid)
			}
			if rSid != sid || rType != "third_party" || !strings.HasPrefix(mid, sid+":") {
				return nil, nil, errors.New("catalog identity mismatch: " + mid)
			}
		}
		shardDocs[fname] = shard
		total += len(rows)
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, err
	}
	actualFiles := make(map[string]bool)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "catalog-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		if name == "catalog-index.json" || name == "catalog-audit.json" || name == "catalog-bundle.json" || name == "catalog-meta-bundle.json" {
			continue
		}
		if fi, err := os.Stat(filepath.Join(root, name)); err == nil && fi.Mode().IsRegular() {
			actualFiles[name] = true
		}
	}
	if len(actualFiles) != len(expectedFiles) {
		return nil, nil, errors.New("unexpected shard files")
	}
	for f := range actualFiles {
		if !expectedFiles[f] {
			return nil, nil, errors.New("unexpected shard file: " + f)
		}
	}
	if tm, ok := asInt(summary["totalModules"]); !ok || tm != total {
		return nil, nil, errors.New("summary.totalModules mismatch")
	}
	if ts, ok := asInt(summary["totalSources"]); !ok || ts != len(seenSources) {
		return nil, nil, errors.New("summary.totalSources mismatch")
	}
	return idx, shardDocs, nil
}

func validPolicyID(mid string) bool {
	if !moduleIDRe.MatchString(mid) {
		return false
	}
	sid, _, ok := strings.Cut(mid, ":")
	return ok && sourceIDRe.MatchString(sid)
}

func effectiveProvenanceStatus(prov map[string]any, sourceID, moduleID string) string {
	if prov == nil {
		return "unknown"
	}
	if ovs, ok := prov["moduleOverrides"].(map[string]any); ok {
		if ov, ok := ovs[moduleID].(map[string]any); ok {
			if st, ok := ov["provenanceStatus"].(string); ok && strings.TrimSpace(st) != "" {
				return strings.TrimSpace(st)
			}
		}
	}
	if srcs, ok := prov["sources"].(map[string]any); ok {
		if src, ok := srcs[sourceID].(map[string]any); ok {
			if st, ok := src["provenanceStatus"].(string); ok && strings.TrimSpace(st) != "" {
				return strings.TrimSpace(st)
			}
		}
	}
	return "unknown"
}

func compactProvenance(prov map[string]any) map[string]any {
	if prov == nil {
		return nil
	}
	sources := make(map[string]any)
	if srcs, ok := prov["sources"].(map[string]any); ok {
		for k, v := range srcs {
			if m, ok := v.(map[string]any); ok {
				if st, ok := m["provenanceStatus"].(string); ok && strings.TrimSpace(st) != "" {
					sources[k] = map[string]any{"provenanceStatus": strings.TrimSpace(st)}
				}
			}
		}
	}
	overrides := make(map[string]any)
	if ovs, ok := prov["moduleOverrides"].(map[string]any); ok {
		for k, v := range ovs {
			if m, ok := v.(map[string]any); ok {
				if st, ok := m["provenanceStatus"].(string); ok && strings.TrimSpace(st) != "" {
					overrides[k] = map[string]any{"provenanceStatus": strings.TrimSpace(st)}
				}
			}
		}
	}
	return map[string]any{
		"schemaVersion":   1,
		"sources":         sources,
		"moduleOverrides": overrides,
	}
}

func parseAliasPolicy(raw []byte) (map[string]any, map[string]bool, error) {
	if raw == nil {
		return map[string]any{"schemaVersion": 1, "aliases": map[string]any{}}, map[string]bool{}, nil
	}
	val, err := strictLoads(raw, MaxJSONBytes)
	if err != nil {
		return nil, nil, err
	}
	doc, ok := val.(map[string]any)
	if !ok {
		return nil, nil, errors.New("invalid aliases contract")
	}
	if sv, ok := asInt(doc["schemaVersion"]); !ok || sv != 1 {
		return nil, nil, errors.New("invalid aliases contract")
	}
	tombstones := make(map[string]bool)
	if rawTombs, exists := doc["tombstones"]; exists {
		tombs, ok := rawTombs.([]any)
		if !ok {
			return nil, nil, errors.New("invalid tombstones")
		}
		for _, item := range tombs {
			var mid string
			switch t := item.(type) {
			case map[string]any:
				if nr, ok := t["noResurrect"]; ok && nr != true {
					return nil, nil, errors.New("invalid tombstone noResurrect")
				}
				mid, _ = t["moduleId"].(string)
			case string:
				mid = t
			}
			if !validPolicyID(mid) {
				return nil, nil, errors.New("invalid tombstone ID")
			}
			if strings.HasPrefix(mid, "kolaflow:") || strings.HasPrefix(mid, "community:") {
				return nil, nil, errors.New("reserved tombstone ID")
			}
			tombstones[mid] = true
		}
	}
	if _, exists := doc["aliases"]; !exists {
		return nil, nil, errors.New("invalid aliases contract")
	}
	return doc, tombstones, nil
}

func resolveModuleAliases(doc map[string]any, tombstones, heldIDs map[string]bool, authorizedIDs map[string]string, blobs map[string]any) (map[string]string, error) {
	getBlob := func(mid string) string {
		sid, _, ok := strings.Cut(mid, ":")
		if !ok {
			return ""
		}
		src, ok := blobs[sid].(map[string]any)
		if !ok {
			return ""
		}
		v, _ := src[mid].(string)
		if blobSHARe.MatchString(v) {
			return v
		}
		return ""
	}

	rawEdges := make(map[string]string)
	switch ra := doc["aliases"].(type) {
	case []any:
		for _, item := range ra {
			entry, ok := item.(map[string]any)
			if !ok || entry["status"] != "active" {
				continue
			}
			oldID, _ := entry["oldId"].(string)
			newID, _ := entry["canonicalId"].(string)
			if !validPolicyID(oldID) || !validPolicyID(newID) {
				continue
			}
			if oldID == newID || tombstones[oldID] || tombstones[newID] {
				continue
			}
			if prev, exists := rawEdges[oldID]; exists && prev != newID {
				return nil, errors.New("conflicting active alias edges for " + oldID)
			}
			rawEdges[oldID] = newID
		}
	case map[string]any:
		for oldID, v := range ra {
			newID, _ := v.(string)
			if !validPolicyID(oldID) || !validPolicyID(newID) {
				continue
			}
			if oldID == newID || tombstones[oldID] || tombstones[newID] {
				continue
			}
			rawEdges[oldID] = newID
		}
	default:
		return nil, errors.New("invalid aliases contract")
	}

	oldIDs := make([]string, 0, len(rawEdges))
	for k := range rawEdges {
		oldIDs = append(oldIDs, k)
	}
	sort.Strings(oldIDs)

	resolved := make(map[string]string)
	for _, oldID := range oldIDs {
		if strings.HasPrefix(oldID, "kolaflow:") || strings.HasPrefix(oldID, "community:") || strings.HasPrefix(oldID, "zhiaon:") {
			continue
		}
		visited := map[string]bool{oldID: true}
		cur := oldID
		steps := 0
		valid := true
		for {
			nxt, hasNext := rawEdges[cur]
			if !hasNext {
				break
			}
			if steps >= MaxAliasDepth {
				valid = false
				break
			}
			if visited[nxt] || tombstones[nxt] || heldIDs[cur] ||
				strings.HasPrefix(nxt, "kolaflow:") || strings.HasPrefix(nxt, "community:") || strings.HasPrefix(nxt, "zhiaon:") {
				valid = false
				break
			}
			visited[nxt] = true
			cur = nxt
			steps++
		}
		if valid && cur != oldID && !tombstones[cur] {
			if _, ok := authorizedIDs[cur]; ok {
				if _, isAuthOld := authorizedIDs[oldID]; isAuthOld {
					fp := getBlob(oldID)
					if fp == "" || fp != getBlob(cur) {
						continue
					}
				}
				resolved[oldID] = cur
			}
		}
	}
	return resolved, nil
}

func withPolicyNote(entry map[string]any) map[string]any {
	out := make(map[string]any, len(entry)+1)
	for k, v := range entry {
		out[k] = v
	}
	enabled, _ := out["enabled"].(bool)
	if out["license"] == "NONE" && enabled {
		note, _ := out["notes"].(string)
		note = strings.TrimSpace(note)
		if !strings.Contains(note, NoneLicensePolicy) {
			if note != "" {
				out["notes"] = note + "；" + NoneLicensePolicy
			} else {
				out["notes"] = NoneLicensePolicy
			}
		}
	}
	return out
}

// Compute computes all public contract artifact bytes and summary metrics,
// reusing parsed shard documents from verifySnapshot to avoid double I/O and parsing.
func Compute(outDir, registryDir string) (map[string][]byte, Summary, error) {
	idx, shardDocs, err := verifySnapshot(outDir)
	if err != nil {
		return nil, Summary{}, err
	}
	sourcesRaw, err := os.ReadFile(filepath.Join(registryDir, "sources.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	sv, err := strictLoads(sourcesRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	sourcesDoc, ok := sv.(map[string]any)
	if !ok {
		return nil, Summary{}, errors.New("sources.json must be object")
	}
	if err := validatePublicRegistry(sourcesDoc); err != nil {
		return nil, Summary{}, err
	}
	sourcesList := sourcesDoc["sources"].([]any)
	registryByID := make(map[string]map[string]any, len(sourcesList))
	enabled := make(map[string]bool)
	for _, s := range sourcesList {
		m := s.(map[string]any)
		sid := m["sourceId"].(string)
		registryByID[sid] = m
		if m["enabled"].(bool) {
			enabled[sid] = true
		}
	}

	auditRaw, err := os.ReadFile(filepath.Join(outDir, "catalog-audit.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	av, err := strictLoads(auditRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	auditDoc, _ := av.(map[string]any)
	healthMap, ok := auditDoc["sourceHealth"].(map[string]any)
	if !ok {
		return nil, Summary{}, errors.New("invalid sourceHealth")
	}
	shards := idx["shards"].([]any)
	published := make(map[string]bool, len(shards))
	for _, s := range shards {
		published[s.(map[string]any)["sourceId"].(string)] = true
	}
	for sid := range published {
		if !enabled[sid] {
			return nil, Summary{}, errors.New("snapshot includes disabled or unregistered source")
		}
	}
	missing := make(map[string]bool)
	for sid := range enabled {
		if !published[sid] {
			sh, _ := healthMap[sid].(map[string]any)
			if sh == nil || sh["status"] != "isolated" {
				return nil, Summary{}, errors.New("missing healthy source: " + sid)
			}
			missing[sid] = true
		}
	}

	effective := make(map[string]map[string]any)
	for _, s := range sourcesList {
		m := s.(map[string]any)
		sid := m["sourceId"].(string)
		if !missing[sid] {
			effective[sid] = withPolicyNote(m)
		}
	}
	effIDs := make([]string, 0, len(effective))
	for sid := range effective {
		effIDs = append(effIDs, sid)
	}
	sort.Strings(effIDs)
	contractSources := make([]any, 0, len(effIDs))
	for _, sid := range effIDs {
		contractSources = append(contractSources, effective[sid])
	}
	contractDoc := map[string]any{"schemaVersion": 1, "sources": contractSources}

	blobsRaw, err := os.ReadFile(filepath.Join(outDir, "module-blobs.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	bv, err := strictLoads(blobsRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	blobs, ok := bv.(map[string]any)
	if !ok {
		return nil, Summary{}, errors.New("invalid module-blobs")
	}

	var provDoc map[string]any
	provPath := filepath.Join(registryDir, "provenance.json")
	if provRaw, err := os.ReadFile(provPath); err == nil {
		pv, err := strictLoads(provRaw, MaxJSONBytes)
		if err != nil {
			return nil, Summary{}, err
		}
		pm, ok := pv.(map[string]any)
		if !ok {
			return nil, Summary{}, errors.New("invalid provenance contract")
		}
		if psv, ok := asInt(pm["schemaVersion"]); !ok || psv != 1 {
			return nil, Summary{}, errors.New("invalid provenance contract")
		}
		if srcs, ok := pm["sources"].(map[string]any); ok {
			for sid := range srcs {
				if _, exists := registryByID[sid]; !exists {
					return nil, Summary{}, errors.New("provenance references unregistered source: " + sid)
				}
			}
		}
		if ovs, ok := pm["moduleOverrides"].(map[string]any); ok {
			for mid := range ovs {
				sid, _, _ := strings.Cut(mid, ":")
				if !validPolicyID(mid) || registryByID[sid] == nil {
					return nil, Summary{}, errors.New("provenance override references non-public module: " + mid)
				}
			}
		}
		provDoc = pm
	}

	var aliasesRaw []byte
	if b, err := os.ReadFile(filepath.Join(registryDir, "aliases.json")); err == nil {
		aliasesRaw = b
	}
	aliasDoc, revoked, err := parseAliasPolicy(aliasesRaw)
	if err != nil {
		return nil, Summary{}, err
	}

	ids := make(map[string]string)
	heldIDs := make(map[string]bool)
	externalIDs := make(map[string]bool)
	for _, s := range shards {
		sm := s.(map[string]any)
		fname := sm["file"].(string)
		sid := sm["sourceId"].(string)
		sd := shardDocs[fname]
		source := registryByID[sid]
		for _, rr := range sd["rows"].([]any) {
			row := rr.([]any)
			mid := row[0].(string)
			rSid := row[1].(string)
			rType := row[3].(string)
			rRawURL := row[14].(string)
			rStatus := row[25].(string)
			rReview := row[26].(string)
			if !ValidOriginURL(rRawURL, source) {
				return nil, Summary{}, errors.New("unapproved external origin for " + mid)
			}
			externalIDs[mid] = true
			if rType == "official" || rReview != "approved" || rStatus == "removed" || revoked[mid] {
				continue
			}
			if effectiveProvenanceStatus(provDoc, rSid, mid) == "converted-hold" {
				heldIDs[mid] = true
			} else {
				ids[mid] = rRawURL
			}
		}
	}

	moduleAliases, err := resolveModuleAliases(aliasDoc, revoked, heldIDs, ids, blobs)
	if err != nil {
		return nil, Summary{}, err
	}
	for oldID := range moduleAliases {
		delete(ids, oldID)
	}

	legacyRaw, err := readRegularFile(filepath.Join(registryDir, "legacy-id-aliases.json"))
	if err != nil {
		return nil, Summary{}, errors.New("missing catalog/legacy-id-aliases.json")
	}
	lv, err := strictLoads(legacyRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	legacyDoc, ok := lv.(map[string]any)
	if !ok {
		return nil, Summary{}, errors.New("invalid legacy-id-aliases.json")
	}
	legacyIn, err := validateLegacyAliases(legacyDoc)
	if err != nil {
		return nil, Summary{}, err
	}
	legacyOut := make(map[string]string)
	for oldID, target := range legacyIn {
		if !strings.HasPrefix(oldID, "zhiaon:") {
			return nil, Summary{}, errors.New("legacy alias key must use zhiaon namespace")
		}
		if revoked[oldID] {
			continue
		}
		if folded, ok := moduleAliases[target]; ok {
			target = folded
		}
		if _, ok := ids[target]; ok {
			legacyOut[oldID] = target
		}
	}
	legacyOutDoc := map[string]any{"schemaVersion": 1, "aliases": legacyOut}

	policy := map[string]any{"ids": ids}
	if len(heldIDs) > 0 {
		h := make([]string, 0, len(heldIDs))
		for k := range heldIDs {
			h = append(h, k)
		}
		sort.Strings(h)
		policy["heldModuleIds"] = h
	}
	if len(revoked) > 0 {
		r := make([]string, 0, len(revoked))
		for k := range revoked {
			r = append(r, k)
		}
		sort.Strings(r)
		policy["revokedModuleIds"] = r
	}
	aliasesDoc := map[string]any{"schemaVersion": 1, "aliases": moduleAliases}
	compactProv := compactProvenance(provDoc)

	bundleShards := make([]any, 0, len(shards))
	for _, s := range shards {
		sm := s.(map[string]any)
		cnt, _ := asInt(sm["count"])
		if sm["sourceType"] == "official" || cnt == 0 {
			continue
		}
		sd := shardDocs[sm["file"].(string)]
		entry := map[string]any{
			"sourceId": sd["sourceId"],
			"fields":   sd["fields"],
			"rows":     sd["rows"],
		}
		if part, exists := sm["part"]; exists && part != nil {
			entry["part"] = part
		}
		bundleShards = append(bundleShards, entry)
	}
	bundleDoc := map[string]any{
		"v":               1,
		"snapshotVersion": idx["snapshotVersion"],
		"shards":          bundleShards,
	}

	statusRaw, err := os.ReadFile(filepath.Join(outDir, "status.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	statusVal, err := strictLoads(statusRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	statusDoc := statusVal.(map[string]any)
	catObj, ok := statusDoc["catalog"].(map[string]any)
	if !ok {
		return nil, Summary{}, errors.New("producer status missing catalog object")
	}
	if catObj["snapshotVersion"] != idx["snapshotVersion"] {
		return nil, Summary{}, errors.New("status snapshotVersion must equal index snapshotVersion")
	}
	idxSummary := idx["summary"].(map[string]any)
	totalMods, _ := asInt(idxSummary["totalModules"])
	catMods, _ := asInt(catObj["totalModules"])
	if catMods != totalMods {
		return nil, Summary{}, errors.New("status totalModules must equal index")
	}

	authorsRaw, err := os.ReadFile(filepath.Join(registryDir, "authors.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	authorsVal, err := strictLoads(authorsRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	changelogRaw, err := os.ReadFile(filepath.Join(outDir, "changelog.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	changelogVal, err := strictLoads(changelogRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	notesRaw, err := os.ReadFile(filepath.Join(outDir, "module-notes.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	notesVal, err := strictLoads(notesRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}
	deadRaw, err := os.ReadFile(filepath.Join(outDir, "dead-links.json"))
	if err != nil {
		return nil, Summary{}, err
	}
	deadVal, err := strictLoads(deadRaw, MaxJSONBytes)
	if err != nil {
		return nil, Summary{}, err
	}

	metaFiles := map[string]any{
		"status.json":       statusDoc,
		"changelog.json":    changelogVal,
		"authors.json":      authorsVal,
		"module-notes.json": notesVal,
		"dead-links.json":   deadVal,
		"aliases.json":      aliasesDoc,
	}
	if iconsRaw, err := os.ReadFile(filepath.Join(outDir, "module-icons.json")); err == nil {
		iv, err := strictLoads(iconsRaw, MaxJSONBytes)
		if err != nil {
			return nil, Summary{}, err
		}
		iconsDoc, ok := iv.(map[string]any)
		if !ok {
			return nil, Summary{}, errors.New("invalid module-icons contract")
		}
		if err := validateModuleIcons(iconsDoc); err != nil {
			return nil, Summary{}, err
		}
		metaFiles["module-icons.json"] = iconsDoc
	}
	if compactProv != nil {
		metaFiles["provenance.json"] = compactProv
	}
	metaBundleDoc := map[string]any{"v": 1, "files": metaFiles}

	docs := map[string]any{
		"authorization.json":       policy,
		"aliases.json":             aliasesDoc,
		"legacy-id-aliases.json":   legacyOutDoc,
		"source-contract.json":     contractDoc,
		"catalog-bundle.json":      bundleDoc,
		"catalog-meta-bundle.json": metaBundleDoc,
	}
	if compactProv != nil {
		docs["provenance.json"] = compactProv
	}
	outputs := make(map[string][]byte, len(docs))
	for name, d := range docs {
		raw, err := canonicalBytes(d)
		if err != nil {
			return nil, Summary{}, err
		}
		if len(raw) > MaxJSONBytes {
			return nil, Summary{}, errors.New(name + " exceeds 4 MiB")
		}
		outputs[name] = raw
	}

	metaNames := make([]string, 0, len(metaFiles))
	for k := range metaFiles {
		metaNames = append(metaNames, k)
	}
	sort.Strings(metaNames)
	return outputs, Summary{
		SnapshotVersion:  idx["snapshotVersion"].(string),
		Modules:          totalMods,
		Sources:          len(published),
		AuthorizedIDs:    len(ids),
		HeldModuleIDs:    len(heldIDs),
		RevokedModuleIDs: len(revoked),
		ModuleAliases:    len(moduleAliases),
		LegacyAliases:    len(legacyOut),
		MetaFiles:        metaNames,
		BundleBytes:      len(outputs["catalog-bundle.json"]),
		MetaBundleBytes:  len(outputs["catalog-meta-bundle.json"]),
	}, nil
}

// CheckRelease verifies producer-manifest.json and public-release.json bind
// every contract artifact in outDir.
func CheckRelease(outDir string) error {
	manifestRaw, err := readRegularFile(filepath.Join(outDir, "producer-manifest.json"))
	if err != nil {
		return errors.New("missing producer-manifest.json")
	}
	mv, err := strictLoads(manifestRaw, MaxJSONBytes)
	if err != nil {
		return err
	}
	manifest, ok := mv.(map[string]any)
	if !ok {
		return errors.New("invalid producer manifest")
	}
	files, ok := manifest["files"].(map[string]any)
	if !ok {
		return errors.New("invalid producer manifest files")
	}
	for _, name := range contractFiles {
		metaRaw, exists := files[name]
		if name == "provenance.json" && !exists {
			continue
		}
		meta, ok := metaRaw.(map[string]any)
		if !exists || !ok {
			return errors.New("contract file missing from manifest: " + name)
		}
		raw, err := readRegularFile(filepath.Join(outDir, name))
		if err != nil {
			return errors.New("contract file missing: " + name)
		}
		wantBytes, _ := asInt(meta["bytes"])
		wantSHA, _ := meta["sha256"].(string)
		if len(raw) != wantBytes || sha256Hex(raw) != wantSHA {
			return errors.New("contract file hash mismatch: " + name)
		}
	}
	pointerRaw, err := readRegularFile(filepath.Join(outDir, "public-release.json"))
	if err != nil {
		return errors.New("missing public-release.json")
	}
	pv, err := strictLoads(pointerRaw, MaxJSONBytes)
	if err != nil {
		return err
	}
	pointer, ok := pv.(map[string]any)
	if !ok {
		return errors.New("invalid public-release.json")
	}
	psv, _ := asInt(pointer["schemaVersion"])
	pBytes, _ := asInt(pointer["producerManifestBytes"])
	if psv != 1 ||
		pointer["producerManifestSha256"] != sha256Hex(manifestRaw) ||
		pBytes != len(manifestRaw) ||
		pointer["snapshotVersion"] != manifest["snapshotVersion"] ||
		pointer["semanticDigest"] != manifest["semanticDigest"] {
		return errors.New("public-release.json does not bind producer-manifest.json")
	}
	return nil
}

// Run writes or checks contract files in outDir against registryDir.
func Run(outDir, registryDir string, check bool) (Summary, error) {
	outputs, summary, err := Compute(outDir, registryDir)
	if err != nil {
		return Summary{}, err
	}
	names := make([]string, 0, len(outputs))
	for k := range outputs {
		names = append(names, k)
	}
	sort.Strings(names)

	if check {
		for _, name := range names {
			raw, err := readRegularFile(filepath.Join(outDir, name))
			if err != nil || !bytes.Equal(raw, outputs[name]) {
				return Summary{}, errors.New("stale or missing contract file: " + name)
			}
		}
		if err := CheckRelease(outDir); err != nil {
			return Summary{}, err
		}
		return summary, nil
	}

	for _, name := range names {
		if err := os.WriteFile(filepath.Join(outDir, name), outputs[name], 0o644); err != nil {
			return Summary{}, err
		}
	}
	_ = slices.Sort[[]string]
	return summary, nil
}
