package catalogsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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
	srv = httptest.NewTLSServer(mux)
	defer srv.Close()

	client := &ReleaseClient{
		APIBaseURL:           srv.URL,
		WebBaseURL:           DefaultGitHubWebBaseURL,
		HTTPClient:           srv.Client(),
		AllowedDownloadHosts: []string{"127.0.0.1"},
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
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered"))
	}))
	defer srv.Close()

	client := &ReleaseClient{
		HTTPClient:           srv.Client(),
		AllowedDownloadHosts: []string{"127.0.0.1"},
	}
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

func TestBuildStableReleaseInstallURLValidationAndEscaping(t *testing.T) {
	for _, bad := range []string{"", "   ", ".", "..", " . ", " .. ", "a/b.sgmodule", `a\b.sgmodule`} {
		if got, err := BuildStableReleaseInstallURL(DefaultGitHubWebBaseURL, "NSRingo/TVKit", bad); err == nil {
			t.Fatalf("expected error for invalid asset name %q, got %q", bad, got)
		}
	}
	got, err := BuildStableReleaseInstallURL(DefaultGitHubWebBaseURL, "NSRingo/TVKit", "iRingo TVKit #1?.sgmodule")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "https://github.com/NSRingo/TVKit/releases/latest/download/iRingo%20TVKit%20%231%3F.sgmodule"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFetchLatestReleaseNon404SkipsFallback(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusBadGateway} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			var listHits atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("/repos/NSRingo/TVKit/releases/latest", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "boom", code)
			})
			mux.HandleFunc("/repos/NSRingo/TVKit/releases", func(w http.ResponseWriter, r *http.Request) {
				listHits.Add(1)
				_ = json.NewEncoder(w).Encode([]GitHubRelease{})
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			client := &ReleaseClient{APIBaseURL: srv.URL, HTTPClient: srv.Client()}
			if _, err := client.FetchLatestRelease(context.Background(), "NSRingo/TVKit"); err == nil {
				t.Fatalf("expected error for HTTP %d", code)
			}
			if listHits.Load() != 0 {
				t.Fatalf("expected /releases fallback to be skipped on HTTP %d, got %d hits", code, listHits.Load())
			}
		})
	}
}

