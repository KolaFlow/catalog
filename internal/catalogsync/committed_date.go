package catalogsync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const commitDateBatchSize = 40

func (g *GitHubClient) postGraphQL(query string, variables map[string]any) (map[string]any, error) {
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	payload, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, g.GraphQLURL, bytes.NewReader(payload))
		if reqErr != nil {
			cancel()
			return nil, reqErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", githubAPIUA)
		if g.Token != "" {
			req.Header.Set("Authorization", "Bearer "+g.Token)
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			cancel()
			lastErr = doErr
			time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var doc map[string]any
			if json.Unmarshal(body, &doc) != nil {
				lastErr = fmt.Errorf("invalid graphql response json")
				continue
			}
			return doc, nil
		}
		lastErr = fmt.Errorf("graphql HTTP %d", resp.StatusCode)
		if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 400 {
			return nil, lastErr
		}
		time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
	}
	return nil, lastErr
}

func formatCommitDateOnly(iso string) string {
	iso = strings.TrimSpace(iso)
	if len(iso) < 10 {
		return ""
	}
	day := iso[:10]
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return ""
	}
	return day
}

func extractHistoryDate(doc map[string]any, alias string) string {
	data, _ := doc["data"].(map[string]any)
	repo, _ := data["repository"].(map[string]any)
	ref, _ := repo["ref"].(map[string]any)
	target, _ := ref["target"].(map[string]any)
	hist, _ := target[alias].(map[string]any)
	nodes, _ := hist["nodes"].([]any)
	if len(nodes) == 0 {
		return ""
	}
	node, _ := nodes[0].(map[string]any)
	if node == nil {
		return ""
	}
	s, _ := node["committedDate"].(string)
	return formatCommitDateOnly(s)
}

func enrichSourceCommittedDates(gh *GitHubClient, cfg SourceConfig, targets []commitDateTarget) {
	if gh == nil || gh.GraphQLURL == "" || len(targets) == 0 {
		return
	}
	parts := strings.SplitN(strings.TrimSpace(cfg.Repo), "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return
	}
	branch := strings.TrimSpace(cfg.Branch)
	if branch == "" {
		branch = "main"
	}
	refName := branch
	if !strings.HasPrefix(refName, "refs/") {
		refName = "refs/heads/" + refName
	}

	for start := 0; start < len(targets); start += commitDateBatchSize {
		end := start + commitDateBatchSize
		if end > len(targets) {
			end = len(targets)
		}
		batch := targets[start:end]
		var b strings.Builder
		b.WriteString("query($owner: String!, $name: String!, $ref: String!")
		for i := range batch {
			fmt.Fprintf(&b, ", $p%d: String!", i)
		}
		b.WriteString(") { repository(owner: $owner, name: $name) { ref(qualifiedName: $ref) { target { ... on Commit { ")
		for i := range batch {
			fmt.Fprintf(&b, "h%d: history(first: 1, path: $p%d) { nodes { committedDate } } ", i, i)
		}
		b.WriteString("} } } } }")

		vars := map[string]any{"owner": parts[0], "name": parts[1], "ref": refName}
		for i, t := range batch {
			vars[fmt.Sprintf("p%d", i)] = strings.TrimLeft(strings.ReplaceAll(t.relPath, "\\", "/"), "/")
		}
		doc, err := gh.postGraphQL(b.String(), vars)
		if err != nil {
			continue
		}
		for i, t := range batch {
			if t.rec == nil {
				continue
			}
			if d := extractHistoryDate(doc, fmt.Sprintf("h%d", i)); d != "" {
				t.rec["sourceCommittedAt"] = d
			}
		}
	}
}
