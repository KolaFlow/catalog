package catalogsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadSourcesForTest(t *testing.T, path string) *SourcesDoc {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read sources %s: %v", path, err)
	}
	var doc SourcesDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse sources %s: %v", path, err)
	}
	return &doc
}

func cloneProvenance(t *testing.T, src *ProvenanceDoc) *ProvenanceDoc {
	t.Helper()
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal provenance: %v", err)
	}
	var cp ProvenanceDoc
	if err := json.Unmarshal(raw, &cp); err != nil {
		t.Fatalf("unmarshal provenance copy: %v", err)
	}
	return &cp
}

func TestRealCatalogProvenanceValid(t *testing.T) {
	root := filepath.Join("..", "..")
	sources := loadSourcesForTest(t, filepath.Join(root, "catalog", "sources.json"))
	prov, err := LoadProvenance(filepath.Join(root, "catalog", "provenance.json"))
	if err != nil {
		t.Fatalf("LoadProvenance failed: %v", err)
	}
	if err := ValidateProvenance(prov, sources); err != nil {
		t.Fatalf("ValidateProvenance failed on real catalog: %v", err)
	}
	if len(prov.Sources) != len(sources.Sources) {
		t.Fatalf("source count mismatch: got %d, want %d", len(prov.Sources), len(sources.Sources))
	}

	aliases, err := LoadAliases(filepath.Join(root, "catalog", "aliases.json"))
	if err != nil {
		t.Fatalf("LoadAliases failed: %v", err)
	}
	heldSources := make(map[string]struct{})
	for sid, entry := range prov.Sources {
		if entry.ProvenanceStatus == "converted-hold" {
			heldSources[sid] = struct{}{}
		}
	}
	heldOverrides := 0
	for modID, entry := range prov.ModuleOverrides {
		if entry.ProvenanceStatus == "converted-hold" {
			heldOverrides++
			if len(entry.EvidenceURLs) == 0 {
				t.Fatalf("converted-hold override %q missing evidenceUrls", modID)
			}
		}
	}
	if heldOverrides < 33 {
		t.Fatalf("expected at least 33 converted-hold overrides, got %d", heldOverrides)
	}
	isHeld := func(modID string) bool {
		if entry, ok := prov.ModuleOverrides[modID]; ok {
			return entry.ProvenanceStatus == "converted-hold"
		}
		sid, _, _ := strings.Cut(modID, ":")
		_, ok := heldSources[sid]
		return ok
	}
	for _, a := range aliases.Aliases {
		if a.Status != "active" {
			continue
		}
		if isHeld(a.OldID) {
			t.Fatalf("active alias oldId %q collides with converted-hold", a.OldID)
		}
		if isHeld(a.CanonicalID) {
			t.Fatalf("active alias canonicalId %q collides with converted-hold", a.CanonicalID)
		}
	}
}