func TestFetchAndVerifyAssetSecurityGuards(t *testing.T) {
	t.Run("rejects_disallowed_initial_host_and_http_scheme", func(t *testing.T) {
		client := &ReleaseClient{}
		for _, badURL := range []string{
			"http://github.com/NSRingo/TVKit/releases/latest/download/a.sgmodule",
			"https://evil.example/a.sgmodule",
			"https://github.com.evil.example/a.sgmodule",
			"https://user:pass@github.com/a.sgmodule",
		} {
			_, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
				Name:               "a.sgmodule",
				BrowserDownloadURL: badURL,
			})
			if err == nil {
				t.Fatalf("expected rejection for %q", badURL)
			}
		}
	})

	t.Run("blocks_redirect_to_disallowed_host", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/payload.sgmodule", http.StatusFound)
		}))
		defer srv.Close()

		client := &ReleaseClient{
			HTTPClient:           srv.Client(),
			AllowedDownloadHosts: []string{"127.0.0.1"},
		}
		_, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "a.sgmodule",
			BrowserDownloadURL: srv.URL + "/start",
		})
		if err == nil || !strings.Contains(err.Error(), "disallowed download host") {
			t.Fatalf("expected disallowed host redirect error, got %v", err)
		}
	})

	t.Run("blocks_https_to_http_downgrade_redirect", func(t *testing.T) {
		httpTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("#!name=insecure\n"))
		}))
		defer httpTarget.Close()

		tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, httpTarget.URL+"/a.sgmodule", http.StatusFound)
		}))
		defer tlsSrv.Close()

		client := &ReleaseClient{
			HTTPClient:           tlsSrv.Client(),
			AllowedDownloadHosts: []string{"127.0.0.1"},
		}
		_, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "a.sgmodule",
			BrowserDownloadURL: tlsSrv.URL + "/start",
		})
		if err == nil || !strings.Contains(err.Error(), "downgrade") {
			t.Fatalf("expected https->http downgrade error, got %v", err)
		}
	})

	t.Run("enforces_max_5_redirect_hops", func(t *testing.T) {
		body := "#!name=ok\n"
		mux := http.NewServeMux()
		mux.HandleFunc("/hop/", func(w http.ResponseWriter, r *http.Request) {
			var n int
			_, _ = fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/hop/"), "%d", &n)
			if n <= 0 {
				_, _ = w.Write([]byte(body))
				return
			}
			http.Redirect(w, r, fmt.Sprintf("/hop/%d", n-1), http.StatusFound)
		})
		srv := httptest.NewTLSServer(mux)
		defer srv.Close()

		client := &ReleaseClient{
			HTTPClient:           srv.Client(),
			AllowedDownloadHosts: []string{"127.0.0.1"},
		}
		// Exactly 5 hops succeeds.
		got, digest, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "a.sgmodule",
			BrowserDownloadURL: srv.URL + "/hop/5",
			AssetDigest:        testSHA256Digest(body),
		})
		if err != nil || string(got) != body || digest != testSHA256Digest(body) {
			t.Fatalf("expected 5-hop redirect to succeed, got len=%d digest=%q err=%v", len(got), digest, err)
		}
		// 6 hops exceeds MaxReleaseRedirects (5) and must fail.
		if _, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "a.sgmodule",
			BrowserDownloadURL: srv.URL + "/hop/6",
		}); err == nil || !strings.Contains(err.Error(), "redirects") {
			t.Fatalf("expected >5 redirects error, got %v", err)
		}
	})

	t.Run("cross_origin_redirect_never_leaks_authorization", func(t *testing.T) {
		var sawAuthHop1, sawAuthHop2 atomic.Bool
		body := "#!name=clean\n"

		target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				sawAuthHop2.Store(true)
			}
			_, _ = w.Write([]byte(body))
		}))
		defer target.Close()

		origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				sawAuthHop1.Store(true)
			}
			http.Redirect(w, r, target.URL+"/final.sgmodule", http.StatusFound)
		}))
		defer origin.Close()

		pool := x509.NewCertPool()
		pool.AddCert(origin.Certificate())
		pool.AddCert(target.Certificate())
		httpClient := &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: pool},
			},
		}

		client := &ReleaseClient{
			Token:                "ghp_super_secret_token",
			HTTPClient:           httpClient,
			AllowedDownloadHosts: []string{"127.0.0.1"},
		}
		got, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "a.sgmodule",
			BrowserDownloadURL: origin.URL + "/start",
		})
		if err != nil || string(got) != body {
			t.Fatalf("unexpected download result: err=%v body=%q", err, string(got))
		}
		if sawAuthHop1.Load() || sawAuthHop2.Load() {
			t.Fatalf("Authorization leaked: hop1=%v hop2=%v", sawAuthHop1.Load(), sawAuthHop2.Load())
		}

		// Also verify CheckRedirect unconditionally strips Authorization if already present on req.
		dc := client.downloadHTTPClient()
		nextURL, _ := url.Parse(target.URL + "/final.sgmodule")
		prevURL, _ := url.Parse(origin.URL + "/start")
		nextReq := &http.Request{URL: nextURL, Header: http.Header{"Authorization": []string{"Bearer secret"}}}
		prevReq := &http.Request{URL: prevURL}
		if err := dc.CheckRedirect(nextReq, []*http.Request{prevReq}); err != nil {
			t.Fatalf("CheckRedirect unexpectedly failed: %v", err)
		}
		if nextReq.Header.Get("Authorization") != "" {
			t.Fatalf("expected CheckRedirect to strip Authorization, got %q", nextReq.Header.Get("Authorization"))
		}
	})

	t.Run("rejects_oversized_asset_and_non_2xx", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/huge", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte("a"), MaxReleaseAssetBytes+1))
		})
		mux.HandleFunc("/error", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "unavailable", http.StatusBadGateway)
		})
		srv := httptest.NewTLSServer(mux)
		defer srv.Close()

		client := &ReleaseClient{
			HTTPClient:           srv.Client(),
			AllowedDownloadHosts: []string{"127.0.0.1"},
		}
		if _, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "huge.sgmodule",
			BrowserDownloadURL: srv.URL + "/huge",
		}); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("expected oversized asset error, got %v", err)
		}
		if _, _, err := client.FetchAndVerifyAsset(context.Background(), ResolvedReleaseAsset{
			Name:               "err.sgmodule",
			BrowserDownloadURL: srv.URL + "/error",
		}); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
			t.Fatalf("expected HTTP 502 error, got %v", err)
		}
	})
}

