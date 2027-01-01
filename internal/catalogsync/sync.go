// Package catalogsync builds and verifies versioned sharded catalog metadata
// snapshots directly from upstream public GitHub repositories in pure Go.
// It mirrors zero third-party module raw text to disk.
package catalogsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KolaFlow/catalog/internal/catalogmeta"
	"github.com/KolaFlow/catalog/internal/httpx"
	"golang.org/x/sync/errgroup"
)

const (
	blobCacheVersion = 7 // bump on changes to parsed metadata semantics
	MaxShardBytes    = 512 * 1024
	MaxJSONBytes     = 4 << 20
	githubAPIUA      = "KolaFlow-catalog-sync/2.0 (+https://github.com/KolaFlow/catalog)"
)

// ShardFields defines the exact column order required by downstream consumers.
var ShardFields = []string{
	"id",
	"sourceId",
	"sourceModuleId",
	"sourceType",
	"sourceName",
	"name",
	"description",
	"author",
	"maintainer",
	"categoryId",
	"rawCategory",
	"tags",
	"sourceUrl",
	"canonicalUrl",
	"rawUrl",
	"avatarOwner",
	"version",
	"updatedAt",
	"sourceCommittedAt",
	"blobSha",
	"fetchedAt",
	"platforms",
	"requirements",
	"capabilities",
	"riskFlags",
	"status",
	"reviewStatus",
}

var (
	headerRe         = regexp.MustCompile(`^#!([a-zA-Z0-9_-]+)\s*=\s*(.*)$`)
	sectionRe        = regexp.MustCompile(`^\[([^\]]+)\]\s*$`)
	safeSlugRe       = regexp.MustCompile(`[^a-z0-9._-]+`)
	dateISOExtractRe = regexp.MustCompile(`\b(20\d{2})[-/.](0?[1-9]|1[0-2])[-/.](0?[1-9]|[12]\d|3[01])\b`)
	commentVersionRe = regexp.MustCompile(`(?i)^#\s*(?:版本|version)\s*[:：=]\s*([vV]?\d+\.\d+(?:\.\d+){0,2}(?:-[0-9A-Za-z.]+)?)\s*$`)
	commentDateRe    = regexp.MustCompile(`(?i)^#\s*(?:更新日期|最后更新|更新|日期|date|updated)\s*[:：=]\s*(.+?)\s*$`)
	mdLinkRe         = regexp.MustCompile(`\[([^\[\]]+)\]\([^)]*\)`)
	bracketURLRe     = regexp.MustCompile(`(?i)\[(?:https?://[^\]]*)\]`)
	bareURLRe        = regexp.MustCompile(`(?i)https?://\S+`)
	bareDomainRe     = regexp.MustCompile(`(?i)\b(?:github\.com|raw\.githubusercontent\.com|t\.me)/\S+`)
	minisNoteRe      = regexp.MustCompile(`(?i)[（(]\s*minis\s*转换\s*[)）]`)
	roleNoteRe       = regexp.MustCompile(`(?i)[（(][^（）()]*(?:移植|原版|转换|优化|原作者|自托管|optimized\s+by|converted\s+by|modified\s+by|adapted\s+from|ported\s+from)[^（）()]*[)）]`)
	authorSplitRe    = regexp.MustCompile(`[,，、;；|｜]+|\s+&\s+|\s+/\s+|\s+\+\s+|@+`)
	versionAuthorRe  = regexp.MustCompile(`(?i)^v?\d+(?:\.\d+)+(?:[-._a-z0-9]*)?$`)
	editionAuthorRe  = regexp.MustCompile(`(?:综合优化版|完整版|定制版|稳定版|适配版|加速版|纯净[^,，]*版|流量触发版|增强版|优化版|精简版|去广告版|测试版|正式版)`)
	tagSplitRe       = regexp.MustCompile(`[,，]`)
	sha256HexRe      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	riskCookieRe     = regexp.MustCompile(`(?i)(?:cookie\s*(?:抓取|捕获|获取)|(?:抓取|获取|捕获)\s*(?:cookie|token|令牌|凭据)|boxjs|token\s*(?:抓取|捕获)|cookie_capture)`)
	riskUnlockRe     = regexp.MustCompile(`(?i)(?:解锁|unlock|内购|收据校验|会员伪装|破解|(?:^|[\s\-_])(?:vip|svip|pro)\s*(?:解锁|增强)|product\s*status)`)
	safeHTTPSHost    = func(s string) bool {
		if !strings.HasPrefix(s, "https://") {
			return false
		}
		u, err := url.Parse(s)
		return err == nil && u.Scheme == "https" && u.Host != ""
	}
)

// SourceConfig describes one entry in catalog/sources.json.
type SourceConfig struct {
	SourceID   string   `json:"sourceId"`
	SourceType string   `json:"sourceType"`
	Adapter    string   `json:"adapter"`
	Name       string   `json:"name"`
	Repo       string   `json:"repo"`
	Branch     string   `json:"branch"`
	Owner      string   `json:"owner"`
	Homepage   string   `json:"homepage"`
	Enabled    bool     `json:"enabled"`
	MinModules int      `json:"minModules"`
	Paths      []string `json:"paths"`
	Exclude    []string `json:"exclude"`
	License    string   `json:"license"`
	Notes      string   `json:"notes"`
}

// SourcesDoc is the top-level structure of catalog/sources.json.
type SourcesDoc struct {
	SchemaVersion int            `json:"schemaVersion"`
	Sources       []SourceConfig `json:"sources"`
}

// IndexShard describes one generated shard file in catalog-index.json.
type IndexShard struct {
	Bytes        int    `json:"bytes"`
	Count        int    `json:"count"`
	FallbackUsed bool   `json:"fallbackUsed"`
	File         string `json:"file"`
	Name         string `json:"name"`
	Part         int    `json:"part,omitempty"`
	SHA256       string `json:"sha256"`
	SourceID     string `json:"sourceId"`
	SourceRef    string `json:"sourceRef"`
	SourceType   string `json:"sourceType"`
	TotalParts   int    `json:"totalParts,omitempty"`
}

// IndexSummary summarizes a built snapshot.
type IndexSummary struct {
	ExcludedByReview int      `json:"excludedByReview"`
	FallbackSources  []string `json:"fallbackSources"`
	IsolatedSources  []string `json:"isolatedSources"`
	TotalModules     int      `json:"totalModules"`
	TotalSources     int      `json:"totalSources"`
	UnmappedCount    int      `json:"unmappedCount"`
}

// IndexDoc is the top-level structure of catalog-index.json.
type IndexDoc struct {
	Categories      []any             `json:"categories"`
	GeneratedAt     string            `json:"generatedAt"`
	Inputs          map[string]string `json:"inputs"`
	SchemaVersion   int               `json:"schemaVersion"`
	Shards          []IndexShard      `json:"shards"`
	SnapshotVersion string            `json:"snapshotVersion"`
	SourceTypes     []any             `json:"sourceTypes"`
	Summary         IndexSummary      `json:"summary"`
	TaxonomySHA256  string            `json:"taxonomySha256"`
	TaxonomyVersion string            `json:"taxonomyVersion"`
}

// BlobCacheEntry caches parsed metadata for one blob SHA.
type BlobCacheEntry struct {
	Record map[string]any    `json:"record"`
	Meta   *CachedModuleMeta `json:"meta,omitempty"`
}

