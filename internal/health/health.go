// Package health merges independent observation sections (sync, link-check,
// ruleset) into catalog/health.json without touching catalog/dist/.
//
// It ports scripts/update_health.py to pure Go and adds P0 Semantic Diff gating:
// when SemanticSkip is enabled and the merged observation only changes volatile
// timestamps (lastCheckedAt, lastSuccessAt, generatedAt) with identical business
// and health state, health.json is left untouched and no commit is produced.
package health

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/KolaFlow/catalog/internal/semdiff"
)

const (
	MaxHealthBytes     = 261120
	ConsumerLimitBytes = 262144
	MaxDeadURLs        = 50000
	MaxURLLen          = 2048
)

// MergeOptions configures Merge.
type MergeOptions struct {
	Mode          string // "sync", "link-check", or "ruleset"
	HealthFile    string
	StatusFile    string
	DeadLinksFile string
	AuditFile     string
	SemanticSkip  bool
}

// MergeResult describes the outcome of Merge.
type MergeResult struct {
	Changed         bool   `json:"changed"`
	SemanticChanged bool   `json:"semanticChanged"`
	SkippedReason   string `json:"skippedReason,omitempty"`
}

func strictDecodeObject(raw []byte, label string) (map[string]any, error) {
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("%s: invalid UTF-8", label)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	val, err := parseStrictValue(dec, label)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s: trailing JSON content", label)
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: must be a JSON object", label)
	}
	return obj, nil
}

func parseStrictValue(dec *json.Decoder, label string) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %w", label, err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			out := make(map[string]any)
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, fmt.Errorf("%s: invalid object key: %w", label, err)
				}
				key, ok := keyTok.(string)
				if !ok {
					return nil, fmt.Errorf("%s: object key must be string", label)
				}
				if _, dup := out[key]; dup {
					return nil, fmt.Errorf("%s: duplicate JSON key %q", label, key)
				}
				val, err := parseStrictValue(dec, label)
				if err != nil {
					return nil, err
				}
				out[key] = val
			}
			if _, err := dec.Token(); err != nil {
				return nil, fmt.Errorf("%s: unclosed object: %w", label, err)
			}
			return out, nil
		case '[':
			out := make([]any, 0)
			for dec.More() {
				val, err := parseStrictValue(dec, label)
				if err != nil {
					return nil, err
				}
				out = append(out, val)
			}
			if _, err := dec.Token(); err != nil {
				return nil, fmt.Errorf("%s: unclosed array: %w", label, err)
			}
			return out, nil
		default:
			return nil, fmt.Errorf("%s: unexpected delimiter %q", label, t)
		}
	case json.Number:
		if f, err := t.Float64(); err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return nil, fmt.Errorf("%s: non-finite number %s", label, t)
		}
		return t, nil
	default:
		return t, nil
	}
}

func readJSONObject(path, label string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: cannot read file: %w", label, err)
	}
	return strictDecodeObject(raw, label)
}

func parseISO(value any, field string) (time.Time, error) {
	s, ok := value.(string)
	if !ok || s == "" || s != string(bytes.TrimSpace([]byte(s))) {
		return time.Time{}, fmt.Errorf("%s must be a non-empty ISO-8601 timestamp string", field)
	}
	if len(s) < 20 || (s[10] != 'T' && s[10] != 't') {
		return time.Time{}, fmt.Errorf("%s must use YYYY-MM-DDTHH:MM:SS ISO-8601 form: %q", field, s)
	}
	norm := s
	if norm[len(norm)-1] == 'z' {
		norm = norm[:len(norm)-1] + "Z"
	}
	t, err := time.Parse(time.RFC3339Nano, norm)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s has invalid ISO-8601 timestamp %q", field, s)
	}
	return t, nil
}

func isNonNegInt(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	i, err := n.Int64()
	return err == nil && i >= 0
}

func checkNonNegInts(doc map[string]any, keys []string, field string) error {
	for _, k := range keys {
		if v, exists := doc[k]; exists && !isNonNegInt(v) {
			return fmt.Errorf("%s.%s must be a non-negative integer", field, k)
		}
	}
	return nil
}

func validateLinkCheck(v any, field string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a JSON object", field)
	}
	if _, err := parseISO(m["lastSuccessAt"], field+".lastSuccessAt"); err != nil {
		return nil, err
	}
	if err := checkNonNegInts(m, []string{"probed", "ok", "dead", "unknown"}, field); err != nil {
		return nil, err
	}
	return m, nil
}

func validateRuleset(v any, field string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a JSON object", field)
	}
	if _, err := parseISO(m["lastSuccessAt"], field+".lastSuccessAt"); err != nil {
		return nil, err
	}
	if err := checkNonNegInts(m, []string{"okCount", "totalRulesets", "totalSources"}, field); err != nil {
		return nil, err
	}
	return m, nil
}

