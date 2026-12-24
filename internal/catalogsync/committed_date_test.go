package catalogsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type graphQLMockTransport struct {
	graphqlCalls     int
	lastBatchPathNum int
	failGraphQL      bool
}

func (m *graphQLMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	jsonResp := func(body string) *http.Response {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewBufferString(body)),
		}
	}
	if req.URL.Path == "/repos/o/r/git/trees/main" {
		return jsonResp(`{"sha":"commit1","tree":[{"path":"a.sgmodule","type":"blob","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},{"path":"b.sgmodule","type":"blob","sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]}`), nil
	}
	if strings.HasPrefix(req.URL.Path, "/repos/o/r/git/blobs/") {
		return jsonResp(`{"encoding":"utf-8","content":"#!name=Demo\n#!author=Alice\n[Rule]\nDOMAIN,example.com,DIRECT\n"}`), nil
	}
	if req.URL.Path == "/graphql" {
		m.graphqlCalls++
		if m.failGraphQL {
			return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(bytes.NewBufferString("bad gateway"))}, nil
		}
		raw, _ := io.ReadAll(req.Body)
		var payload struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil || !strings.Contains(payload.Query, "$p0: String!") {
			return jsonResp(`{"errors":[{"message":"bad query"}]}`), nil
		}
		cnt := 0
		for k := range payload.Variables {
			if strings.HasPrefix(k, "p") && k != "p" {
				cnt++
			}
		}
		m.lastBatchPathNum = cnt
		hmap := map[string]any{}
		for k := range payload.Variables {
			if !strings.HasPrefix(k, "p") || k == "p" {
				continue
			}
			idx := strings.TrimPrefix(k, "p")
			if idx == "1" {
				hmap["h"+idx] = map[string]any{"nodes": []any{}}
			} else {
				hmap["h"+idx] = map[string]any{"nodes": []any{map[string]any{"committedDate": "2024-09-09T08:12:00Z"}}}
			}
		}
		out, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"repository": map[string]any{
					"ref": map[string]any{
						"target": hmap,
					},
				},
			},
		})
		return jsonResp(string(out)), nil
	}
	return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewBufferString("{}"))}, nil
}

func TestEnrichSourceCommittedDatesAndCache(t *testing.T) {
	mt := &graphQLMockTransport{}
	gh := &GitHubClient{Token: "tok", GraphQLURL: "https://api.github.com/graphql", Client: &http.Client{Transport: mt}}
	cfg := SourceConfig{SourceID: "demo", Repo: "o/r", Branch: "main", Enabled: true}
	cache := make(BlobCache)

	recs, _, err := fetchSource(gh, cfg, "2026-12-25T00:00:00Z", cache, 2)
	if err != nil {
		t.Fatalf("fetchSource failed: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("expected 2 records, got %d", len(recs))
	}
	byPath := map[string]string{}
	blobByPath := map[string]string{}
	for _, r := range recs {
		mid := fmt.Sprint(r["sourceModuleId"])
		byPath[mid] = fmt.Sprint(r["sourceCommittedAt"])
		blobByPath[mid] = fmt.Sprint(r["blobSha"])
	}
	var dates []string
	for _, r := range recs {
		dates = append(dates, fmt.Sprint(r["sourceCommittedAt"]))
	}
	if mt.graphqlCalls != 1 {
		t.Fatalf("expected 1 graphql batch call, got %d", mt.graphqlCalls)
	}
	foundDate, foundEmpty := false, false
	for _, d := range dates {
		if d == "2024-09-09" {
			foundDate = true
		} else if d == "" {
			foundEmpty = true
		}
	}
	if !foundDate || !foundEmpty {
		t.Fatalf("expected one date and one empty result, got %v", dates)
	}
	for _, b := range blobByPath {
		if len(b) != 40 {
			t.Fatalf("expected full 40-char blobSha, got %q", b)
		}
	}

	// Warm cache: already dated entries are NOT re-queried; only unresolved ones retry.
	mt.lastBatchPathNum = 0
	recs2, _, err := fetchSource(gh, cfg, "2026-12-26T00:00:00Z", cache, 2)
	if err != nil {
		t.Fatalf("warm fetchSource failed: %v", err)
	}
	if mt.graphqlCalls != 2 || mt.lastBatchPathNum != 1 {
		t.Fatalf("expected warm run to query only 1 unresolved path, got calls=%d paths=%d", mt.graphqlCalls, mt.lastBatchPathNum)
	}
	_ = recs2
}

func TestFetchSourceToleratesGraphQLErrors(t *testing.T) {
	mt := &graphQLMockTransport{failGraphQL: true}
	gh := &GitHubClient{Token: "tok", GraphQLURL: "https://api.github.com/graphql", Client: &http.Client{Transport: mt}}
	cfg := SourceConfig{SourceID: "demo", Repo: "o/r", Branch: "main", Enabled: true}
	recs, _, err := fetchSource(gh, cfg, "2026-12-25T00:00:00Z", make(BlobCache), 2)
	if err != nil {
		t.Fatalf("fetchSource must not fail on GraphQL outage: %v", err)
	}
	for _, r := range recs {
		if fmt.Sprint(r["sourceCommittedAt"]) != "" {
			t.Fatalf("expected empty sourceCommittedAt on outage, got %v", r["sourceCommittedAt"])
		}
		if len(fmt.Sprint(r["blobSha"])) != 40 {
			t.Fatalf("expected blobSha still populated, got %v", r["blobSha"])
		}
	}
}

func TestFormatCommitDateOnly(t *testing.T) {
	if formatCommitDateOnly("2024-02-29T23:59:59Z") != "2024-02-29" {
		t.Fatal("valid leap date rejected")
	}
	if formatCommitDateOnly("not-a-date") != "" || formatCommitDateOnly("2024-13-40T00:00:00Z") != "" {
		t.Fatal("invalid date accepted")
	}
}