// CachedModuleMeta holds pure-metadata section hashes and script URLs for one blob.
type CachedModuleMeta struct {
	ID         string              `json:"id"`
	Sections   map[string][]string `json:"sections"`
	ScriptURLs []string            `json:"scriptUrls"`
}

// BlobCache maps sourceId -> parser+config+path+blob key -> BlobCacheEntry.
type BlobCache map[string]map[string]BlobCacheEntry

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func canonicalJSONBytes(v any, compact bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if !compact {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MakeSourceModuleID converts a repo-relative module path into a stable slug ID.
func MakeSourceModuleID(relPath string) string {
	stem := strings.Trim(strings.ReplaceAll(relPath, "\\", "/"), "/")
	if strings.HasSuffix(strings.ToLower(stem), ".sgmodule") {
		stem = stem[:len(stem)-9]
	}
	lower := strings.ReplaceAll(strings.ToLower(stem), "/", "--")
	cleaned := strings.Trim(safeSlugRe.ReplaceAllString(lower, "-"), "-.")
	if cleaned == "" {
		return "m-" + sha256Hex([]byte(stem))[:10]
	}
	if cleaned != lower || len(cleaned) > 64 {
		suffix := sha256Hex([]byte(stem))[:8]
		head := cleaned
		if len(head) > 55 {
			head = head[:55]
		}
		head = strings.TrimRight(head, "-.")
		if head == "" {
			head = "m"
		}
		return head + "-" + suffix
	}
	return cleaned
}

// DeriveExtraRiskFlags detects cookie capture / unlock patterns in metadata.
func DeriveExtraRiskFlags(name, desc, category string, tags []string) []string {
	text := strings.Join([]string{name, desc, category, strings.Join(tags, " ")}, " ")
	var flags []string
	if riskCookieRe.MatchString(text) {
		flags = append(flags, "cookie_capture")
	}
	if riskUnlockRe.MatchString(text) {
		flags = append(flags, "unlock_hack")
	}
	return flags
}

func escapePathSegments(relPath string) string {
	parts := strings.Split(relPath, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// ParseSGModule extracts pure metadata from a Surge .sgmodule file.
func normalizeVersion(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	lower := strings.ToLower(v)
	if lower == "unknown" || lower == "n/a" || lower == "none" || lower == "-" {
		return ""
	}
	for len(v) > 1 && (v[0] == 'v' || v[0] == 'V') && (v[1] == 'v' || v[1] == 'V' || (v[1] >= '0' && v[1] <= '9')) {
		v = v[1:]
	}
	return strings.TrimSpace(v)
}

func normalizeDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	m := dateISOExtractRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	y, mo, d := m[1], m[2], m[3]
	if len(mo) == 1 {
		mo = "0" + mo
	}
	if len(d) == 1 {
		d = "0" + d
	}
	return y + "-" + mo + "-" + d
}

var authorPlaceholders = map[string]bool{
	"unknown": true, "n/a": true, "none": true, "-": true, "null": true,
	"无": true, "未提供": true, "未注明": true, "未注明作者": true,
	"未知": true, "未知作者": true, "暂无": true, "佚名": true,
	"everyone in the community": true, "everyone": true,
}

func isVersionLikeAuthor(tok string) bool {
	return versionAuthorRe.MatchString(tok) || editionAuthorRe.MatchString(tok)
}

func cleanAuthor(raw, fallback string) string {
	s := strings.Join(strings.Fields(raw), " ")
	fb := strings.TrimSpace(fallback)
	if s == "" {
		return fb
	}
	s = mdLinkRe.ReplaceAllString(s, "${1}")
	s = bracketURLRe.ReplaceAllString(s, " ")
	s = bareURLRe.ReplaceAllString(s, " ")
	s = bareDomainRe.ReplaceAllString(s, " ")
	s = minisNoteRe.ReplaceAllString(s, " ")
	s = roleNoteRe.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	cleaned := make([]string, 0, 5)
	seen := make(map[string]bool)
	for _, part := range authorSplitRe.Split(s, -1) {
		tok := strings.Trim(part, " @·，,、:：-\t\n")
		if tok == "" || authorPlaceholders[strings.ToLower(tok)] || isVersionLikeAuthor(tok) {
			continue
		}
		if strings.IndexFunc(tok, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
			continue
		}
		low := strings.ToLower(tok)
		if !seen[low] {
			seen[low] = true
			cleaned = append(cleaned, tok)
		}
	}
	if len(cleaned) > 1 {
		nonTG := make([]string, 0, len(cleaned))
		for _, t := range cleaned {
			if strings.ToLower(t) != "tg" {
				nonTG = append(nonTG, t)
			}
		}
		if len(nonTG) > 0 {
			cleaned = nonTG
		}
	}
	keep := make([]string, 0, 5)
	curLen := 0
	for _, tok := range cleaned {
		if len(keep) >= 5 {
			break
		}
		add := utf8.RuneCountInString(tok)
		if len(keep) > 0 {
			add += 2
		}
		if curLen+add > 80 {
			break
		}
		keep = append(keep, tok)
		curLen += add
	}
	if len(keep) == 0 {
		return fb
	}
	return strings.Join(keep, ", ")
}

func ParseSGModule(text, relPath string, cfg SourceConfig, fetchedAt, blobSHA string) map[string]any {
	headers := make(map[string]string)
	seenSections := make(map[string]bool)
	inHeader := true
	commentVersion := ""
	commentDate := ""

	for rawLine := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if inHeader && sectionRe.MatchString(line) {
			inHeader = false
		} else if inHeader && strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#!") {
			if commentVersion == "" {
				if vm := commentVersionRe.FindStringSubmatch(line); vm != nil {
					commentVersion = vm[1]
				}
			}
			if commentDate == "" {
				if dm := commentDateRe.FindStringSubmatch(line); dm != nil {
					commentDate = normalizeDate(dm[1])
				}
			}
		}
		if hm := headerRe.FindStringSubmatch(line); hm != nil {
			key := strings.ToLower(strings.TrimSpace(hm[1]))
			val := strings.TrimSpace(hm[2])
			if key != "" {
				if _, exists := headers[key]; !exists {
					headers[key] = val
				}
			}
			continue
		}
		if sm := sectionRe.FindStringSubmatch(line); sm != nil {
			sec := strings.ToLower(strings.TrimSpace(sm[1]))
			seenSections[sec] = true
		}
	}

	owner := cfg.Owner
	if owner == "" {
		if i := strings.IndexByte(cfg.Repo, '/'); i >= 0 {
			owner = cfg.Repo[:i]
		}
	}
	normPath := strings.TrimLeft(strings.ReplaceAll(relPath, "\\", "/"), "/")
	quotedPath := escapePathSegments(normPath)
	quotedBranch := url.PathEscape(cfg.Branch)

	smid := MakeSourceModuleID(normPath)
	modID := cfg.SourceID + ":" + smid

	var tags []string
	for _, t := range tagSplitRe.Split(headers["tags"], -1) {
		if s := strings.TrimSpace(t); s != "" {
			tags = append(tags, s)
		}
	}
	if tags == nil {
		tags = []string{}
	}

	sysRaw := strings.ToLower(headers["system"])
	var platforms []string
	if sysRaw != "" {
		if strings.Contains(sysRaw, "ios") {
			platforms = append(platforms, "Surge iOS")
		}
		if strings.Contains(sysRaw, "mac") {
			platforms = append(platforms, "Surge macOS")
		}
	}
	if len(platforms) == 0 {
		platforms = []string{"Surge iOS", "Surge macOS"}
	}

	capabilities := []string{}
	requirements := []string{}
	riskFlags := []string{}
	if seenSections["mitm"] {
		capabilities = append(capabilities, "MITM")
		requirements = append(requirements, "需要开启 MITM 并信任 Surge CA")
		riskFlags = append(riskFlags, "mitm_decrypt")
	}
	if seenSections["script"] {
		capabilities = append(capabilities, "Script")
		requirements = append(requirements, "包含脚本执行")
		riskFlags = append(riskFlags, "remote_script")
	}
	if seenSections["panel"] {
		capabilities = append(capabilities, "Panel")
	}
	if seenSections["rule"] {
		capabilities = append(capabilities, "Rule")
	}
	if seenSections["url rewrite"] {
		capabilities = append(capabilities, "URL Rewrite")
	}
	if seenSections["map local"] {
		capabilities = append(capabilities, "Map Local")
	}
	if headers["arguments"] != "" {
		capabilities = append(capabilities, "可配参数")
	}
	if cfg.SourceType != "official" {
		riskFlags = append(riskFlags, "external_source")
	}

	name := headers["name"]
	if name == "" {
		base := filepath.Base(normPath)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	for _, extra := range DeriveExtraRiskFlags(name, headers["desc"], headers["category"], tags) {
		if !slices.Contains(riskFlags, extra) {
			riskFlags = append(riskFlags, extra)
		}
	}

	sourceURL := cfg.Homepage
	if sourceURL == "" {
		sourceURL = "https://github.com/" + cfg.Repo
	}
	if fetchedAt == "" {
		fetchedAt = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	}

	return map[string]any{
		"id":                modID,
		"sourceId":          cfg.SourceID,
		"sourceModuleId":    smid,
		"sourceType":        cfg.SourceType,
		"sourceName":        cfg.Name,
		"name":              name,
		"description":       headers["desc"],
		"author":            cleanAuthor(headers["author"], owner),
		"maintainer":        owner,
		"rawCategory":       headers["category"],
		"tags":              tags,
		"sourceUrl":         sourceURL,
		"canonicalUrl":      fmt.Sprintf("https://github.com/%s/blob/%s/%s", cfg.Repo, quotedBranch, quotedPath),
		"rawUrl":            fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", cfg.Repo, quotedBranch, quotedPath),
		"avatarOwner":       owner,
		"version":           firstNonEmpty(normalizeVersion(firstNonEmpty(headers["version"], headers["ver"])), normalizeVersion(commentVersion)),
		"updatedAt":         firstNonEmpty(normalizeDate(firstNonEmpty(headers["date"], firstNonEmpty(headers["updated"], headers["update"]))), commentDate),
		"sourceCommittedAt": "",
		"blobSha":           blobSHA,
		"fetchedAt":         fetchedAt,
		"platforms":         platforms,
		"requirements":      requirements,
		"capabilities":      capabilities,
		"riskFlags":         riskFlags,
		"status":            "active",
		"reviewStatus":      "approved",
		"_blobSha":          blobSHA,
		"_icon":             NormalizeTrustedIconURL(firstNonEmpty(headers["icon"], headers["icon-url"])),
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// MapCategory maps raw metadata to a canonical categoryId using taxonomy.json.
func MapCategory(rawCat string, tags []string, moduleID string, taxonomy map[string]any, sourceID, name, desc string) (string, bool) {
	catIDs := make(map[string]bool)
	if rawCats, ok := taxonomy["categories"].([]any); ok {
		for _, c := range rawCats {
			if cm, ok := c.(map[string]any); ok {
				if id, ok := cm["id"].(string); ok {
					catIDs[id] = true
				}
			}
		}
	}
	lm, _ := taxonomy["legacyMappings"].(map[string]any)
	raw := strings.TrimSpace(rawCat)
	tagSet := make(map[string]bool, len(tags))
	for _, t := range tags {
		if s := strings.TrimSpace(t); s != "" {
			tagSet[s] = true
		}
	}

	if overrides, ok := lm["moduleOverrides"].(map[string]any); ok {
		if target, ok := overrides[moduleID].(string); ok && target != "" {
			return target, false
		}
	}
	if tagRules, ok := lm["tagRules"].([]any); ok {
		for _, r := range tagRules {
			rm, _ := r.(map[string]any)
			if rm["whenRawCategory"] != raw {
				continue
			}
			hasTags, _ := rm["hasAnyTag"].([]any)
			for _, ht := range hasTags {
				if ts, ok := ht.(string); ok && tagSet[ts] {
					if target, ok := rm["targetCategoryId"].(string); ok && target != "" {
						return target, false
					}
				}
			}
		}
	}
	if cats, ok := lm["categories"].(map[string]any); ok {
		if target, ok := cats[raw].(string); ok && target != "" {
			return target, false
		}
	}
	if catIDs[raw] {
		return raw, false
	}
	sourceDefaults, _ := lm["sourceDefaults"].(map[string]any)
	if raw == "" {
		if target, ok := sourceDefaults[sourceID].(string); ok && target != "" {
			return target, false
		}
	}
	descHead := desc
	if runes := []rune(descHead); len(runes) > 200 {
		descHead = string(runes[:200])
	}
	tagSlice := make([]string, 0, len(tagSet))
	for t := range tagSet {
		tagSlice = append(tagSlice, t)
	}
	haystack := strings.ToLower(strings.Join([]string{raw, name, strings.Join(tagSlice, " "), descHead}, " "))
	if kwRules, ok := lm["keywordRules"].([]any); ok {
		for _, r := range kwRules {
			rm, _ := r.(map[string]any)
			kws, _ := rm["keywords"].([]any)
			for _, kw := range kws {
				ks, _ := kw.(string)
				if ks != "" && strings.Contains(haystack, strings.ToLower(ks)) {
					if target, ok := rm["targetCategoryId"].(string); ok && target != "" {
						return target, false
					}
				}
			}
		}
	}
	if target, ok := sourceDefaults[sourceID].(string); ok && target != "" {
		return target, false
	}
	return "uncategorized", true
}

func pathAllowed(relPath string, paths, exclude []string) bool {
	if !strings.HasSuffix(strings.ToLower(relPath), ".sgmodule") {
		return false
	}
	norm := strings.ReplaceAll(relPath, "\\", "/")
	for _, ex := range exclude {
		if ex != "" && (norm == ex || strings.HasPrefix(norm, strings.TrimSuffix(ex, "/")+"/") || globMatch(ex, norm)) {
			return false
		}
	}
	if len(paths) == 0 {
		return true
	}
	for _, p := range paths {
		if p != "" && (norm == p || strings.HasPrefix(norm, strings.TrimSuffix(p, "/")+"/") || globMatch(p, norm)) {
			return true
		}
	}
	return false
}

func globMatch(pattern, name string) bool {
	ok, err := filepath.Match(pattern, name)
	return err == nil && ok
}

// GitHubClient fetches repository trees and blobs with retry and optional ETag caching.
type GitHubClient struct {
	watches    map[string]*sourceWatch
	Token      string
	Client     *http.Client
	GraphQLURL string
	ETags      *ETagCache
}

func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        128,
			MaxIdleConnsPerHost: 32,
			IdleConnTimeout:     90 * time.Second,
		},
	}
}

func (g *GitHubClient) getJSON(endpoint string) (map[string]any, error) {
	client := g.Client
	if client == nil {
		client = defaultHTTPClient()
	}
	cached, hasCache := g.ETags.Get(endpoint)
	var lastErr error
	for attempt := range 3 {
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", githubAPIUA)
		if g.Token != "" {
			req.Header.Set("Authorization", "Bearer "+g.Token)
		}
		if hasCache && cached.ETag != "" {
			req.Header.Set("If-None-Match", cached.ETag)
		}
		g.ETags.RecordFetch()
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(attempt+1) * time.Second)
			continue
		}
		if resp.StatusCode == http.StatusNotModified && hasCache {
			_ = resp.Body.Close()
			g.ETags.Record304()
			var doc map[string]any
			if err := json.Unmarshal([]byte(cached.Body), &doc); err == nil {
				return doc, nil
			}
			// Fallback to unconditional fetch if cached body was malformed.
			hasCache = false
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var doc map[string]any
			if err := json.Unmarshal(body, &doc); err != nil {
				return nil, err
			}
			if etag := resp.Header.Get("ETag"); etag != "" {
				g.ETags.Set(endpoint, etag, string(body))
			}
			return doc, nil
		}
		lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, endpoint)
		if resp.StatusCode == 404 || resp.StatusCode == 401 {
			return nil, lastErr
		}
		time.Sleep(time.Duration(attempt+1) * time.Second)
	}
	return nil, lastErr
}

