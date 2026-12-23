// Package rulesetsync builds a pure-metadata index of public Surge rulesets
// (S4 pilot: SukkaW/Surge and Loyalsoldier/surge-rules).
// It never mirrors rule contents to disk.
package rulesetsync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const userAgent = "KolaFlow-ruleset-sync/1.0 (+https://github.com/KolaFlow/catalog)"

// SourceItem defines one ruleset entry inside rulesets/sources.json.
type SourceItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Format   string `json:"format"`
	URL      string `json:"url"`
}

// SourceGroup defines one upstream ruleset provider.
type SourceGroup struct {
	SourceID string       `json:"sourceId"`
	Name     string       `json:"name"`
	License  string       `json:"license"`
	Homepage string       `json:"homepage"`
	Enabled  bool         `json:"enabled"`
	Rulesets []SourceItem `json:"rulesets"`
}

// SourcesDoc is the top-level structure of rulesets/sources.json.
type SourcesDoc struct {
	SchemaVersion int           `json:"schemaVersion"`
	Sources       []SourceGroup `json:"sources"`
}

// IndexEntry is a single pure-metadata ruleset record.
type IndexEntry struct {
	ID         string         `json:"id"`
	SourceID   string         `json:"sourceId"`
	SourceName string         `json:"sourceName"`
	License    string         `json:"license"`
	Name       string         `json:"name"`
	Category   string         `json:"category"`
	Format     string         `json:"format"`
	URL        string         `json:"url"`
	Status     int            `json:"status"`
	Lines      int            `json:"lines"`
	Types      map[string]int `json:"types,omitempty"`
	CheckedAt  string         `json:"checkedAt"`
}

// IndexDoc is written to rulesets/dist/ruleset-index.json.
type IndexDoc struct {
	SchemaVersion int          `json:"schemaVersion"`
	GeneratedAt   string       `json:"generatedAt"`
	TotalSources  int          `json:"totalSources"`
	TotalRulesets int          `json:"totalRulesets"`
	OKCount       int          `json:"okCount"`
	Rulesets      []IndexEntry `json:"rulesets"`
}

// Options configures Run.
type Options struct {
	SourcesPath string
	OutFile     string
	StatusFile  string
	Client      *http.Client
}

// Summarise counts non-comment lines and rule type prefixes without keeping text.
func Summarise(format, text string) (int, map[string]int) {
	lines := 0
	types := make(map[string]int)
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		lines++
		if format == "DOMAIN-SET" {
			types["DOMAIN-SET"]++
		} else {
			prefix := strings.ToUpper(strings.TrimSpace(strings.SplitN(line, ",", 2)[0]))
			if prefix != "" && len(prefix) <= 32 {
				types[prefix]++
			}
		}
	}
	return lines, types
}

// Run fetches metadata for all enabled ruleset sources, writes OutFile, and updates StatusFile's ruleset slice.
func Run(opts Options) (*IndexDoc, error) {
	raw, err := os.ReadFile(opts.SourcesPath)
	if err != nil {
		return nil, err
	}
	var srcDoc SourcesDoc
	if err := json.Unmarshal(raw, &srcDoc); err != nil {
		return nil, err
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	var entries []IndexEntry
	sourcesCount := 0
	okCount := 0

	for _, group := range srcDoc.Sources {
		if !group.Enabled {
			continue
		}
		sourcesCount++
		for _, rs := range group.Rulesets {
			entry := IndexEntry{
				ID:         rs.ID,
				SourceID:   group.SourceID,
				SourceName: group.Name,
				License:    group.License,
				Name:       rs.Name,
				Category:   rs.Category,
				Format:     rs.Format,
				URL:        rs.URL,
				CheckedAt:  now,
			}
			req, reqErr := http.NewRequest(http.MethodGet, rs.URL, nil)
			if reqErr == nil {
				req.Header.Set("User-Agent", userAgent)
				if resp, doErr := client.Do(req); doErr == nil {
					body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
					_ = resp.Body.Close()
					entry.Status = resp.StatusCode
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						lines, types := Summarise(rs.Format, string(body))
						entry.Lines = lines
						entry.Types = types
						okCount++
					}
				}
			}
			entries = append(entries, entry)
		}
	}

	doc := &IndexDoc{
		SchemaVersion: 1,
		GeneratedAt:   now,
		TotalSources:  sourcesCount,
		TotalRulesets: len(entries),
		OKCount:       okCount,
		Rulesets:      entries,
	}

	if opts.OutFile != "" {
		if err := os.MkdirAll(filepath.Dir(opts.OutFile), 0o755); err != nil {
			return nil, err
		}
		outBytes, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(opts.OutFile, append(outBytes, '\n'), 0o644); err != nil {
			return nil, err
		}
	}

	if opts.StatusFile != "" {
		status := map[string]any{"schemaVersion": 1}
		if prev, err := os.ReadFile(opts.StatusFile); err == nil {
			_ = json.Unmarshal(prev, &status)
		}
		status["schemaVersion"] = 1
		status["ruleset"] = map[string]any{
			"lastSuccessAt": now,
			"totalSources":  sourcesCount,
			"totalRulesets": len(entries),
			"okCount":       okCount,
		}
		if err := os.MkdirAll(filepath.Dir(opts.StatusFile), 0o755); err != nil {
			return nil, err
		}
		stBytes, err := json.MarshalIndent(status, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(opts.StatusFile, append(stBytes, '\n'), 0o644); err != nil {
			return nil, err
		}
	}

	fmt.Printf("Indexed %d rulesets (%d ok) across %d sources\n", len(entries), okCount, sourcesCount)
	return doc, nil
}
