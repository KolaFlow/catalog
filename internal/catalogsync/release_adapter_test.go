package catalogsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testSHA256Digest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestResolveLatestReleaseExcludesDraftAndPrerelease(t *testing.T) {
	tvkitContent := "#!name=iRingo: TVKit\n#!version=4.0.0\n"
	rewriteContent := "#!name=iRingo: TVKit Rewrite\n#!version=4.0.0\n"
	tvkitDigest := testSHA256Digest(tvkitContent)
	rewriteDigest := testSHA256Digest(rewriteContent)

	var srv *httptest.Server
	mux := http.NewServeMux()
	// Simulate /releases/latest returning 404 so the adapter must filter /releases list directly.
	mux.HandleFunc("/repos/NSRingo/TVKit/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/repos/NSRingo/TVKit/releases", func(w http.ResponseWriter, r *http.Request) {
		payload := []GitHubRelease{
			{
				TagName:     "v5.0.0",
				Name:        "Draft v5.0.0",
				Draft:       true,
				Prerelease:  false,
				PublishedAt: "2026-12-20T00:00:00Z",
				Assets: []GitHubReleaseAsset{
					{Name: "iRingo.TVKit.sgmodule", Size: 5000},
				},
			},
			{
				TagName:     "v4.1.0-beta.1",
				Name:        "Prerelease v4.1.0-beta.1",
				Draft:       false,
				Prerelease:  true,
				PublishedAt: "2026-12-15T00:00:00Z",
				Assets: []GitHubReleaseAsset{
					{Name: "iRingo.TVKit.sgmodule", Size: 4800},
				},
			},
			{
				TagName:     "v4.0.0",
				Name:        "v4.0.0",
				Draft:       false,
				Prerelease:  false,
				PublishedAt: "2026-12-11T00:00:00Z",
				HTMLURL:     "https://github.com/NSRingo/TVKit/releases/tag/v4.0.0",
				Assets: []GitHubReleaseAsset{
					{
						Name:               "iRingo.TVKit.sgmodule",
						Size:               4655,
						ContentType:        "application/octet-stream",
						BrowserDownloadURL: srv.URL + "/download/iRingo.TVKit.sgmodule",
						Digest:             tvkitDigest,
					},
					{
						Name:               "iRingo.TVKit.plugin",
						Size:               3200,
						ContentType:        "application/octet-stream",
						BrowserDownloadURL: srv.URL + "/download/iRingo.TVKit.plugin",
					},
					{
						Name:               "iRingo.TVKit.Rewrite.sgmodule",
						Size:               1160,
						ContentType:        "application/octet-stream",
						BrowserDownloadURL: srv.URL + "/download/iRingo.TVKit.Rewrite.sgmodule",
						Digest:             rewriteDigest,
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	})
	mux.HandleFunc("/download/iRingo.TVKit.sgmodule", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(tvkitContent))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	client := &ReleaseClient{
		APIBaseURL: srv.URL,
		WebBaseURL: DefaultGitHubWebBaseURL,
		HTTPClient: srv.Client(),
	}
	cfg := SourceConfig{
		SourceID:   "nsringo-tvkit",
		SourceType: "third_party",
		Adapter:    AdapterGitHubRelease,
		Name:       "NSRingo · TVKit",
		Repo:       "NSRingo/TVKit",
		Enabled:    true,
	}

	resolved, err := client.ResolveLatestRelease(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ResolveLatestRelease failed: %v", err)
	}
	if resolved.TagName != "v4.0.0" {
		t.Fatalf("tagName = %q, want v4.0.0 (draft and prerelease must be excluded)", resolved.TagName)
	}
	if resolved.ReleasePublishedAt != "2026-12-11T00:00:00Z" {
		t.Fatalf("releasePublishedAt = %q, want 2026-12-11T00:00:00Z", resolved.ReleasePublishedAt)
	}
	if len(resolved.Assets) != 2 {
		t.Fatalf("got %d assets, want 2 (.sgmodule only): %+v", len(resolved.Assets), resolved.Assets)
	}

	// Deterministic sort by asset name: Rewrite comes before base module.
	want := []struct {
		name       string
		size       int64
		installURL string
		digest     string
	}{
		{
			name:       "iRingo.TVKit.Rewrite.sgmodule",
			size:       1160,
			installURL: "https://github.com/NSRingo/TVKit/releases/latest/download/iRingo.TVKit.Rewrite.sgmodule",
			digest:     rewriteDigest,
		},
		{
			name:       "iRingo.TVKit.sgmodule",
			size:       4655,
			installURL: "https://github.com/NSRingo/TVKit/releases/latest/download/iRingo.TVKit.sgmodule",
			digest:     tvkitDigest,
		},
	}
	for i, w := range want {
		got := resolved.Assets[i]
		if got.Name != w.name || got.Size != w.size || got.InstallURL != w.installURL || got.AssetDigest != w.digest {
			t.Fatalf("asset[%d] = %+v, want %+v", i, got, w)
		}
		if strings.Contains(got.InstallURL, "/releases/download/v4.0.0/") {
			t.Fatalf("installUrl must not be pinned to immutable tag: %s", got.InstallURL)
		}
		if got.TagName != "v4.0.0" || got.ReleasePublishedAt != "2026-12-11T00:00:00Z" {
			t.Fatalf("asset[%d] missing release metadata: %+v", i, got)
		}
	}

	// End-to-end download + digest validation passes.
	body, gotDigest, err := client.FetchAndVerifyAsset(context.Background(), resolved.Assets[1])
	if err != nil {
		t.Fatalf("FetchAndVerifyAsset failed: %v", err)
	}
	if string(body) != tvkitContent || gotDigest != tvkitDigest {
		t.Fatalf("unexpected verified body/digest: len=%d digest=%q", len(body), gotDigest)
	}
}

func TestResolveLatestReleaseRejectsDraftFromLatestEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/NSRingo/TVKit/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(GitHubRelease{
			TagName:    "v4.1.0-rc.1",
			Prerelease: true,
			Assets:     []GitHubReleaseAsset{{Name: "iRingo.TVKit.sgmodule"}},
		})
	})
	mux.HandleFunc("/repos/NSRingo/TVKit/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]GitHubRelease{
			{TagName: "v4.1.0-rc.1", Prerelease: true, Assets: []GitHubReleaseAsset{{Name: "iRingo.TVKit.sgmodule"}}},
			{TagName: "v4.0.0", PublishedAt: "2026-12-11T00:00:00Z", Assets: []GitHubReleaseAsset{{Name: "iRingo.TVKit.sgmodule"}}},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := &ReleaseClient{APIBaseURL: srv.URL, HTTPClient: srv.Client()}
	rel, err := client.FetchLatestRelease(context.Background(), "NSRingo/TVKit")
	if err != nil {
		t.Fatalf("FetchLatestRelease failed: %v", err)
	}
	if rel.TagName != "v4.0.0" {
		t.Fatalf("expected fallback to v4.0.0, got %q", rel.TagName)
	}
}

func TestReleaseAssetDigestValidation(t *testing.T) {
	content := []byte("#!name=iRingo: TVKit\n")
	valid := testSHA256Digest(string(content))
	wrong := testSHA256Digest("#!name=tampered\n")

	if got, err := ValidateAssetDigest(strings.ToUpper(valid), content); err != nil || got != valid {
		t.Fatalf("expected normalized pass, got %q err=%v", got, err)
	}
	if got, err := ValidateAssetDigest("", content); err != nil || got != valid {
		t.Fatalf("expected empty digest to compute actual sha256, got %q err=%v", got, err)
	}
	if _, err := ValidateAssetDigest(wrong, content); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch, got %v", err)
	}
	for _, bad := range []string{"md5:abcd", "sha256:not-hex", "sha256:1234", strings.Repeat("a", 64)} {
		if _, err := ValidateAssetDigest(bad, content); !errors.Is(err, ErrMalformedDigest) {
			t.Fatalf("digest %q: expected ErrMalformedDigest, got %v", bad, err)
		}
	}

	// Reject malformed digest right at release resolution time.
	_, err := ResolveReleaseAssets("nsringo-tvkit", "NSRingo/TVKit", DefaultGitHubWebBaseURL, GitHubRelease{
		TagName: "v4.0.0",
		Assets:  []GitHubReleaseAsset{{Name: "iRingo.TVKit.sgmodule", Digest: "sha256:bad"}},
	})
	if !errors.Is(err, ErrMalformedDigest) {
		t.Fatalf("expected ErrMalformedDigest on release asset, got %v", err)
	}

	// Verify HTTP download mismatch fails cleanly.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered"))
	}))
	defer srv.Close()

	client := &ReleaseClient{HTTPClient: srv.Client()}
	_, _, err = client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
		Name:               "iRingo.TVKit.sgmodule",
		BrowserDownloadURL: srv.URL + "/asset",
		AssetDigest:        valid,
	})
	if !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on download, got %v", err)
	}
}

