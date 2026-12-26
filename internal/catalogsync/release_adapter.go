package catalogsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	// AdapterGitHubRelease identifies sources distributed via official GitHub Releases assets.
	AdapterGitHubRelease = "github-release"

	// DefaultGitHubAPIBaseURL is the default GitHub REST API origin.
	DefaultGitHubAPIBaseURL = "https://api.github.com"

	// DefaultGitHubWebBaseURL is the default GitHub web origin used for stable download redirects.
	DefaultGitHubWebBaseURL = "https://github.com"

	// MaxReleaseAssetBytes bounds downloaded .sgmodule asset bodies during digest checks.
	MaxReleaseAssetBytes = 4 << 20

	// MaxReleaseRedirects caps redirect hops followed when downloading a release asset.
	MaxReleaseRedirects = 5

	defaultReleaseListPerPage = 30
)

var defaultAllowedDownloadHosts = []string{
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

var (
	// ErrNoStableRelease indicates a repository has no non-draft, non-prerelease GitHub Release.
	ErrNoStableRelease = errors.New("no non-draft, non-prerelease GitHub release found")

	// ErrNoSGModuleAssets indicates a release contains no .sgmodule assets.
	ErrNoSGModuleAssets = errors.New("release contains no .sgmodule assets")

	// ErrMalformedDigest indicates a digest string is not a valid sha256:<64-hex> value.
	ErrMalformedDigest = errors.New("malformed sha256 digest")

	// ErrDigestMismatch indicates fetched asset bytes do not match the expected sha256 digest.
	ErrDigestMismatch = errors.New("asset sha256 digest mismatch")
)

// GitHubRelease mirrors the subset of the GitHub Releases API payload needed by the adapter.
type GitHubRelease struct {
	TagName     string               `json:"tag_name"`
	Name        string               `json:"name"`
	Draft       bool                 `json:"draft"`
	Prerelease  bool                 `json:"prerelease"`
	PublishedAt string               `json:"published_at"`
	HTMLURL     string               `json:"html_url"`
	Assets      []GitHubReleaseAsset `json:"assets"`
}

// GitHubReleaseAsset mirrors one asset entry in a GitHub Release API response.
type GitHubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	ContentType        string `json:"content_type"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

// ResolvedReleaseAsset is a deterministic, validated .sgmodule asset ready for catalog indexing.
type ResolvedReleaseAsset struct {
	Name               string `json:"name"`
	InstallURL         string `json:"installUrl"`
	BrowserDownloadURL string `json:"browserDownloadUrl,omitempty"`
	Size               int64  `json:"size"`
	ContentType        string `json:"contentType,omitempty"`
	AssetDigest        string `json:"assetDigest,omitempty"`
	TagName            string `json:"tagName"`
	ReleasePublishedAt string `json:"releasePublishedAt,omitempty"`
}

// ResolvedRelease captures the selected official release and its sorted .sgmodule assets.
type ResolvedRelease struct {
	SourceID           string                 `json:"sourceId,omitempty"`
	Repo               string                 `json:"repo"`
	TagName            string                 `json:"tagName"`
	Name               string                 `json:"name,omitempty"`
	ReleasePublishedAt string                 `json:"releasePublishedAt,omitempty"`
	HTMLURL            string                 `json:"htmlUrl,omitempty"`
	Assets             []ResolvedReleaseAsset `json:"assets"`
}

// ReleaseSyncResult holds the isolated outcome for one source in SyncReleaseSources.
type ReleaseSyncResult struct {
	SourceID string
	Repo     string
	Release  *ResolvedRelease
	Err      error
}

// ReleaseClient resolves official GitHub Releases using configurable API and web base URLs.
type ReleaseClient struct {
	APIBaseURL string
	WebBaseURL string
	Token      string
	HTTPClient *http.Client
	// AllowedDownloadHosts overrides the default HTTPS download host allowlist
	// (github.com, objects.githubusercontent.com, release-assets.githubusercontent.com).
	// Intended for tests; leave nil/empty in production.
	AllowedDownloadHosts []string
}

func (c *ReleaseClient) apiBase() string {
	base := strings.TrimSpace(c.APIBaseURL)
	if base == "" {
		base = DefaultGitHubAPIBaseURL
	}
	return strings.TrimRight(base, "/")
}

func (c *ReleaseClient) webBase() string {
	base := strings.TrimSpace(c.WebBaseURL)
	if base == "" {
		base = DefaultGitHubWebBaseURL
	}
	return strings.TrimRight(base, "/")
}

func (c *ReleaseClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *ReleaseClient) allowedDownloadHosts() map[string]struct{} {
	hosts := c.AllowedDownloadHosts
	if len(hosts) == 0 {
		hosts = defaultAllowedDownloadHosts
	}
	out := make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		norm := strings.ToLower(strings.TrimSpace(h))
		if norm != "" {
			out[norm] = struct{}{}
		}
	}
	return out
}

func (c *ReleaseClient) validateDownloadURL(u *url.URL) error {
	if u == nil {
		return errors.New("empty download URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("disallowed download scheme %q: only https is allowed", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return fmt.Errorf("missing download host in %q", u.Redacted())
	}
	if u.User != nil {
		return fmt.Errorf("disallowed userinfo in download URL host %q", host)
	}
	if _, ok := c.allowedDownloadHosts()[host]; !ok {
		return fmt.Errorf("disallowed download host %q", host)
	}
	return nil
}

func (c *ReleaseClient) downloadHTTPClient() *http.Client {
	base := c.httpClient()
	cloned := *base
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// Strip Authorization on every redirect hop so credentials can never leak.
		req.Header.Del("Authorization")
		if len(via) > MaxReleaseRedirects {
			return fmt.Errorf("stopped after %d redirects (max %d)", len(via), MaxReleaseRedirects)
		}
		if len(via) > 0 && strings.EqualFold(via[len(via)-1].URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("blocked https to %s redirect downgrade to %s", req.URL.Scheme, req.URL.Redacted())
		}
		if err := c.validateDownloadURL(req.URL); err != nil {
			return fmt.Errorf("blocked redirect: %w", err)
		}
		return nil
	}
	return &cloned
}

func parseRepoOwnerName(repo string) (owner, name string, err error) {
	trimmed := strings.TrimSpace(repo)
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid repo %q: expected <owner>/<repo>", repo)
	}
	if strings.ContainsAny(parts[0], " \t\r\n\\") || strings.ContainsAny(parts[1], " \t\r\n\\") {
		return "", "", fmt.Errorf("invalid repo %q: contains whitespace or backslash", repo)
	}
	if parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return "", "", fmt.Errorf("invalid repo %q: path traversal segment", repo)
	}
	return parts[0], parts[1], nil
}

// BuildStableReleaseInstallURL returns the unpinned latest-release download URL for an asset.
// Using /releases/latest/download/<asset> lets Surge track upstream updates automatically
// instead of locking user installs to an immutable tag.
func BuildStableReleaseInstallURL(webBaseURL, repo, assetName string) (string, error) {
	owner, name, err := parseRepoOwnerName(repo)
	if err != nil {
		return "", err
	}
	asset := strings.TrimSpace(assetName)
	if asset == "" || asset == "." || asset == ".." || strings.ContainsAny(asset, "/\\\r\n") {
		return "", fmt.Errorf("invalid asset name %q", assetName)
	}
	base := strings.TrimSpace(webBaseURL)
	if base == "" {
		base = DefaultGitHubWebBaseURL
	}
	base = strings.TrimRight(base, "/")
	return fmt.Sprintf("%s/%s/%s/releases/latest/download/%s",
		base,
		url.PathEscape(owner),
		url.PathEscape(name),
		url.PathEscape(asset),
	), nil
}

// NormalizeSHA256Digest validates and canonicalizes a GitHub digest string ("sha256:<64-hex>").
// An empty input returns ("", nil) because older releases omit the digest field.
func NormalizeSHA256Digest(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	alg, hexPart, ok := strings.Cut(trimmed, ":")
	if !ok || !strings.EqualFold(alg, "sha256") {
		return "", fmt.Errorf("%w: %q (expected sha256:<64-hex>)", ErrMalformedDigest, raw)
	}
	normalizedHex := strings.ToLower(strings.TrimSpace(hexPart))
	if !sha256HexRe.MatchString(normalizedHex) {
		return "", fmt.Errorf("%w: %q (expected 64 lowercase hex digits)", ErrMalformedDigest, raw)
	}
	return "sha256:" + normalizedHex, nil
}

// ValidateAssetDigest verifies data against expectedDigest when provided and always
// returns the computed canonical "sha256:<64-hex>" digest for metadata tracking.
func ValidateAssetDigest(expectedDigest string, data []byte) (string, error) {
	actual := "sha256:" + sha256Hex(data)
	expected, err := NormalizeSHA256Digest(expectedDigest)
	if err != nil {
		return "", err
	}
	if expected != "" && expected != actual {
		return "", fmt.Errorf("%w: got %s, want %s", ErrDigestMismatch, actual, expected)
	}
	return actual, nil
}

func selectLatestStableRelease(releases []GitHubRelease) (GitHubRelease, error) {
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease {
			continue
		}
		if strings.TrimSpace(rel.TagName) == "" {
			continue
		}
		return rel, nil
	}
	return GitHubRelease{}, ErrNoStableRelease
}

func (c *ReleaseClient) doGet(ctx context.Context, endpoint string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", githubAPIUA)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxJSONBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(body) > MaxJSONBytes {
		return nil, resp.StatusCode, fmt.Errorf("response from %s exceeds %d bytes", endpoint, MaxJSONBytes)
	}
	return body, resp.StatusCode, nil
}

// FetchLatestRelease resolves the latest official non-draft, non-prerelease GitHub Release.
// It queries /releases/latest first and falls back to /releases?per_page=30 when /releases/latest
// returns 404 or yields a draft/prerelease payload.
func (c *ReleaseClient) FetchLatestRelease(ctx context.Context, repo string) (*GitHubRelease, error) {
	owner, name, err := parseRepoOwnerName(repo)
	if err != nil {
		return nil, err
	}
	base := fmt.Sprintf("%s/repos/%s/%s", c.apiBase(), url.PathEscape(owner), url.PathEscape(name))

	latestURL := base + "/releases/latest"
	body, status, err := c.doGet(ctx, latestURL)
	if err != nil {
		return nil, err
	}
	if status >= 200 && status < 300 {
		var rel GitHubRelease
		if err := json.Unmarshal(body, &rel); err != nil {
			return nil, fmt.Errorf("decode %s: %w", latestURL, err)
		}
		if !rel.Draft && !rel.Prerelease && strings.TrimSpace(rel.TagName) != "" {
			return &rel, nil
		}
		// Defensive fallback if a server returns a draft or prerelease from /releases/latest.
	} else if status != http.StatusNotFound {
		return nil, fmt.Errorf("HTTP %d from %s", status, latestURL)
	}

	listURL := fmt.Sprintf("%s/releases?per_page=%d", base, defaultReleaseListPerPage)
	listBody, listStatus, err := c.doGet(ctx, listURL)
	if err != nil {
		return nil, err
	}
	if listStatus < 200 || listStatus >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s", listStatus, listURL)
	}
	var releases []GitHubRelease
	if err := json.Unmarshal(listBody, &releases); err != nil {
		return nil, fmt.Errorf("decode %s: %w", listURL, err)
	}
	selected, err := selectLatestStableRelease(releases)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	return &selected, nil
}

// ResolveReleaseAssets filters a release to .sgmodule assets, validates any declared digests,
// builds stable /releases/latest/download/<asset> install URLs, and sorts deterministically by name.
func ResolveReleaseAssets(sourceID, repo, webBaseURL string, rel GitHubRelease) (*ResolvedRelease, error) {
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("%s %s: %w", repo, rel.TagName, ErrNoStableRelease)
	}
	tag := strings.TrimSpace(rel.TagName)
	if tag == "" {
		return nil, fmt.Errorf("%s: missing release tag_name", repo)
	}
	if _, _, err := parseRepoOwnerName(repo); err != nil {
		return nil, err
	}

	assets := make([]ResolvedReleaseAsset, 0, len(rel.Assets))
	for _, a := range rel.Assets {
		name := strings.TrimSpace(a.Name)
		if name == "" || !strings.HasSuffix(strings.ToLower(name), ".sgmodule") {
			continue
		}
		digest, err := NormalizeSHA256Digest(a.Digest)
		if err != nil {
			return nil, fmt.Errorf("%s %s asset %s: %w", repo, tag, name, err)
		}
		installURL, err := BuildStableReleaseInstallURL(webBaseURL, repo, name)
		if err != nil {
			return nil, fmt.Errorf("%s %s asset %s: %w", repo, tag, name, err)
		}
		assets = append(assets, ResolvedReleaseAsset{
			Name:               name,
			InstallURL:         installURL,
			BrowserDownloadURL: strings.TrimSpace(a.BrowserDownloadURL),
			Size:               a.Size,
			ContentType:        strings.TrimSpace(a.ContentType),
			AssetDigest:        digest,
			TagName:            tag,
			ReleasePublishedAt: strings.TrimSpace(rel.PublishedAt),
		})
	}
	if len(assets) == 0 {
		return nil, fmt.Errorf("%s %s: %w", repo, tag, ErrNoSGModuleAssets)
	}
	sort.Slice(assets, func(i, j int) bool {
		return assets[i].Name < assets[j].Name
	})

	return &ResolvedRelease{
		SourceID:           strings.TrimSpace(sourceID),
		Repo:               strings.TrimSpace(repo),
		TagName:            tag,
		Name:               strings.TrimSpace(rel.Name),
		ReleasePublishedAt: strings.TrimSpace(rel.PublishedAt),
		HTMLURL:            strings.TrimSpace(rel.HTMLURL),
		Assets:             assets,
	}, nil
}

// ResolveLatestRelease fetches the latest stable GitHub Release for cfg and resolves its .sgmodule assets.
func (c *ReleaseClient) ResolveLatestRelease(ctx context.Context, cfg SourceConfig) (*ResolvedRelease, error) {
	rel, err := c.FetchLatestRelease(ctx, cfg.Repo)
	if err != nil {
		return nil, err
	}
	return ResolveReleaseAssets(cfg.SourceID, cfg.Repo, c.webBase(), *rel)
}

// FetchAndVerifyAsset downloads an asset over HTTPS from an allowlisted host and validates its
// bytes against AssetDigest (or computes the SHA-256 digest when AssetDigest is empty).
func (c *ReleaseClient) FetchAndVerifyAsset(ctx context.Context, asset ResolvedReleaseAsset) ([]byte, string, error) {
	downloadURL := strings.TrimSpace(asset.BrowserDownloadURL)
	if downloadURL == "" {
		downloadURL = strings.TrimSpace(asset.InstallURL)
	}
	if downloadURL == "" {
		return nil, "", fmt.Errorf("asset %s: missing download URL", asset.Name)
	}
	parsedURL, err := url.Parse(downloadURL)
	if err != nil {
		return nil, "", fmt.Errorf("asset %s: invalid download URL: %w", asset.Name, err)
	}
	if err := c.validateDownloadURL(parsedURL); err != nil {
		return nil, "", fmt.Errorf("asset %s: %w", asset.Name, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", githubAPIUA)
	resp, err := c.downloadHTTPClient().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, parsedURL.Redacted())
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxReleaseAssetBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > MaxReleaseAssetBytes {
		return nil, "", fmt.Errorf("asset %s exceeds %d bytes", asset.Name, MaxReleaseAssetBytes)
	}
	digest, err := ValidateAssetDigest(asset.AssetDigest, data)
	if err != nil {
		return nil, "", fmt.Errorf("asset %s: %w", asset.Name, err)
	}
	return data, digest, nil
}

// ReleaseAssetContent pairs a resolved release asset with its verified bytes and sha256 digest.
type ReleaseAssetContent struct {
	Asset  ResolvedReleaseAsset
	Data   []byte
	Digest string
}

// BuildReleaseRecords converts verified github-release .sgmodule assets into catalog shard records,
// reusing ParseSGModule for metadata extraction while pointing rawUrl at the stable
// /releases/latest/download/<asset> install URL and blobSha at the canonical asset digest.
func BuildReleaseRecords(cfg SourceConfig, rel *ResolvedRelease, webBaseURL string, verified []ReleaseAssetContent, fetchedAt string) ([]map[string]any, error) {
	if rel == nil {
		return nil, errors.New("resolved release is nil")
	}
	base := strings.TrimSpace(webBaseURL)
	if base == "" {
		base = DefaultGitHubWebBaseURL
	}
	base = strings.TrimRight(base, "/")

	records := make([]map[string]any, 0, len(verified))
	for _, item := range verified {
		digest, err := NormalizeSHA256Digest(item.Digest)
		if err != nil {
			return nil, fmt.Errorf("asset %s: %w", item.Asset.Name, err)
		}
		if digest == "" {
			digest = "sha256:" + sha256Hex(item.Data)
		}
		installURL := strings.TrimSpace(item.Asset.InstallURL)
		if installURL == "" {
			installURL, err = BuildStableReleaseInstallURL(base, cfg.Repo, item.Asset.Name)
			if err != nil {
				return nil, fmt.Errorf("asset %s: %w", item.Asset.Name, err)
			}
		}
		rec := ParseSGModule(string(item.Data), item.Asset.Name, cfg, fetchedAt, digest)
		rec["rawUrl"] = installURL
		canonicalURL := strings.TrimSpace(rel.HTMLURL)
		if canonicalURL == "" {
			canonicalURL = fmt.Sprintf("%s/%s/releases/tag/%s", base, cfg.Repo, url.PathEscape(rel.TagName))
		}
		rec["canonicalUrl"] = canonicalURL
		if pub := strings.TrimSpace(item.Asset.ReleasePublishedAt); pub != "" {
			rec["sourceCommittedAt"] = pub
		} else if pub := strings.TrimSpace(rel.ReleasePublishedAt); pub != "" {
			rec["sourceCommittedAt"] = pub
		}
		rec["blobSha"] = digest
		rec["_blobSha"] = digest
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool {
		a, b := fmt.Sprint(records[i]["id"]), fmt.Sprint(records[j]["id"])
		if a != b {
			return a < b
		}
		return fmt.Sprint(records[i]["rawUrl"]) < fmt.Sprint(records[j]["rawUrl"])
	})
	return records, nil
}

// SyncReleaseSources resolves all enabled github-release sources independently so a failure
// in one source is recorded without aborting healthy sources.
func SyncReleaseSources(ctx context.Context, client *ReleaseClient, sources []SourceConfig) []ReleaseSyncResult {
	if client == nil {
		client = &ReleaseClient{}
	}
	results := make([]ReleaseSyncResult, 0, len(sources))
	for _, cfg := range sources {
		if !cfg.Enabled || cfg.Adapter != AdapterGitHubRelease {
			continue
		}
		rel, err := client.ResolveLatestRelease(ctx, cfg)
		results = append(results, ReleaseSyncResult{
			SourceID: cfg.SourceID,
			Repo:     cfg.Repo,
			Release:  rel,
			Err:      err,
		})
	}
	return results
}
