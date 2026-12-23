package surgelog

import (
	"encoding/json"
	"regexp"
	"strings"
)

// BetaIndexEntry is one structured entry parsed from surge-logs/beta.md.
type BetaIndexEntry struct {
	ID       string   `json:"id"`
	Date     string   `json:"date"`
	Title    string   `json:"title"`
	Platform string   `json:"platform,omitempty"`
	Items    []string `json:"items"`
}

// BetaIndexDoc is the structured JSON export of surge-logs/beta.md.
type BetaIndexDoc struct {
	SchemaVersion int              `json:"schemaVersion"`
	LastSeen      int              `json:"lastSeen"`
	Count         int              `json:"count"`
	Entries       []BetaIndexEntry `json:"entries"`
}

var (
	betaHeadingRe = regexp.MustCompile(`^## (SurgeTestFlightFeed/[0-9]+)\s*·\s*(.+)$`)
	betaBoldRe    = regexp.MustCompile(`^\*\*(.+)\*\*$`)
)

// BuildBetaIndex parses surge-logs/beta.md into a structured BetaIndexDoc (newest first).
func BuildBetaIndex(markdown string) (BetaIndexDoc, error) {
	lastSeen, err := ParseBetaLastSeen(markdown)
	if err != nil {
		lastSeen = 0
	}
	var entries []BetaIndexEntry
	var cur *BetaIndexEntry
	hasTitle := false

	flush := func() {
		if cur != nil {
			if cur.Items == nil {
				cur.Items = []string{}
			}
			entries = append(entries, *cur)
			cur = nil
		}
	}

	for raw := range strings.SplitSeq(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if m := betaHeadingRe.FindStringSubmatch(line); m != nil {
			flush()
			cur = &BetaIndexEntry{ID: m[1], Date: strings.TrimSpace(m[2])}
			hasTitle = false
			continue
		}
		if cur == nil || line == "" {
			continue
		}
		if m := betaBoldRe.FindStringSubmatch(line); m != nil {
			if !hasTitle {
				cur.Title = strings.TrimSpace(m[1])
				hasTitle = true
			} else if cur.Platform == "" {
				cur.Platform = strings.TrimSpace(m[1])
			}
			continue
		}
		if strings.HasPrefix(line, "- ") {
			cur.Items = append(cur.Items, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
		}
	}
	flush()

	// Reverse so newest entry comes first.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return BetaIndexDoc{
		SchemaVersion: 1,
		LastSeen:      lastSeen,
		Count:         len(entries),
		Entries:       entries,
	}, nil
}

// MarshalBetaIndexJSON encodes BuildBetaIndex output as pretty JSON.
func MarshalBetaIndexJSON(markdown string) ([]byte, error) {
	doc, err := BuildBetaIndex(markdown)
	if err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