func (g *GitHubClient) getTree(repo, branch string) (map[string]any, error) {
	u := fmt.Sprintf("https://api.github.com/repos/%s/git/trees/%s?recursive=1", repo, url.PathEscape(branch))
	doc, err := g.getJSON(u)
	if err == nil {
		if truncated, ok := doc["truncated"]; ok && truncated != false {
			return nil, fmt.Errorf("incomplete source tree")
		}
	}
	return doc, err
}

func (g *GitHubClient) getBlobText(repo, sha string) (string, error) {
	u := fmt.Sprintf("https://api.github.com/repos/%s/git/blobs/%s", repo, url.PathEscape(sha))
	doc, err := g.getJSON(u)
	if err != nil {
		return "", err
	}
	content, _ := doc["content"].(string)
	encoding, _ := doc["encoding"].(string)
	if encoding == "base64" {
		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(content, "\n", ""))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return content, nil
}

// BuildOptions configures BuildSnapshot.
type BuildOptions struct {
	PreviousHealth string
	TaxonomyPath   string
	SourcesPath    string
	OutDir         string
	PreviousDir    string
	CacheFile      string
	ETagCacheFile  string
	MetaOut        string
	HeaderIconsOut string
	Token          string
	GraphQLURL     string
	Workers        int
	RateLimit      float64 // outbound HTTP requests/sec (<=0 uses default 12)
	FullRebuild    bool    // disable GraphQL tree-OID short-circuit
	Verbose        bool
	Client         *http.Client
	ReleaseClient  *ReleaseClient
}

