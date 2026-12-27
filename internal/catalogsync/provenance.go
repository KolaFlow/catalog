package catalogsync

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const ProvenanceSchemaVersion = 1

var (
	ValidProvenanceStatuses = []string{"verified-author", "unknown", "converted-hold", "aggregate"}
	ValidFormatOrigins      = []string{"native-surge", "converted", "unknown"}
	ValidRiskTags           = []string{"cookie", "credential", "mitm", "script", "unlock"}
)

// LicenseAnnotation captures license metadata for annotation-only provenance tracking.
type LicenseAnnotation struct {
	SPDX   string `json:"spdx"`
	Source string `json:"source"`
	Note   string `json:"note"`
}

// UnmarshalJSON requires explicit presence of spdx, source, and note keys.
func (l *LicenseAnnotation) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("license must be an object: %w", err)
	}
	if raw == nil {
		return fmt.Errorf("license must be an object")
	}
	for _, key := range []string{"spdx", "source", "note"} {
		v, ok := raw[key]
		if !ok {
			return fmt.Errorf("license missing required field %q", key)
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return fmt.Errorf("license.%s must be a string: %w", key, err)
		}
		switch key {
		case "spdx":
			l.SPDX = s
		case "source":
			l.Source = s
		case "note":
			l.Note = s
		}
	}
	return nil
}

// ProvenanceEntry holds provenance, format origin, license, and risk annotations.
type ProvenanceEntry struct {
	ProvenanceStatus string            `json:"provenanceStatus"`
	FormatOrigin     string            `json:"formatOrigin"`
	License          LicenseAnnotation `json:"license"`
	RiskTags         []string          `json:"riskTags"`
	DecisionBasis    string            `json:"decisionBasis"`
	EvidenceURLs     []string          `json:"evidenceUrls,omitempty"`
}

// ProvenanceDoc is the top-level structure of catalog/provenance.json.
type ProvenanceDoc struct {
	SchemaVersion   int                        `json:"schemaVersion"`
	Sources         map[string]ProvenanceEntry `json:"sources"`
	ModuleOverrides map[string]ProvenanceEntry `json:"moduleOverrides"`
}

// LoadProvenance reads and parses a provenance JSON document.
func LoadProvenance(path string) (*ProvenanceDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc ProvenanceDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse provenance %s: %w", path, err)
	}
	return &doc, nil
}

func validateEvidenceURLs(scope string, urls []string) error {
	seen := make(map[string]struct{}, len(urls))
	for i, raw := range urls {
		if raw == "" || strings.TrimSpace(raw) != raw {
			return fmt.Errorf("%s: evidenceUrls[%d] must be trimmed and non-empty", scope, i)
		}
		if len(strings.Fields(raw)) != 1 {
			return fmt.Errorf("%s: evidenceUrls[%d] must not contain whitespace", scope, i)
		}
		if !strings.HasPrefix(raw, "https://") {
			return fmt.Errorf("%s: evidenceUrls[%d] must use https:// scheme", scope, i)
		}
		parsed, err := url.ParseRequestURI(raw)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.Hostname() == "" {
			return fmt.Errorf("%s: evidenceUrls[%d] is not a valid https:// URL", scope, i)
		}
		if port := parsed.Port(); port != "" {
			if _, err := strconv.ParseUint(port, 10, 16); err != nil {
				return fmt.Errorf("%s: evidenceUrls[%d] is not a valid https:// URL", scope, i)
			}
		}
		if _, dup := seen[raw]; dup {
			return fmt.Errorf("%s: duplicate evidenceUrls entry %q", scope, raw)
		}
		seen[raw] = struct{}{}
	}
	return nil
}