func TestSyncReleaseSourcesIsolatesSingleSourceFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/NSRingo/TVKit/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(GitHubRelease{
			TagName:     "v4.0.0",
			PublishedAt: "2026-12-11T00:00:00Z",
			Assets: []GitHubReleaseAsset{
				{Name: "iRingo.TVKit.sgmodule", Size: 4655},
				{Name: "iRingo.TVKit.Rewrite.sgmodule", Size: 1160},
			},
		})
	})
	mux.HandleFunc("/repos/NSRingo/Broken/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream failure", http.StatusBadGateway)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := &ReleaseClient{APIBaseURL: srv.URL, HTTPClient: srv.Client()}
	sources := []SourceConfig{
		{SourceID: "broken", Adapter: AdapterGitHubRelease, Repo: "NSRingo/Broken", Enabled: true},
		{SourceID: "repo-source", Adapter: "github-repo", Repo: "NSRingo/Siri", Enabled: true},
		{SourceID: "disabled", Adapter: AdapterGitHubRelease, Repo: "NSRingo/News", Enabled: false},
		{SourceID: "nsringo-tvkit", Adapter: AdapterGitHubRelease, Repo: "NSRingo/TVKit", Enabled: true},
	}

	results := SyncReleaseSources(context.Background(), client, sources)
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2 (only enabled github-release sources)", len(results))
	}
	if results[0].SourceID != "broken" || results[0].Err == nil || results[0].Release != nil {
		t.Fatalf("expected isolated error for broken source, got %+v", results[0])
	}
	if results[1].SourceID != "nsringo-tvkit" || results[1].Err != nil || results[1].Release == nil {
		t.Fatalf("expected healthy source to succeed, got %+v", results[1])
	}
	if results[1].Release.TagName != "v4.0.0" || len(results[1].Release.Assets) != 2 {
		t.Fatalf("unexpected healthy release payload: %+v", results[1].Release)
	}
}

