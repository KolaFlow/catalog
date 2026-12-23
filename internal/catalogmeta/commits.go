package catalogmeta

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	githubCommitUA      = "KolaFlow-catalog-commits/1.0 (+https://github.com/KolaFlow/catalog)"
	maxCommitMessageLen = 160
)

// CommitInfo holds the author's latest commit metadata for a single module file.
type CommitInfo struct {
	Date    string
	Message string
	URL     string
}

// ParseRawGitHubURL extracts (owner/repo, branch, path) from a raw.githubusercontent.com URL.
func ParseRawGitHubURL(rawURL string) (repo, branch, filePath string, ok bool) {
	const prefix = "https://raw.githubusercontent.com/"
	if !strings.HasPrefix(rawURL, prefix) {
		return "", "", "", false
	}
	rest := strings.TrimPrefix(rawURL, prefix)
	parts := strings.SplitN(rest, "/", 4)
	if len(parts) < 4 {
		return "", "", "", false
	}
	owner, name := parts[0], parts[1]
	if owner == "" || name == "" || parts[2] == "" || parts[3] == "" {
		return "", "", "", false
	}
	b, err := url.PathUnescape(parts[2])
	if err != nil {
		b = parts[2]
	}
	fp, err := url.PathUnescape(parts[3])
	if err != nil {
		fp = parts[3]
	}
	return owner + "/" + name, b, fp, true
}

// FetchLatestCommit retrieves the latest commit touching filePath on branch in repo.
func FetchLatestCommit(client *http.Client, token, apiBase, repo, branch, filePath string) (CommitInfo, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	q := url.Values{}
	q.Set("sha", branch)
	q.Set("path", filePath)
	q.Set("per_page", "1")
	endpoint := fmt.Sprintf("%s/repos/%s/commits?%s", strings.TrimRight(apiBase, "/"), repo, q.Encode())

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return CommitInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", githubCommitUA)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return CommitInfo{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CommitInfo{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return CommitInfo{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var items []struct {
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message   string `json:"message"`
			Committer struct {
				Date string `json:"date"`
			} `json:"committer"`
			Author struct {
				Date string `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	if err := json.Unmarshal(body, &items); err != nil {
		return CommitInfo{}, err
	}
	if len(items) == 0 {
		return CommitInfo{}, nil
	}
	it := items[0]
	date := it.Commit.Committer.Date
	if date == "" {
		date = it.Commit.Author.Date
	}
	msg := strings.TrimSpace(strings.SplitN(strings.ReplaceAll(it.Commit.Message, "\r\n", "\n"), "\n", 2)[0])
	if r := []rune(msg); len(r) > maxCommitMessageLen {
		msg = string(r[:maxCommitMessageLen]) + "…"
	}
	return CommitInfo{
		Date:    date,
		Message: msg,
		URL:     it.HTMLURL,
	}, nil
}

// EnrichChangelogCommits fills commitDate / commitMessage / commitUrl / updatedAt
// for up to maxLookups recent added/updated events that are missing commitDate.
func EnrichChangelogCommits(changelogPath, token string, maxLookups int, client *http.Client) (int, error) {
	if maxLookups <= 0 {
		maxLookups = 40
	}
	raw, err := os.ReadFile(changelogPath)
	if err != nil {
		return 0, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0, err
	}
	events, ok := doc["events"].([]any)
	if !ok {
		return 0, nil
	}

	enriched := 0
	lookups := 0
	for _, rawEv := range events {
		if lookups >= maxLookups {
			break
		}
		ev, ok := rawEv.(map[string]any)
		if !ok {
			continue
		}
		kind := strVal(ev, "kind")
		if kind != "added" && kind != "updated" {
			continue
		}
		if strVal(ev, "commitDate") != "" {
			continue
		}
		rawURL := strVal(ev, "rawUrl")
		repo, branch, fp, ok := ParseRawGitHubURL(rawURL)
		if !ok {
			continue
		}
		lookups++
		info, err := FetchLatestCommit(client, token, "", repo, branch, fp)
		if err != nil || info.Date == "" {
			continue
		}
		ev["commitDate"] = info.Date
		if strVal(ev, "updatedAt") == "" {
			ev["updatedAt"] = info.Date
		}
		if info.Message != "" {
			ev["commitMessage"] = info.Message
		}
		if info.URL != "" {
			ev["commitUrl"] = info.URL
		}
		enriched++
	}

	if enriched > 0 {
		if err := writeJSON(changelogPath, doc); err != nil {
			return enriched, err
		}
	}
	return enriched, nil
}
