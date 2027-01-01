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
	"reflect"
	"strings"
	"sync"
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
	PrevOutFile string // optional previous ruleset-index.json for semantic diff gating
	StatusFile  string
	Workers     int // bounded worker pool size (default 8)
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

func sameSemantics(a, b IndexEntry) bool {
	return a.ID == b.ID &&
		a.SourceID == b.SourceID &&
		a.SourceName == b.SourceName &&
		a.License == b.License &&
		a.Name == b.Name &&
		a.Category == b.Category &&
		a.Format == b.Format &&
		a.URL == b.URL &&
		a.Status == b.Status &&
		a.Lines == b.Lines &&
		((len(a.Types) == 0 && len(b.Types) == 0) || reflect.DeepEqual(a.Types, b.Types))
}

func defaultClient() *http.Client {
	return &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     60 * time.Second,
		},
	}
}

type rulesetJob struct {
	index int
	group SourceGroup
	rs    SourceItem
}

// Run fetches metadata concurrently for all enabled ruleset sources, preserves
// timestamps for semantically unchanged entries (eliminating timestamp-only
// commits), writes OutFile, and updates StatusFile's ruleset slice.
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
		client = defaultClient()
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 8
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	var prevDoc *IndexDoc
	prevByID := make(map[string]IndexEntry)
	if opts.PrevOutFile != "" {
		if prevRaw, err := os.ReadFile(opts.PrevOutFile); err == nil {
			var p IndexDoc
			if json.Unmarshal(prevRaw, &p) == nil {
				prevDoc = &p
				for _, e := range p.Rulesets {
					prevByID[e.ID] = e
				}
			}
		}
	}

	var jobs []rulesetJob
	sourcesCount := 0
	for _, group := range srcDoc.Sources {
		if !group.Enabled {
			continue
		}
		sourcesCount++
		for _, rs := range group.Rulesets {
			jobs = append(jobs, rulesetJob{index: len(jobs), group: group, rs: rs})
		}
	}

	entries := make([]IndexEntry, len(jobs))
	jobCh := make(chan rulesetJob, len(jobs))
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	var wg sync.WaitGroup
	nWorkers := min(workers, max(len(jobs), 1))
	for range nWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobCh {
				entry := IndexEntry{
					ID:         j.rs.ID,
					SourceID:   j.group.SourceID,
					SourceName: j.group.Name,
					License:    j.group.License,
					Name:       j.rs.Name,
					Category:   j.rs.Category,
					Format:     j.rs.Format,
					URL:        j.rs.URL,
					CheckedAt:  now,
				}
				req, reqErr := http.NewRequest(http.MethodGet, j.rs.URL, nil)
				if reqErr == nil {
					req.Header.Set("User-Agent", userAgent)
					if resp, doErr := client.Do(req); doErr == nil {
						body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
						_ = resp.Body.Close()
						entry.Status = resp.StatusCode
						if resp.StatusCode >= 200 && resp.StatusCode < 300 {
							lines, types := Summarise(j.rs.Format, string(body))
							entry.Lines = lines
							entry.Types = types
						}
					}
				}
				entries[j.index] = entry
			}
		}()
	}
	wg.Wait()

	okCount := 0
	anyChanged := prevDoc == nil || len(entries) != len(prevDoc.Rulesets) || sourcesCount != prevDoc.TotalSources
	for i := range entries {
		if entries[i].Status >= 200 && entries[i].Status < 300 {
			okCount++
		}
		if prev, ok := prevByID[entries[i].ID]; ok && sameSemantics(prev, entries[i]) {
			entries[i].CheckedAt = prev.CheckedAt
		} else {
			anyChanged = true
		}
	}

	genAt := now
	if !anyChanged && prevDoc != nil && prevDoc.GeneratedAt != "" {
		genAt = prevDoc.GeneratedAt
	}

	doc := &IndexDoc{
		SchemaVersion: 1,
		GeneratedAt:   genAt,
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
			"lastSuccessAt": genAt,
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

	fmt.Printf("Indexed %d rulesets (%d ok) across %d sources (semanticChanged=%v)\n",
		len(entries), okCount, sourcesCount, anyChanged)
	return doc, nil
}