func validateCatalog(v any, field string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil, fmt.Errorf("%s must be a non-empty JSON object", field)
	}
	if ls := m["lastSuccessAt"]; ls != nil && ls != "" {
		if _, err := parseISO(ls, field+".lastSuccessAt"); err != nil {
			return nil, err
		}
	}
	if lc := m["lastCheckedAt"]; lc != nil && lc != "" {
		if _, err := parseISO(lc, field+".lastCheckedAt"); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func validateDeadURLs(v any, field string) ([]any, error) {
	arr, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list of URL strings", field)
	}
	if len(arr) > MaxDeadURLs {
		return nil, fmt.Errorf("%s has %d items, exceeding max %d", field, len(arr), MaxDeadURLs)
	}
	for i, item := range arr {
		s, ok := item.(string)
		if !ok || len(s) == 0 || len(s) > MaxURLLen {
			return nil, fmt.Errorf("%s[%d] must be a string of length 1..%d", field, i, MaxURLLen)
		}
	}
	return arr, nil
}

func deepCopyMap(m map[string]any) map[string]any {
	raw, _ := json.Marshal(m)
	out, _ := strictDecodeObject(raw, "clone")
	return out
}

func loadExisting(path string) (map[string]any, []byte, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	doc, err := strictDecodeObject(raw, path)
	if err != nil {
		return nil, nil, err
	}
	if sv, exists := doc["schemaVersion"]; exists {
		n, ok := sv.(json.Number)
		i, err := n.Int64()
		if !ok || err != nil || i != 1 {
			return nil, nil, errors.New("existing health.json schemaVersion must be 1")
		}
	}
	if st, exists := doc["status"]; exists {
		if _, ok := st.(map[string]any); !ok {
			return nil, nil, errors.New("existing health.json status must be a JSON object")
		}
	}
	if du, exists := doc["deadUrls"]; exists {
		if _, err := validateDeadURLs(du, "existing deadUrls"); err != nil {
			return nil, nil, err
		}
	}
	return doc, raw, nil
}

func isStrictlyOlder(existingSection any, incomingLast string, label string) (bool, error) {
	sec, ok := existingSection.(map[string]any)
	if !ok {
		return false, nil
	}
	prev, ok := sec["lastSuccessAt"].(string)
	if !ok || prev == "" {
		return false, nil
	}
	prevDT, err := parseISO(prev, "existing "+label+".lastSuccessAt")
	if err != nil {
		return false, nil
	}
	incDT, err := parseISO(incomingLast, "incoming "+label+".lastSuccessAt")
	if err != nil {
		return false, err
	}
	return incDT.Before(prevDT), nil
}

func renderHealth(doc map[string]any) ([]byte, error) {
	var pretty bytes.Buffer
	enc := json.NewEncoder(&pretty)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if pretty.Len() <= MaxHealthBytes {
		return pretty.Bytes(), nil
	}
	var compact bytes.Buffer
	cenc := json.NewEncoder(&compact)
	cenc.SetEscapeHTML(false)
	if err := cenc.Encode(doc); err != nil {
		return nil, err
	}
	if compact.Len() <= MaxHealthBytes {
		return compact.Bytes(), nil
	}
	return nil, fmt.Errorf("health.json output (%d bytes compact) exceeds hard cap %d bytes", compact.Len(), MaxHealthBytes)
}

func writeAtomicIfChanged(path string, raw, existingRaw []byte) (bool, error) {
	if existingRaw != nil && bytes.Equal(raw, existingRaw) {
		return false, nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(dir, ".health-*.tmp")
	if err != nil {
		return false, err
	}
	tmpName := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return false, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return false, err
	}
	if err := f.Close(); err != nil {
		return false, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return false, err
	}
	cleanup = false
	return true, nil
}