func validateProvenanceEntry(scope string, entry ProvenanceEntry, expectedSPDX string) error {
	if !slices.Contains(ValidProvenanceStatuses, entry.ProvenanceStatus) {
		return fmt.Errorf("%s: invalid provenanceStatus %q", scope, entry.ProvenanceStatus)
	}
	if !slices.Contains(ValidFormatOrigins, entry.FormatOrigin) {
		return fmt.Errorf("%s: invalid formatOrigin %q", scope, entry.FormatOrigin)
	}
	if strings.TrimSpace(entry.License.SPDX) == "" {
		return fmt.Errorf("%s: license.spdx must be non-empty", scope)
	}
	if expectedSPDX != "" && entry.License.SPDX != expectedSPDX {
		return fmt.Errorf("%s: license.spdx %q does not match sources.json license %q", scope, entry.License.SPDX, expectedSPDX)
	}
	if entry.RiskTags == nil {
		return fmt.Errorf("%s: riskTags must be a JSON array", scope)
	}
	prev := ""
	for i, tag := range entry.RiskTags {
		if !slices.Contains(ValidRiskTags, tag) {
			return fmt.Errorf("%s: unknown riskTag %q", scope, tag)
		}
		if i > 0 && tag <= prev {
			return fmt.Errorf("%s: riskTags must be sorted and unique (got %q after %q)", scope, tag, prev)
		}
		prev = tag
	}
	if strings.TrimSpace(entry.DecisionBasis) == "" {
		return fmt.Errorf("%s: decisionBasis must be non-empty", scope)
	}
	if err := validateEvidenceURLs(scope, entry.EvidenceURLs); err != nil {
		return err
	}
	if entry.ProvenanceStatus == "converted-hold" {
		if entry.FormatOrigin != "converted" {
			return fmt.Errorf("%s: converted-hold requires formatOrigin \"converted\" (got %q)", scope, entry.FormatOrigin)
		}
		if len(entry.EvidenceURLs) == 0 {
			return fmt.Errorf("%s: converted-hold requires non-empty evidenceUrls", scope)
		}
	}
	return nil
}

// ValidateProvenance checks schema version, 100% source coverage, enums,
// license SPDX parity with sources.json, riskTags invariants, and moduleOverrides keys.
func ValidateProvenance(doc *ProvenanceDoc, sources *SourcesDoc) error {
	if doc == nil {
		return fmt.Errorf("provenance doc is nil")
	}
	if sources == nil {
		return fmt.Errorf("sources doc is nil")
	}
	if doc.SchemaVersion != ProvenanceSchemaVersion {
		return fmt.Errorf("unsupported provenance schemaVersion %d (want %d)", doc.SchemaVersion, ProvenanceSchemaVersion)
	}
	if doc.Sources == nil {
		return fmt.Errorf("provenance sources map is nil")
	}
	if doc.ModuleOverrides == nil {
		return fmt.Errorf("provenance moduleOverrides map is nil")
	}

	expected := make(map[string]SourceConfig, len(sources.Sources))
	for _, s := range sources.Sources {
		if s.SourceID == "" {
			return fmt.Errorf("sources.json contains empty sourceId")
		}
		if _, dup := expected[s.SourceID]; dup {
			return fmt.Errorf("sources.json contains duplicate sourceId %q", s.SourceID)
		}
		expected[s.SourceID] = s
	}

	for sid, srcCfg := range expected {
		entry, ok := doc.Sources[sid]
		if !ok {
			return fmt.Errorf("provenance missing source %q", sid)
		}
		if err := validateProvenanceEntry("sources."+sid, entry, srcCfg.License); err != nil {
			return err
		}
	}

	extra := make([]string, 0)
	for sid := range doc.Sources {
		if _, ok := expected[sid]; !ok {
			extra = append(extra, sid)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return fmt.Errorf("provenance contains unknown sources: %s", strings.Join(extra, ", "))
	}

	overrideKeys := make([]string, 0, len(doc.ModuleOverrides))
	for k := range doc.ModuleOverrides {
		overrideKeys = append(overrideKeys, k)
	}
	sort.Strings(overrideKeys)
	for _, modID := range overrideKeys {
		sid, slug, ok := strings.Cut(modID, ":")
		if !ok || sid == "" || slug == "" || strings.Contains(slug, ":") {
			return fmt.Errorf("moduleOverrides key %q must match <sourceId>:<slug>", modID)
		}
		if _, exists := expected[sid]; !exists {
			return fmt.Errorf("moduleOverrides key %q references unknown source %q", modID, sid)
		}
		if err := validateProvenanceEntry("moduleOverrides."+modID, doc.ModuleOverrides[modID], ""); err != nil {
			return err
		}
	}

	return nil
}