func encodeShardRows(sourceID string, rows [][]any) ([]byte, error) {
	fieldsRaw, err := canonicalJSONBytes(ShardFields, true)
	if err != nil {
		return nil, err
	}
	sourceIDRaw, err := canonicalJSONBytes(sourceID, true)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(`{"fields":`)
	buf.Write(fieldsRaw)
	buf.WriteString(`,"rows":[`)
	if len(rows) > 0 {
		buf.WriteByte('\n')
		for i, row := range rows {
			rowRaw, err := canonicalJSONBytes(row, true)
			if err != nil {
				return nil, err
			}
			buf.Write(rowRaw)
			if i < len(rows)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
	}
	buf.WriteString(`],"sourceId":`)
	buf.Write(sourceIDRaw)
	buf.WriteString(`,"v":1}`)
	return buf.Bytes(), nil
}

type encodedShard struct {
	File       string
	Raw        []byte
	Count      int
	Part       int
	TotalParts int
}

func encodeShards(sourceID string, records []map[string]any) ([]encodedShard, error) {
	rows := make([][]any, len(records))
	for i, rec := range records {
		row := make([]any, len(ShardFields))
		for j, f := range ShardFields {
			row[j] = rec[f]
		}
		rows[i] = row
	}
	single, err := encodeShardRows(sourceID, rows)
	if err != nil {
		return nil, err
	}
	if len(single) <= MaxShardBytes {
		return []encodedShard{{File: fmt.Sprintf("catalog-%s.json", sourceID), Raw: single, Count: len(rows)}}, nil
	}
	var chunks [][][]any
	var current [][]any
	for _, row := range rows {
		cand := append(slices.Clone(current), row)
		raw, err := encodeShardRows(sourceID, cand)
		if err != nil {
			return nil, err
		}
		if len(raw) <= MaxShardBytes {
			current = cand
		} else {
			if len(current) == 0 {
				return nil, fmt.Errorf("single record in %s exceeds 512 KiB budget", sourceID)
			}
			chunks = append(chunks, current)
			singleRow, err := encodeShardRows(sourceID, [][]any{row})
			if err != nil || len(singleRow) > MaxShardBytes {
				return nil, fmt.Errorf("single record in %s exceeds 512 KiB budget", sourceID)
			}
			current = [][]any{row}
		}
	}
	if len(current) > 0 {
		chunks = append(chunks, current)
	}
	totalParts := len(chunks)
	out := make([]encodedShard, 0, totalParts)
	for i, chunk := range chunks {
		raw, err := encodeShardRows(sourceID, chunk)
		if err != nil {
			return nil, err
		}
		out = append(out, encodedShard{
			File:       fmt.Sprintf("catalog-%s-p%d.json", sourceID, i+1),
			Raw:        raw,
			Count:      len(chunk),
			Part:       i + 1,
			TotalParts: totalParts,
		})
	}
	return out, nil
}

func loadPreviousShards(prevDir, sourceID string) ([]IndexShard, [][]byte) {
	if prevDir == "" {
		return nil, nil
	}
	idxRaw, err := os.ReadFile(filepath.Join(prevDir, "catalog-index.json"))
	if err != nil {
		return nil, nil
	}
	var idx IndexDoc
	if err := json.Unmarshal(idxRaw, &idx); err != nil {
		return nil, nil
	}
	var metas []IndexShard
	var raws [][]byte
	for _, s := range idx.Shards {
		if s.SourceID != sourceID {
			continue
		}
		if filepath.Base(s.File) != s.File || strings.Contains(s.File, "..") {
			return nil, nil
		}
		path := filepath.Join(prevDir, s.File)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, nil
		}
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) != s.Bytes || sha256Hex(raw) != s.SHA256 || len(raw) > MaxShardBytes {
			return nil, nil
		}
		var schemaProbe struct {
			Fields []string `json:"fields"`
		}
		if json.Unmarshal(raw, &schemaProbe) != nil || strings.Join(schemaProbe.Fields, "\x00") != strings.Join(ShardFields, "\x00") {
			return nil, nil
		}
		metas = append(metas, s)
		raws = append(raws, raw)
	}
	if len(metas) == 0 {
		return nil, nil
	}
	return metas, raws
}

func readJSONRaw(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxJSONBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, MaxJSONBytes)
	}
	return raw, nil
}