// Merge applies one owned section merge into opts.HealthFile.
func Merge(opts MergeOptions) (MergeResult, error) {
	existing, existingRaw, err := loadExisting(opts.HealthFile)
	if err != nil {
		return MergeResult{}, err
	}
	statusDoc, err := readJSONObject(opts.StatusFile, "status payload")
	if err != nil {
		return MergeResult{}, err
	}

	var doc map[string]any
	switch opts.Mode {
	case "link-check":
		lc, err := validateLinkCheck(statusDoc["linkCheck"], "status.linkCheck")
		if err != nil {
			return MergeResult{}, err
		}
		if existing != nil {
			if st, ok := existing["status"].(map[string]any); ok {
				older, err := isStrictlyOlder(st["linkCheck"], lc["lastSuccessAt"].(string), "linkCheck")
				if err != nil {
					return MergeResult{}, err
				}
				if older {
					return MergeResult{Changed: false, SemanticChanged: false, SkippedReason: "older-timestamp"}, nil
				}
			}
		}
		dlPath := opts.DeadLinksFile
		if dlPath == "" {
			dlPath = filepath.Join(filepath.Dir(opts.StatusFile), "dead-links.json")
		}
		deadDoc, err := readJSONObject(dlPath, "dead-links payload")
		if err != nil {
			return MergeResult{}, err
		}
		deadURLs, err := validateDeadURLs(deadDoc["deadUrls"], "deadUrls")
		if err != nil {
			return MergeResult{}, err
		}
		if existing != nil {
			doc = deepCopyMap(existing)
		} else {
			doc = map[string]any{
				"schemaVersion": json.Number("1"),
				"status":        map[string]any{"schemaVersion": json.Number("1")},
				"sourceHealth":  map[string]any{},
				"deadUrls":      []any{},
			}
		}
		st, _ := doc["status"].(map[string]any)
		if st == nil {
			st = map[string]any{}
			doc["status"] = st
		}
		st["schemaVersion"] = json.Number("1")
		doc["schemaVersion"] = json.Number("1")
		st["linkCheck"] = lc
		doc["deadUrls"] = deadURLs

	case "ruleset":
		rs, err := validateRuleset(statusDoc["ruleset"], "status.ruleset")
		if err != nil {
			return MergeResult{}, err
		}
		if existing != nil {
			if st, ok := existing["status"].(map[string]any); ok {
				older, err := isStrictlyOlder(st["ruleset"], rs["lastSuccessAt"].(string), "ruleset")
				if err != nil {
					return MergeResult{}, err
				}
				if older {
					return MergeResult{Changed: false, SemanticChanged: false, SkippedReason: "older-timestamp"}, nil
				}
			}
		}
		if existing != nil {
			doc = deepCopyMap(existing)
		} else {
			doc = map[string]any{
				"schemaVersion": json.Number("1"),
				"status":        map[string]any{"schemaVersion": json.Number("1")},
				"sourceHealth":  map[string]any{},
				"deadUrls":      []any{},
			}
		}
		st, _ := doc["status"].(map[string]any)
		if st == nil {
			st = map[string]any{}
			doc["status"] = st
		}
		st["schemaVersion"] = json.Number("1")
		doc["schemaVersion"] = json.Number("1")
		st["ruleset"] = rs

	case "sync":
		cat, err := validateCatalog(statusDoc["catalog"], "status.catalog")
		if err != nil {
			return MergeResult{}, err
		}
		var sourceHealth map[string]any
		if opts.AuditFile != "" {
			auditDoc, err := readJSONObject(opts.AuditFile, "catalog audit payload")
			if err != nil {
				return MergeResult{}, err
			}
			shRaw, exists := auditDoc["sourceHealth"]
			if !exists {
				sourceHealth = map[string]any{}
			} else {
				sh, ok := shRaw.(map[string]any)
				if !ok {
					return MergeResult{}, errors.New("audit sourceHealth must be a JSON object")
				}
				sourceHealth = sh
			}
		}
		if existing == nil {
			statusOut := deepCopyMap(statusDoc)
			if _, ok := statusOut["schemaVersion"]; !ok {
				statusOut["schemaVersion"] = json.Number("1")
			}
			var deadURLs []any
			if opts.DeadLinksFile != "" {
				deadDoc, err := readJSONObject(opts.DeadLinksFile, "dead-links payload")
				if err != nil {
					return MergeResult{}, err
				}
				deadURLs, err = validateDeadURLs(deadDoc["deadUrls"], "deadUrls")
				if err != nil {
					return MergeResult{}, err
				}
			} else if du, ok := statusOut["deadUrls"]; ok {
				deadURLs, err = validateDeadURLs(du, "deadUrls")
				if err != nil {
					return MergeResult{}, err
				}
			} else {
				deadURLs = []any{}
			}
			if sourceHealth == nil {
				sourceHealth = map[string]any{}
			}
			doc = map[string]any{
				"schemaVersion": json.Number("1"),
				"status":        statusOut,
				"sourceHealth":  sourceHealth,
				"deadUrls":      deadURLs,
			}
		} else {
			doc = deepCopyMap(existing)
			st, _ := doc["status"].(map[string]any)
			if st == nil {
				st = map[string]any{}
				doc["status"] = st
			}
			if _, ok := st["schemaVersion"]; !ok {
				st["schemaVersion"] = json.Number("1")
			}
			doc["schemaVersion"] = json.Number("1")
			st["catalog"] = cat
			if sourceHealth != nil {
				doc["sourceHealth"] = sourceHealth
			}
		}

	default:
		return MergeResult{}, fmt.Errorf("unknown merge mode: %q", opts.Mode)
	}

	semChanged := true
	if existing != nil {
		res, err := semdiff.Compare(existing, doc, "lastCheckedAt", "lastSuccessAt", "generatedAt")
		if err != nil {
			return MergeResult{}, err
		}
		semChanged = res.Changed
		if opts.SemanticSkip && !semChanged {
			return MergeResult{Changed: false, SemanticChanged: false, SkippedReason: "semantic-noop"}, nil
		}
	}

	raw, err := renderHealth(doc)
	if err != nil {
		return MergeResult{}, err
	}
	changed, err := writeAtomicIfChanged(opts.HealthFile, raw, existingRaw)
	if err != nil {
		return MergeResult{}, err
	}
	return MergeResult{Changed: changed, SemanticChanged: semChanged}, nil
}