func TestValidateProvenanceRejectsInvalidCases(t *testing.T) {
	sources := &SourcesDoc{
		SchemaVersion: 1,
		Sources: []SourceConfig{
			{SourceID: "alpha", License: "MIT"},
			{SourceID: "beta", License: "NONE"},
		},
	}
	base := &ProvenanceDoc{
		SchemaVersion: 1,
		Sources: map[string]ProvenanceEntry{
			"alpha": {
				ProvenanceStatus: "verified-author",
				FormatOrigin:     "native-surge",
				License:          LicenseAnnotation{SPDX: "MIT", Source: "https://example.com/alpha", Note: "ok"},
				RiskTags:         []string{"mitm", "script"},
				DecisionBasis:    "single author",
			},
			"beta": {
				ProvenanceStatus: "unknown",
				FormatOrigin:     "unknown",
				License:          LicenseAnnotation{SPDX: "NONE", Source: "", Note: "annotation only"},
				RiskTags:         []string{},
				DecisionBasis:    "unverified",
			},
		},
		ModuleOverrides: map[string]ProvenanceEntry{},
	}

	if err := ValidateProvenance(base, sources); err != nil {
		t.Fatalf("expected valid baseline doc, got: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(d *ProvenanceDoc)
		want   string
	}{
		{
			name:   "bad schemaVersion",
			mutate: func(d *ProvenanceDoc) { d.SchemaVersion = 2 },
			want:   "schemaVersion",
		},
		{
			name:   "invalid provenanceStatus",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.ProvenanceStatus = "trusted"; d.Sources["alpha"] = e },
			want:   "provenanceStatus",
		},
		{
			name:   "invalid formatOrigin",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.FormatOrigin = "loon"; d.Sources["alpha"] = e },
			want:   "formatOrigin",
		},
		{
			name:   "spdx mismatch",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.License.SPDX = "Apache-2.0"; d.Sources["alpha"] = e },
			want:   "does not match",
		},
		{
			name:   "empty spdx",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.License.SPDX = ""; d.Sources["alpha"] = e },
			want:   "non-empty",
		},
		{
			name:   "missing source",
			mutate: func(d *ProvenanceDoc) { delete(d.Sources, "beta") },
			want:   "missing source",
		},
		{
			name: "extra unknown source",
			mutate: func(d *ProvenanceDoc) {
				d.Sources["gamma"] = d.Sources["beta"]
			},
			want: "unknown sources",
		},
		{
			name:   "unknown riskTag",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.RiskTags = []string{"mitm", "ads"}; d.Sources["alpha"] = e },
			want:   "unknown riskTag",
		},
		{
			name:   "unsorted riskTags",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.RiskTags = []string{"script", "mitm"}; d.Sources["alpha"] = e },
			want:   "sorted and unique",
		},
		{
			name:   "duplicate riskTags",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.RiskTags = []string{"mitm", "mitm"}; d.Sources["alpha"] = e },
			want:   "sorted and unique",
		},
		{
			name: "bad moduleOverrides format",
			mutate: func(d *ProvenanceDoc) {
				d.ModuleOverrides["no-colon"] = d.Sources["alpha"]
			},
			want: "<sourceId>:<slug>",
		},
		{
			name: "moduleOverrides unknown source",
			mutate: func(d *ProvenanceDoc) {
				d.ModuleOverrides["ghost:mod1"] = d.Sources["alpha"]
			},
			want: "unknown source",
		},
		{
			name: "moduleOverrides invalid enum",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["alpha"]
				e.ProvenanceStatus = "bad"
				d.ModuleOverrides["alpha:mod1"] = e
			},
			want: "provenanceStatus",
		},
		{
			name: "moduleOverrides extra colon",
			mutate: func(d *ProvenanceDoc) {
				d.ModuleOverrides["alpha:sub:mod"] = d.Sources["alpha"]
			},
			want: "<sourceId>:<slug>",
		},
		{
			name:   "nil moduleOverrides",
			mutate: func(d *ProvenanceDoc) { d.ModuleOverrides = nil },
			want:   "moduleOverrides",
		},
		{
			name:   "empty decisionBasis",
			mutate: func(d *ProvenanceDoc) { e := d.Sources["alpha"]; e.DecisionBasis = "  "; d.Sources["alpha"] = e },
			want:   "decisionBasis",
		},
		{
			name: "converted-hold missing evidenceUrls",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.ProvenanceStatus = "converted-hold"
				e.FormatOrigin = "converted"
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "evidenceUrls",
		},
		{
			name: "converted-hold wrong formatOrigin",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.ProvenanceStatus = "converted-hold"
				e.FormatOrigin = "unknown"
				e.EvidenceURLs = []string{"https://example.com/a.plugin"}
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "formatOrigin",
		},
		{
			name: "evidenceUrls non-https",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.EvidenceURLs = []string{"http://example.com/a.plugin"}
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "https://",
		},
		{
			name: "evidenceUrls duplicate",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.EvidenceURLs = []string{"https://example.com/a.plugin", "https://example.com/a.plugin"}
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "duplicate",
		},
		{
			name: "evidenceUrls whitespace",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.EvidenceURLs = []string{"https://example.com/a plugin"}
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "whitespace",
		},
		{
			name: "evidenceUrls missing host",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.EvidenceURLs = []string{"https:///only-path"}
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "valid https:// URL",
		},
		{
			name: "evidenceUrls empty hostname with port",
			mutate: func(d *ProvenanceDoc) {
				e := d.Sources["beta"]
				e.EvidenceURLs = []string{"https://:443/only-port"}
				d.ModuleOverrides["beta:mod1"] = e
			},
			want: "valid https:// URL",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := cloneProvenance(t, base)
			tc.mutate(doc)
			err := ValidateProvenance(doc, sources)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %q", tc.want, err.Error())
			}
		})
	}
}

func TestValidateProvenanceAcceptsConvertedHoldWithEvidence(t *testing.T) {
	sources := &SourcesDoc{
		SchemaVersion: 1,
		Sources:       []SourceConfig{{SourceID: "beta", License: "NONE"}},
	}
	doc := &ProvenanceDoc{
		SchemaVersion: 1,
		Sources: map[string]ProvenanceEntry{
			"beta": {
				ProvenanceStatus: "aggregate",
				FormatOrigin:     "unknown",
				License:          LicenseAnnotation{SPDX: "NONE", Source: "", Note: "annotation only"},
				RiskTags:         []string{},
				DecisionBasis:    "mixed source",
			},
		},
		ModuleOverrides: map[string]ProvenanceEntry{
			"beta:mod1": {
				ProvenanceStatus: "converted-hold",
				FormatOrigin:     "converted",
				License:          LicenseAnnotation{SPDX: "NONE", Source: "", Note: "annotation only"},
				RiskTags:         []string{"mitm"},
				DecisionBasis:    "converted from Loon plugin",
				EvidenceURLs:     []string{"https://example.com/upstream/mod1.plugin"},
			},
		},
	}
	if err := ValidateProvenance(doc, sources); err != nil {
		t.Fatalf("expected valid converted-hold doc, got: %v", err)
	}
}

func TestLicenseAnnotationRequiresPresentFields(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "missing spdx", raw: `{"source":"","note":""}`, want: "spdx"},
		{name: "missing source", raw: `{"spdx":"MIT","note":""}`, want: "source"},
		{name: "missing note", raw: `{"spdx":"MIT","source":""}`, want: "note"},
		{name: "null license", raw: `null`, want: "object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var la LicenseAnnotation
			err := json.Unmarshal([]byte(tc.raw), &la)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %q", tc.want, err.Error())
			}
		})
	}
}

func TestEvidencePortRange(t *testing.T) {
	for _, host := range []string{"example.com", "[::1]"} {
		for _, port := range []string{"443", "65535"} {
			if err := validateEvidenceURLs("test", []string{"https://" + host + ":" + port + "/source"}); err != nil {
				t.Fatal(err)
			}
		}
		for _, port := range []string{"65536", "99999999999999999999999", "abc"} {
			if err := validateEvidenceURLs("test", []string{"https://" + host + ":" + port + "/source"}); err == nil {
				t.Errorf("accepted out-of-range or invalid port %s", port)
			}
		}
	}
}