// BuildSnapshot syncs all enabled github-repo and github-release sources in SourcesPath and writes
// catalog-index.json, catalog-*.json shards, catalog-audit.json, and optional MetaOut.
func BuildSnapshot(opts BuildOptions) (*IndexDoc, error) {
	startTime := time.Now()
	taxRaw, err := readJSONRaw(opts.TaxonomyPath)
	if err != nil {
		return nil, err
	}
	var taxonomy map[string]any
	if err := json.Unmarshal(taxRaw, &taxonomy); err != nil {
		return nil, fmt.Errorf("parse taxonomy: %w", err)
	}
	taxCanonical, err := canonicalJSONBytes(taxonomy, true)
	if err != nil {
		return nil, err
	}
	taxSHA := sha256Hex(taxCanonical)
	taxMatched := false
	if opts.PreviousDir != "" {
		if prevIdxRaw, err := os.ReadFile(filepath.Join(opts.PreviousDir, "catalog-index.json")); err == nil {
			var prevIdx struct {
				TaxonomySHA256 string `json:"taxonomySha256"`
			}
			if json.Unmarshal(prevIdxRaw, &prevIdx) == nil && prevIdx.TaxonomySHA256 == taxSHA {
				taxMatched = true
			}
		}
	}

	srcRaw, err := readJSONRaw(opts.SourcesPath)
	if err != nil {
		return nil, err
	}
	var srcDoc SourcesDoc
	if err := json.Unmarshal(srcRaw, &srcDoc); err != nil {
		return nil, fmt.Errorf("parse sources: %w", err)
	}

	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, err
	}

	cache := make(BlobCache)
	if opts.CacheFile != "" {
		if raw, err := os.ReadFile(opts.CacheFile); err == nil {
			_ = json.Unmarshal(raw, &cache)
		}
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = 12
	}
	graphqlURL := opts.GraphQLURL
	if graphqlURL == "" && opts.Token != "" {
		graphqlURL = "https://api.github.com/graphql"
	}
	var httpClient *http.Client
	var httpRT *httpx.Transport
	if opts.Client != nil {
		httpClient = opts.Client
	} else {
		rl := opts.RateLimit
		if rl <= 0 {
			rl = 12
		}
		httpClient, httpRT = httpx.NewClient(httpx.Options{
			Timeout:   30 * time.Second,
			RateLimit: rl,
			UserAgent: githubAPIUA,
			Token:     opts.Token,
		})
	}
	etagCache := LoadETagCache(opts.ETagCacheFile)
	gh := &GitHubClient{Token: opts.Token, Client: httpClient, GraphQLURL: graphqlURL, ETags: etagCache}
	gh.watches, err = loadWatches(gh, srcDoc.Sources, opts.PreviousHealth)
	if err != nil {
		return nil, err
	}
	defer func() {
		if opts.ETagCacheFile != "" {
			_ = etagCache.Save(opts.ETagCacheFile)
		}
		if opts.Verbose {
			st := etagCache.Stats()
			var reqs, h304 int64
			if httpRT != nil {
				rs := httpRT.Stats()
				reqs, h304 = rs.Requests, rs.NotModified304
			}
			slog.Info("catalog sync http stats",
				"etagFetches", st.Fetches,
				"etag304", st.NotModified304,
				"httpRequests", reqs,
				"http304", h304,
				"durationMs", time.Since(startTime).Milliseconds(),
			)
		}
	}()
	relClient := opts.ReleaseClient
	if relClient == nil {
		relClient = &ReleaseClient{Token: opts.Token, HTTPClient: httpClient}
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	inputs := make(map[string]string)
	sourceHealth := map[string]map[string]any{}
	// Blob identities detect script-only content changes even with a cold cache.
	blobHeads := map[string]map[string]string{}
	headerIcons := map[string]string{}
	previousHeads := map[string]map[string]string{}
	if opts.PreviousDir != "" {
		if raw, err := os.ReadFile(filepath.Join(opts.PreviousDir, "module-blobs.json")); err == nil {
			_ = json.Unmarshal(raw, &previousHeads)
		}
	}
	var shards []IndexShard
	fallbackSources := []string{}
	isolatedSources := []string{}
	unmappedCount := 0
	totalModules := 0
	withVersionCount := 0
	withDateCount := 0
	withAuthorCount := 0
	withCommittedAtCount := 0
	withContentHintCount := 0
	seenIDs := make(map[string]bool)
	metaByID := make(map[string]map[string][]string)
	urlSet := make(map[string]struct{})

	type sourceFetchResult struct {
		cfg            SourceConfig
		shortCircuited bool
		prevMetas      []IndexShard
		prevRaws       [][]byte
		records        []map[string]any
		ref            string
		fetchErr       error
	}

	var enabledSources []SourceConfig
	for _, cfg := range srcDoc.Sources {
		if !cfg.Enabled {
			continue
		}
		if cfg.Adapter != "github-repo" && cfg.Adapter != AdapterGitHubRelease {
			continue
		}
		enabledSources = append(enabledSources, cfg)
	}

	// Fetch all enabled sources concurrently via bounded errgroup while writing
	// results into a pre-allocated slice indexed by source position (deterministic).
	results := make([]sourceFetchResult, len(enabledSources))
	var cacheMu sync.Mutex
	var eg errgroup.Group
	outerLimit := min(workers, 12)
	if outerLimit < 1 {
		outerLimit = 1
	}
	eg.SetLimit(outerLimit)

	shortCircuitedCount := 0
	fetchedCount := 0
	var scMu sync.Mutex

	for idx, cfg := range enabledSources {
		eg.Go(func() error {
			res := sourceFetchResult{cfg: cfg}
			watch := gh.watches[cfg.SourceID]
			if !opts.FullRebuild && taxMatched && opts.PreviousDir != "" && watch.canShortCircuit(cfg) {
				prevMetas, prevRaws := loadPreviousShards(opts.PreviousDir, cfg.SourceID)
				if len(prevMetas) > 0 && canReuseShards(cfg, prevRaws) {
					res.shortCircuited = true
					res.prevMetas = prevMetas
					res.prevRaws = prevRaws
					res.ref = watch.observedTreeOID
					results[idx] = res
					scMu.Lock()
					shortCircuitedCount++
					scMu.Unlock()
					return nil
				}
			}

			// Isolate per-source cache bucket access under cacheMu for race safety.
			cacheMu.Lock()
			localCache := BlobCache{cfg.SourceID: cache[cfg.SourceID]}
			if localCache[cfg.SourceID] == nil {
				localCache[cfg.SourceID] = make(map[string]BlobCacheEntry)
			}
			cacheMu.Unlock()

			switch cfg.Adapter {
			case "github-repo":
				res.records, res.ref, res.fetchErr = fetchSource(gh, cfg, now, localCache, max(workers/2, 2))
			case AdapterGitHubRelease:
				res.records, res.ref, res.fetchErr = fetchReleaseSource(context.Background(), relClient, cfg, now, localCache)
			}

			cacheMu.Lock()
			cache[cfg.SourceID] = localCache[cfg.SourceID]
			cacheMu.Unlock()

			scMu.Lock()
			fetchedCount++
			scMu.Unlock()
			results[idx] = res
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	if opts.Verbose {
		slog.Info("catalog sync sources processed",
			"total", len(enabledSources),
			"shortCircuited", shortCircuitedCount,
			"fetched", fetchedCount,
			"fullRebuild", opts.FullRebuild,
		)
	}

	for _, fr := range results {
		cfg := fr.cfg
		watch := gh.watches[cfg.SourceID]
		if fr.shortCircuited {
			if heads, ok := previousHeads[cfg.SourceID]; ok {
				blobHeads[cfg.SourceID] = heads
			}
			for i, pm := range fr.prevMetas {
				if err := os.WriteFile(filepath.Join(opts.OutDir, pm.File), fr.prevRaws[i], 0o644); err != nil {
					return nil, err
				}
				shards = append(shards, pm)
				totalModules += pm.Count
			}
			inputs[cfg.SourceID] = fr.ref
			sourceHealth[cfg.SourceID] = map[string]any{"status": "ok", "lastCheckedAt": now, "lastSuccessAt": now, "sourceHead": fr.ref}
			watch.attach(sourceHealth[cfg.SourceID], cfg)
			continue
		}
		records, ref, fetchErr := fr.records, fr.ref, fr.fetchErr
		if fetchErr != nil || len(records) < cfg.MinModules {
			reason := "below minModules"
			if fetchErr != nil {
				reason = fetchErr.Error()
			}
			prevMetas, prevRaws := loadPreviousShards(opts.PreviousDir, cfg.SourceID)
			// A source ID can survive a registry change. Do not attach old URLs
			// to a new repository, branch or narrower path policy.
			if len(prevMetas) == 0 || (cfg.Adapter == "github-repo" && !canReuseShards(cfg, prevRaws)) {
				if len(prevMetas) != 0 {
					reason = "prior modules outside current source scope: " + reason
				}
				isolatedSources = append(isolatedSources, cfg.SourceID)
				sourceHealth[cfg.SourceID] = map[string]any{"status": "isolated", "lastCheckedAt": now, "reason": reason}
				watch.attach(sourceHealth[cfg.SourceID], cfg)
				continue
			}
			if opts.Verbose {
				fmt.Fprintf(os.Stderr, "[fallback] %s: %s\n", cfg.SourceID, reason)
			}
			fallbackSources = append(fallbackSources, cfg.SourceID)
			sourceHealth[cfg.SourceID] = map[string]any{"status": "fallback", "lastCheckedAt": now, "reason": reason}
			watch.attach(sourceHealth[cfg.SourceID], cfg)
			if heads, ok := previousHeads[cfg.SourceID]; ok {
				blobHeads[cfg.SourceID] = heads
			}
			for i, pm := range prevMetas {
				if err := os.WriteFile(filepath.Join(opts.OutDir, pm.File), prevRaws[i], 0o644); err != nil {
					return nil, err
				}
				pm.FallbackUsed = true
				shards = append(shards, pm)
				totalModules += pm.Count
			}
			// Keep inputs aligned with the upstream ref of the reused shards rather than a sentinel.
			if prevRef := prevMetas[0].SourceRef; prevRef != "" {
				inputs[cfg.SourceID] = prevRef
			} else {
				inputs[cfg.SourceID] = "fallback"
			}
			continue
		}

		// Map categories and deduplicate IDs.
		var clean []map[string]any
		for _, rec := range records {
			id, _ := rec["id"].(string)
			if id == "" || seenIDs[id] {
				continue
			}
			seenIDs[id] = true
			rawCat, _ := rec["rawCategory"].(string)
			name, _ := rec["name"].(string)
			desc, _ := rec["description"].(string)
			tags := toStringSlice(rec["tags"])
			catID, unmapped := MapCategory(rawCat, tags, id, taxonomy, cfg.SourceID, name, desc)
			if unmapped {
				unmappedCount++
			}
			rec["categoryId"] = catID
			if v, _ := rec["version"].(string); strings.TrimSpace(v) != "" {
				withVersionCount++
			}
			if d, _ := rec["updatedAt"].(string); strings.TrimSpace(d) != "" {
				withDateCount++
			}
			if a, _ := rec["author"].(string); strings.TrimSpace(a) != "" {
				withAuthorCount++
			}
			cd, _ := rec["sourceCommittedAt"].(string)
			if strings.TrimSpace(cd) != "" {
				withCommittedAtCount++
			}
			hasVer := strings.TrimSpace(fmt.Sprint(rec["version"])) != ""
			hasDate := strings.TrimSpace(fmt.Sprint(rec["updatedAt"])) != ""
			hasHash := strings.TrimSpace(fmt.Sprint(rec["blobSha"])) != ""
			if hasVer || hasDate || strings.TrimSpace(cd) != "" || hasHash {
				withContentHintCount++
			}
			clean = append(clean, rec)
		}
		sort.Slice(clean, func(i, j int) bool {
			return fmt.Sprint(clean[i]["id"]) < fmt.Sprint(clean[j]["id"])
		})

		heads := map[string]string{}
		for _, rec := range clean {
			id := fmt.Sprint(rec["id"])
			heads[id] = fmt.Sprint(rec["_blobSha"])
			if icon, _ := rec["_icon"].(string); icon != "" {
				headerIcons[id] = icon
			}
		}
		blobHeads[cfg.SourceID] = heads
		preservePublishedTimestamps(opts.PreviousDir, cfg.SourceID, clean, now)
		encShards, err := encodeShards(cfg.SourceID, clean)
		if err != nil {
			return nil, err
		}
		for _, es := range encShards {
			if err := os.WriteFile(filepath.Join(opts.OutDir, es.File), es.Raw, 0o644); err != nil {
				return nil, err
			}
			shards = append(shards, IndexShard{
				Bytes:        len(es.Raw),
				Count:        es.Count,
				FallbackUsed: false,
				File:         es.File,
				Name:         cfg.Name,
				Part:         es.Part,
				SHA256:       sha256Hex(es.Raw),
				SourceID:     cfg.SourceID,
				SourceRef:    ref,
				SourceType:   cfg.SourceType,
				TotalParts:   es.TotalParts,
			})
		}
		inputs[cfg.SourceID] = ref
		sourceHealth[cfg.SourceID] = map[string]any{"status": "ok", "lastCheckedAt": now, "lastSuccessAt": now, "sourceHead": ref}
		watch.attach(sourceHealth[cfg.SourceID], cfg)
		totalModules += len(clean)

		// Collect pure-metadata section hashes & script URLs.
		if bucket, ok := cache[cfg.SourceID]; ok {
			for _, rec := range clean {
				key, _ := rec["_cacheKey"].(string)
				if key == "" {
					continue
				}
				entry, ok := bucket[key]
				if !ok || entry.Meta == nil {
					continue
				}
				id, _ := rec["id"].(string)
				if id != "" && entry.Meta.Sections != nil {
					metaByID[id] = entry.Meta.Sections
				}
				for _, u := range entry.Meta.ScriptURLs {
					urlSet[u] = struct{}{}
				}
			}
		}

		if opts.Verbose {
			fmt.Printf("  ok  %-28s %4d modules  (%s)\n", cfg.SourceID, len(clean), shortSHA(ref))
		}
	}

	sort.Strings(fallbackSources)
	// Display identity binds actual shard bytes, not mutable source tree refs.
	shardHashes := make([][]string, 0, len(shards))
	for _, shard := range shards {
		shardHashes = append(shardHashes, []string{shard.SourceID, shard.File, shard.SHA256})
	}
	verHashInput, _ := canonicalJSONBytes(map[string]any{
		"taxonomySha256": taxSHA,
		"shards":         shardHashes,
	}, true)
	snapVer := "snap-" + sha256Hex(verHashInput)[:12]

	cats, _ := taxonomy["categories"].([]any)
	srcTypes, _ := taxonomy["sourceTypes"].([]any)
	taxVer, _ := taxonomy["version"].(string)

	indexDoc := &IndexDoc{
		Categories:      cats,
		GeneratedAt:     now,
		Inputs:          inputs,
		SchemaVersion:   1,
		Shards:          shards,
		SnapshotVersion: snapVer,
		SourceTypes:     srcTypes,
		Summary: IndexSummary{
			ExcludedByReview: 0,
			FallbackSources:  fallbackSources,
			IsolatedSources:  isolatedSources,
			TotalModules:     totalModules,
			TotalSources:     len(inputs),
			UnmappedCount:    unmappedCount,
		},
		TaxonomySHA256:  taxSHA,
		TaxonomyVersion: taxVer,
	}

	idxBytes, err := canonicalJSONBytes(indexDoc, false)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(opts.OutDir, "catalog-index.json"), idxBytes, 0o644); err != nil {
		return nil, err
	}

	pct := func(n, total int) float64 {
		if total <= 0 {
			return 0
		}
		return math.Round(float64(n)*1000/float64(total)) / 10
	}
	auditBytes, err := canonicalJSONBytes(map[string]any{
		"schemaVersion":   1,
		"snapshotVersion": snapVer,
		"generatedAt":     now,
		"fallbackSources": fallbackSources,
		"isolatedSources": isolatedSources,
		"sourceHealth":    sourceHealth,
		"unmappedCount":   unmappedCount,
		"totalModules":    totalModules,
		"totalSources":    len(inputs),
		"quality": map[string]any{
			"withVersion":            withVersionCount,
			"withDate":               withDateCount,
			"withAuthor":             withAuthorCount,
			"versionCoveragePct":     pct(withVersionCount, totalModules),
			"dateCoveragePct":        pct(withDateCount, totalModules),
			"authorCoveragePct":      pct(withAuthorCount, totalModules),
			"withCommittedAt":        withCommittedAtCount,
			"committedAtCoveragePct": pct(withCommittedAtCount, totalModules),
			"withContentHint":        withContentHintCount,
			"contentHintCoveragePct": pct(withContentHintCount, totalModules),
		},
	}, false)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(opts.OutDir, "catalog-audit.json"), auditBytes, 0o644); err != nil {
		return nil, err
	}

	headsRaw, err := canonicalJSONBytes(blobHeads, true)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(opts.OutDir, "module-blobs.json"), headsRaw, 0o644); err != nil {
		return nil, err
	}

	if opts.CacheFile != "" {
		if err := os.MkdirAll(filepath.Dir(opts.CacheFile), 0o755); err == nil {
			if raw, err := canonicalJSONBytes(cache, true); err == nil {
				_ = os.WriteFile(opts.CacheFile, raw, 0o644)
			}
		}
	}

	if opts.MetaOut != "" {
		allURLs := make([]string, 0, len(urlSet))
		for u := range urlSet {
			allURLs = append(allURLs, u)
		}
		sort.Strings(allURLs)
		metaBytes, err := canonicalJSONBytes(catalogmeta.ModuleMetaFile{
			SchemaVersion: 1,
			GeneratedAt:   now,
			SectionsByID:  metaByID,
			ScriptURLs:    allURLs,
		}, true)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(opts.MetaOut), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(opts.MetaOut, metaBytes, 0o644); err != nil {
			return nil, err
		}
	}

	if opts.HeaderIconsOut != "" {
		raw, err := canonicalJSONBytes(headerIcons, true)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(opts.HeaderIconsOut), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(opts.HeaderIconsOut, raw, 0o644); err != nil {
			return nil, err
		}
	}

	return indexDoc, nil
}