func TestBuildSnapshotGitHubReleaseEndToEndAndIsolation(t *testing.T) {
	tvkitContent := "#!name=iRingo: TVKit\n#!desc=Apple TV enhancement\n#!version=4.0.0\n#!author=NSRingo\n[MITM]\nhostname = %APPEND% tv.apple.com\n"
	tvkitDigest := testSHA256Digest(tvkitContent)

	var srv *httptest.Server
	var failTVKit atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/NSRingo/TVKit/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if failTVKit.Load() {
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(GitHubRelease{
			TagName:     "v4.0.0",
			Name:        "v4.0.0",
			PublishedAt: "2026-12-11T00:00:00Z",
			HTMLURL:     "https://github.com/NSRingo/TVKit/releases/tag/v4.0.0",
			Assets: []GitHubReleaseAsset{
				{
					Name:               "iRingo.TVKit.sgmodule",
					Size:               int64(len(tvkitContent)),
					BrowserDownloadURL: srv.URL + "/download/iRingo.TVKit.sgmodule",
					Digest:             tvkitDigest,
				},
			},
		})
	})
	mux.HandleFunc("/repos/NSRingo/Broken/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream failure", http.StatusBadGateway)
	})
	mux.HandleFunc("/download/iRingo.TVKit.sgmodule", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(tvkitContent))
	})
	srv = httptest.NewTLSServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	taxonomyPath := filepath.Join(dir, "taxonomy.json")
	taxDoc := map[string]any{
		"version":     "1.0.0",
		"categories":  []any{map[string]any{"id": "uncategorized", "name": "未分类"}},
		"sourceTypes": []any{map[string]any{"id": "third_party", "name": "第三方"}},
		"legacyMappings": map[string]any{
			"categories": map[string]any{},
		},
	}
	taxBytes, err := json.Marshal(taxDoc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(taxonomyPath, taxBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	sourcesPath := filepath.Join(dir, "sources.json")
	writeSources := func(srcs ...SourceConfig) {
		t.Helper()
		raw, err := json.Marshal(SourcesDoc{SchemaVersion: 1, Sources: srcs})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sourcesPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	tvkitCfg := SourceConfig{
		SourceID:   "nsringo-tvkit",
		SourceType: "third_party",
		Adapter:    AdapterGitHubRelease,
		Name:       "NSRingo · TVKit",
		Repo:       "NSRingo/TVKit",
		Enabled:    true,
		MinModules: 1,
	}
	brokenCfg := SourceConfig{
		SourceID:   "nsringo-broken",
		SourceType: "third_party",
		Adapter:    AdapterGitHubRelease,
		Name:       "NSRingo · Broken",
		Repo:       "NSRingo/Broken",
		Enabled:    true,
		MinModules: 1,
	}
	relClient := &ReleaseClient{
		APIBaseURL:           srv.URL,
		WebBaseURL:           DefaultGitHubWebBaseURL,
		HTTPClient:           srv.Client(),
		AllowedDownloadHosts: []string{"127.0.0.1"},
	}

	// Run 1: healthy github-release + unseen failing github-release source (isolated).
	writeSources(tvkitCfg, brokenCfg)
	out1 := filepath.Join(dir, "snap1")
	idx1, err := BuildSnapshot(BuildOptions{
		TaxonomyPath:  taxonomyPath,
		SourcesPath:   sourcesPath,
		OutDir:        out1,
		ReleaseClient: relClient,
	})
	if err != nil {
		t.Fatalf("BuildSnapshot failed: %v", err)
	}
	if _, err := VerifySnapshot(out1); err != nil {
		t.Fatalf("VerifySnapshot failed: %v", err)
	}
	if idx1.Inputs["nsringo-tvkit"] != "v4.0.0" {
		t.Fatalf("inputs[nsringo-tvkit] = %q, want v4.0.0", idx1.Inputs["nsringo-tvkit"])
	}
	if !slices.Equal(idx1.Summary.IsolatedSources, []string{"nsringo-broken"}) {
		t.Fatalf("expected nsringo-broken isolated, got %+v", idx1.Summary.IsolatedSources)
	}
	if len(idx1.Summary.FallbackSources) != 0 {
		t.Fatalf("expected no fallback sources, got %+v", idx1.Summary.FallbackSources)
	}
	if len(idx1.Shards) != 1 || idx1.Shards[0].SourceRef != "v4.0.0" || idx1.Shards[0].Count != 1 {
		t.Fatalf("unexpected shards: %+v", idx1.Shards)
	}

	shardRaw, err := os.ReadFile(filepath.Join(out1, idx1.Shards[0].File))
	if err != nil {
		t.Fatal(err)
	}
	var shard struct {
		Fields []string `json:"fields"`
		Rows   [][]any  `json:"rows"`
	}
	if err := json.Unmarshal(shardRaw, &shard); err != nil {
		t.Fatal(err)
	}
	fieldVal := func(name string) any {
		return shard.Rows[0][slices.Index(shard.Fields, name)]
	}
	wantInstallURL := "https://github.com/NSRingo/TVKit/releases/latest/download/iRingo.TVKit.sgmodule"
	if got := fmt.Sprint(fieldVal("rawUrl")); got != wantInstallURL {
		t.Fatalf("rawUrl = %q, want %q", got, wantInstallURL)
	}
	if got := fmt.Sprint(fieldVal("blobSha")); got != tvkitDigest {
		t.Fatalf("blobSha = %q, want %q", got, tvkitDigest)
	}
	if got := fmt.Sprint(fieldVal("canonicalUrl")); got != "https://github.com/NSRingo/TVKit/releases/tag/v4.0.0" {
		t.Fatalf("canonicalUrl = %q", got)
	}
	if got := fmt.Sprint(fieldVal("name")); got != "iRingo: TVKit" {
		t.Fatalf("name = %q, want parsed header name", got)
	}
	if got := fmt.Sprint(fieldVal("sourceCommittedAt")); got != "2026-12-11T00:00:00Z" {
		t.Fatalf("sourceCommittedAt = %q", got)
	}

	// Run 2: previously healthy github-release source fails -> falls back to previous shard.
	writeSources(tvkitCfg)
	failTVKit.Store(true)
	out2 := filepath.Join(dir, "snap2")
	idx2, err := BuildSnapshot(BuildOptions{
		TaxonomyPath:  taxonomyPath,
		SourcesPath:   sourcesPath,
		OutDir:        out2,
		PreviousDir:   out1,
		ReleaseClient: relClient,
	})
	if err != nil {
		t.Fatalf("BuildSnapshot fallback failed: %v", err)
	}
	if _, err := VerifySnapshot(out2); err != nil {
		t.Fatalf("VerifySnapshot fallback failed: %v", err)
	}
	if !slices.Equal(idx2.Summary.FallbackSources, []string{"nsringo-tvkit"}) {
		t.Fatalf("expected nsringo-tvkit fallback, got %+v", idx2.Summary)
	}
	if idx2.Inputs["nsringo-tvkit"] != "v4.0.0" {
		t.Fatalf("fallback inputs ref = %q, want v4.0.0", idx2.Inputs["nsringo-tvkit"])
	}
}
