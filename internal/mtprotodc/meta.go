package mtprotodc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Meta is written to dc/meta.json (replaces inline Python in mtproto-dc-publish.yml).
type Meta struct {
	Source          string `json:"source"`
	Generator       string `json:"generator"`
	GeneratorCommit string `json:"generator_commit"`
	NormalizedBy    string `json:"normalized_by"`
	PublishedAt     string `json:"published_at"`
	ConfigDate      int64  `json:"config_date"`
	Endpoints       int    `json:"endpoints"`
	IPv4            int    `json:"ipv4"`
	IPv6            int    `json:"ipv6"`
	Repository      string `json:"repository"`
	Run             string `json:"run"`
}

// MetaOptions configures BuildMeta.
type MetaOptions struct {
	GeneratorCommit string
	Repository      string
	RunID           string
	Now             time.Time
}

// SemanticEqual compares two normalized DC configs ignoring volatile Date and
// Expires timestamps returned by Telegram help.getConfig.
func SemanticEqual(a, b Config) bool {
	if a.ThisDC != b.ThisDC || a.Version != b.Version {
		return false
	}
	return slices.Equal(a.Options, b.Options)
}

// BuildMeta builds dc/meta.json metadata for cfg.
func BuildMeta(cfg Config, opts MetaOptions) Meta {
	ipv4, ipv6 := 0, 0
	for _, opt := range cfg.Options {
		if strings.Contains(opt.IP, ":") {
			ipv6++
		} else {
			ipv4++
		}
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	runURL := ""
	if opts.Repository != "" && opts.RunID != "" {
		runURL = "https://github.com/" + opts.Repository + "/actions/runs/" + opts.RunID
	}
	return Meta{
		Source:          "https://core.telegram.org/method/help.getConfig",
		Generator:       "surge-networks/MTProtoDCConfigGenerator",
		GeneratorCommit: opts.GeneratorCommit,
		NormalizedBy:    "KolaFlow/catalog (feeds normalize-dc)",
		PublishedAt:     now.UTC().Truncate(time.Second).Format(time.RFC3339),
		ConfigDate:      cfg.Date,
		Endpoints:       len(cfg.Options),
		IPv4:            ipv4,
		IPv6:            ipv6,
		Repository:      opts.Repository,
		Run:             runURL,
	}
}

// WriteMeta serializes Meta as indented UTF-8 JSON with trailing newline.
func WriteMeta(path string, meta Meta) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(meta); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(buf.String()), 0o644)
}