// Parser output depends on path (ID/URL), source configuration and parser
// revision as well as blob bytes. Legacy SHA-only entries cannot be reused.
func blobCacheKey(cfg SourceConfig, path, sha string) string {
	raw, _ := canonicalJSONBytes([]any{blobCacheVersion, cfg, path, sha}, true)
	return sha256Hex(raw)
}

type commitDateTarget struct {
	rec      map[string]any
	relPath  string
	cacheKey string
}

func fetchReleaseSource(ctx context.Context, client *ReleaseClient, cfg SourceConfig, fetchedAt string, cache BlobCache) ([]map[string]any, string, error) {
	resolved, err := client.ResolveLatestRelease(ctx, cfg)
	if err != nil {
		return nil, "", err
	}
	verified := make([]ReleaseAssetContent, 0, len(resolved.Assets))
	metaByID := make(map[string]*CachedModuleMeta, len(resolved.Assets))
	pathByID := make(map[string]string, len(resolved.Assets))
	for _, asset := range resolved.Assets {
		data, digest, err := client.FetchAndVerifyAsset(ctx, asset)
		if err != nil {
			return nil, "", fmt.Errorf("%s %s: %w", cfg.SourceID, resolved.TagName, err)
		}
		verified = append(verified, ReleaseAssetContent{
			Asset:  asset,
			Data:   data,
			Digest: digest,
		})
		id := cfg.SourceID + ":" + MakeSourceModuleID(asset.Name)
		text := string(data)
		metaByID[id] = &CachedModuleMeta{
			ID:         id,
			Sections:   catalogmeta.ParseSectionHashes(text),
			ScriptURLs: catalogmeta.ExtractScriptURLs(text),
		}
		pathByID[id] = asset.Name
	}
	records, err := BuildReleaseRecords(cfg, resolved, client.webBase(), verified, fetchedAt)
	if err != nil {
		return nil, "", err
	}
	bucket := cache[cfg.SourceID]
	if bucket == nil {
		bucket = make(map[string]BlobCacheEntry)
		cache[cfg.SourceID] = bucket
	}
	for _, rec := range records {
		id := fmt.Sprint(rec["id"])
		digest := fmt.Sprint(rec["blobSha"])
		key := blobCacheKey(cfg, pathByID[id], digest)
		rec["_cacheKey"] = key
		bucket[key] = BlobCacheEntry{
			Record: cloneMap(rec),
			Meta:   metaByID[id],
		}
	}
	return records, resolved.TagName, nil
}