func TestResolveLatestReleaseEmptyAndPrereleaseOnly(t *testing.T) {
	cases := []struct {
		name     string
		releases []GitHubRelease
		wantErr  error
	}{
		{name: "empty", releases: []GitHubRelease{}, wantErr: ErrNoStableRelease},
		{
			name: "prerelease-only",
			releases: []GitHubRelease{
				{TagName: "v1.0.0-beta.1", Prerelease: true, Assets: []GitHubReleaseAsset{{Name: "a.sgmodule"}}},
			},
			wantErr: ErrNoStableRelease,
		},
		{
			name: "draft-only",
			releases: []GitHubRelease{
				{TagName: "v1.0.0", Draft: true, Assets: []GitHubReleaseAsset{{Name: "a.sgmodule"}}},
			},
			wantErr: ErrNoStableRelease,
		},
		{
			name: "no-sgmodule-assets",
			releases: []GitHubRelease{
				{TagName: "v1.0.0", Assets: []GitHubReleaseAsset{{Name: "README.md"}}},
			},
			wantErr: ErrNoSGModuleAssets,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/repos/NSRingo/Empty/releases/latest", func(w http.ResponseWriter, r *http.Request) {
				http.NotFound(w, r)
			})
			mux.HandleFunc("/repos/NSRingo/Empty/releases", func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(tc.releases)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			client := &ReleaseClient{APIBaseURL: srv.URL, HTTPClient: srv.Client()}
			_, err := client.ResolveLatestRelease(context.Background(), SourceConfig{
				SourceID: "empty",
				Adapter:  AdapterGitHubRelease,
				Repo:     "NSRingo/Empty",
				Enabled:  true,
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestResolveLatestReleaseInvalidRepo(t *testing.T) {
	client := &ReleaseClient{}
	for _, repo := range []string{"", "NSRingo", "a/b/c", "../TVKit"} {
		if _, err := client.FetchLatestRelease(context.Background(), repo); err == nil {
			t.Fatalf("expected error for invalid repo %q", repo)
		}
	}
}