func fetchSource(gh *GitHubClient, cfg SourceConfig, fetchedAt string, cache BlobCache, workers int) ([]map[string]any, string, error) {
	watch := gh.watches[cfg.SourceID]
	if err := watch.checkBranch(); err != nil {
		return nil, "", err
	}
	treeDoc, err := gh.getTree(cfg.Repo, cfg.Branch)
	if err != nil {
		return nil, "", err
	}
	rawTree, ok := treeDoc["tree"].([]any)
	if !ok {
		return nil, "", fmt.Errorf("missing tree list for %s", cfg.Repo)
	}
	ref, _ := treeDoc["sha"].(string)
	if err := watch.checkPaths(gh, cfg, ref, rawTree); err != nil {
		return nil, "", err
	}
	if ref == "" {
		if watch != nil {
			return nil, "", fmt.Errorf("missing source tree identity")
		}
		ref = cfg.Branch
	}

	bucket := cache[cfg.SourceID]
	if bucket == nil {
		bucket = make(map[string]BlobCacheEntry)
		cache[cfg.SourceID] = bucket
	}

	type blobJob struct {
		path string
		sha  string
	}
	var records []map[string]any
	var targets []commitDateTarget
	var todo []blobJob

	for _, rawItem := range rawTree {
		item, ok := rawItem.(map[string]any)
		if !ok || item["type"] != "blob" {
			continue
		}
		relPath, _ := item["path"].(string)
		if !pathAllowed(relPath, cfg.Paths, cfg.Exclude) {
			continue
		}
		sha, _ := item["sha"].(string)
		key := blobCacheKey(cfg, relPath, sha)
		if entry, ok := bucket[key]; ok && sha != "" && entry.Record != nil && entry.Meta != nil {
			rec := cloneMap(entry.Record)
			if cur, _ := rec["fetchedAt"].(string); cur == "" {
				rec["fetchedAt"] = fetchedAt
			}
			rec["_blobSha"] = sha
			rec["_cacheKey"] = key
			if _, ok := rec["sourceCommittedAt"]; !ok {
				rec["sourceCommittedAt"] = ""
			}
			if _, ok := rec["blobSha"]; !ok {
				rec["blobSha"] = sha
			}
			records = append(records, rec)
			if strings.TrimSpace(fmt.Sprint(rec["sourceCommittedAt"])) == "" {
				targets = append(targets, commitDateTarget{rec: rec, relPath: relPath, cacheKey: key})
			}
			continue
		}
		todo = append(todo, blobJob{path: relPath, sha: sha})
	}

	if len(todo) > 0 {
		type blobResult struct {
			sha   string
			key   string
			path  string
			entry BlobCacheEntry
			err   error
		}
		jobs := make(chan blobJob, len(todo))
		for _, j := range todo {
			jobs <- j
		}
		close(jobs)

		results := make([]blobResult, len(todo))
		var idx int
		var mu sync.Mutex
		var wg sync.WaitGroup
		n := min(workers, len(todo))
		for range n {
			wg.Go(func() {
				for j := range jobs {
					text, err := gh.getBlobText(cfg.Repo, j.sha)
					res := blobResult{sha: j.sha, key: blobCacheKey(cfg, j.path, j.sha), path: j.path, err: err}
					if err == nil {
						rec := ParseSGModule(text, j.path, cfg, fetchedAt, j.sha)
						rec["_cacheKey"] = res.key
						res.entry = BlobCacheEntry{
							Record: rec,
							Meta: &CachedModuleMeta{
								ID:         fmt.Sprint(rec["id"]),
								Sections:   catalogmeta.ParseSectionHashes(text),
								ScriptURLs: catalogmeta.ExtractScriptURLs(text),
							},
						}
					}
					mu.Lock()
					results[idx] = res
					idx++
					mu.Unlock()
				}
			})
		}
		wg.Wait()

		for _, r := range results {
			if r.err != nil {
				return nil, "", r.err
			}
			if r.sha != "" {
				bucket[r.key] = r.entry
			}
			clone := cloneMap(r.entry.Record)
			records = append(records, clone)
			if strings.TrimSpace(fmt.Sprint(clone["sourceCommittedAt"])) == "" {
				targets = append(targets, commitDateTarget{rec: clone, relPath: r.path, cacheKey: r.key})
			}
		}
	}
	if len(targets) > 0 && gh.GraphQLURL != "" {
		enrichSourceCommittedDates(gh, cfg, targets)
		for _, t := range targets {
			if strings.TrimSpace(fmt.Sprint(t.rec["sourceCommittedAt"])) != "" {
				if entry, ok := bucket[t.cacheKey]; ok && entry.Record != nil {
					entry.Record["sourceCommittedAt"] = t.rec["sourceCommittedAt"]
				}
			}
		}
	}
	sort.Slice(records, func(i, j int) bool {
		a, b := fmt.Sprint(records[i]["id"]), fmt.Sprint(records[j]["id"])
		if a != b {
			return a < b
		}
		return fmt.Sprint(records[i]["rawUrl"]) < fmt.Sprint(records[j]["rawUrl"])
	})
	return records, ref, nil
}

func cloneMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func toStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, it := range s {
			if str, ok := it.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

func shortSHA(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// VerifySnapshot validates catalog-index.json and every shard in snapshotDir.
func VerifySnapshot(snapshotDir string) (*IndexDoc, error) {
	idxRaw, err := readJSONRaw(filepath.Join(snapshotDir, "catalog-index.json"))
	if err != nil {
		return nil, fmt.Errorf("missing catalog-index.json: %w", err)
	}
	var idx IndexDoc
	if err := json.Unmarshal(idxRaw, &idx); err != nil {
		return nil, fmt.Errorf("invalid catalog-index.json: %w", err)
	}
	if idx.SchemaVersion != 1 || !sha256HexRe.MatchString(idx.TaxonomySHA256) {
		return nil, errors.New("invalid catalog-index.json header")
	}

	seenIDs := make(map[string]bool)
	seenSources := make(map[string]bool)
	total := 0

	for _, entry := range idx.Shards {
		if entry.File == "" || strings.Contains(entry.File, "/") || strings.Contains(entry.File, "..") {
			return nil, fmt.Errorf("invalid shard filename: %q", entry.File)
		}
		p := filepath.Join(snapshotDir, entry.File)
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("missing or symlinked shard: %s", entry.File)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if len(raw) > MaxShardBytes {
			return nil, fmt.Errorf("shard exceeds 512 KiB: %s", entry.File)
		}
		if len(raw) != entry.Bytes {
			return nil, fmt.Errorf("shard byte size mismatch: %s", entry.File)
		}
		if sha256Hex(raw) != entry.SHA256 {
			return nil, fmt.Errorf("shard sha256 mismatch: %s", entry.File)
		}
		var shard struct {
			V        int      `json:"v"`
			SourceID string   `json:"sourceId"`
			Fields   []string `json:"fields"`
			Rows     [][]any  `json:"rows"`
		}
		if err := json.Unmarshal(raw, &shard); err != nil {
			return nil, fmt.Errorf("invalid shard json: %s", entry.File)
		}
		if shard.V != 1 || shard.SourceID != entry.SourceID || !slices.Equal(shard.Fields, ShardFields) {
			return nil, fmt.Errorf("invalid shard schema: %s", entry.File)
		}
		if len(shard.Rows) != entry.Count {
			return nil, fmt.Errorf("shard count mismatch: %s", entry.File)
		}
		idIdx := slices.Index(ShardFields, "id")
		rawIdx := slices.Index(ShardFields, "rawUrl")
		for _, row := range shard.Rows {
			if len(row) != len(ShardFields) {
				return nil, fmt.Errorf("shard row width mismatch: %s", entry.File)
			}
			id, _ := row[idIdx].(string)
			if id == "" || seenIDs[id] {
				return nil, fmt.Errorf("missing or duplicate module id %q in %s", id, entry.File)
			}
			seenIDs[id] = true
			rawURL, _ := row[rawIdx].(string)
			if !safeHTTPSHost(rawURL) {
				return nil, fmt.Errorf("invalid rawUrl %q in %s", rawURL, entry.File)
			}
			total++
		}
		seenSources[entry.SourceID] = true
	}

	if idx.Summary.TotalModules != total {
		return nil, fmt.Errorf("summary.totalModules mismatch: got %d want %d", idx.Summary.TotalModules, total)
	}
	if idx.Summary.TotalSources != len(seenSources) {
		return nil, fmt.Errorf("summary.totalSources mismatch: got %d want %d", idx.Summary.TotalSources, len(seenSources))
	}
	return &idx, nil
}
