// Package semdiff provides deterministic canonical JSON encoding, volatile-key
// stripping, SHA-256 content fingerprinting, and semantic equality checks.
//
// It eliminates timestamp-only and run-metadata-only churn across all KolaFlow
// catalog generators while preserving detection of every real data change
// (additions, removals, modifications, status transitions, revocations).
package semdiff

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// DefaultVolatileKeys lists non-business observation/runtime metadata fields
// excluded from semantic change detection by default.
var DefaultVolatileKeys = []string{
	"lastCheckedAt",
	"lastSuccessAt",
	"generatedAt",
	"checkedAt",
	"fetchedAt",
	"published_at",
	"date",
	"expires",
	"run",
}

// Result summarizes a semantic comparison between two documents.
type Result struct {
	Changed  bool   `json:"changed"`
	PrevHash string `json:"prevHash"`
	CurrHash string `json:"currHash"`
}

// CanonicalJSON encodes v as deterministic sorted-key compact JSON with
// SetEscapeHTML(false) and a trailing newline, matching Python's
// json.dumps(v, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n".
func CanonicalJSON(v any) ([]byte, error) {
	normalized := normalizeMaps(v)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(normalized); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CanonicalJSONNoNewline encodes v as deterministic sorted-key compact JSON
// without a trailing newline.
func CanonicalJSONNoNewline(v any) ([]byte, error) {
	b, err := CanonicalJSON(v)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b, []byte("\n")), nil
}

// StripKeys returns a deep copy of v with all object keys present in ignore
// recursively removed.
func StripKeys(v any, ignore map[string]bool) any {
	if len(ignore) == 0 {
		return v
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if ignore[k] {
				continue
			}
			out[k] = StripKeys(val, ignore)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = StripKeys(item, ignore)
		}
		return out
	default:
		return v
	}
}

// KeySet builds a lookup map from a slice of key names.
func KeySet(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		if k != "" {
			m[k] = true
		}
	}
	return m
}

// Hash computes the SHA-256 hex digest of v's canonical JSON representation
// after stripping ignoreKeys. If ignoreKeys is empty, DefaultVolatileKeys are used.
func Hash(v any, ignoreKeys ...string) (string, error) {
	keys := ignoreKeys
	if len(keys) == 0 {
		keys = DefaultVolatileKeys
	}
	return HashWithIgnoreSet(v, KeySet(keys...))
}

// HashExact computes the SHA-256 hex digest of v's canonical JSON representation
// without stripping any keys.
func HashExact(v any) (string, error) {
	b, err := CanonicalJSON(v)
	if err != nil {
		return "", err
	}
	return SHA256Hex(b), nil
}

// HashWithIgnoreSet computes the SHA-256 hex digest after stripping keys in ignore.
func HashWithIgnoreSet(v any, ignore map[string]bool) (string, error) {
	stripped := StripKeys(v, ignore)
	b, err := CanonicalJSON(stripped)
	if err != nil {
		return "", err
	}
	return SHA256Hex(b), nil
}

// HashJSONBytes parses raw JSON (using json.Number for lossless numeric fidelity)
// and computes its semantic SHA-256 hash after stripping ignoreKeys.
func HashJSONBytes(raw []byte, ignoreKeys ...string) (string, error) {
	v, err := DecodeAny(raw)
	if err != nil {
		return "", err
	}
	return Hash(v, ignoreKeys...)
}

// Compare computes semantic hashes for prev and curr and reports whether they differ.
func Compare(prev, curr any, ignoreKeys ...string) (Result, error) {
	ph, err := Hash(prev, ignoreKeys...)
	if err != nil {
		return Result{}, fmt.Errorf("hash prev: %w", err)
	}
	ch, err := Hash(curr, ignoreKeys...)
	if err != nil {
		return Result{}, fmt.Errorf("hash curr: %w", err)
	}
	return Result{
		Changed:  ph != ch,
		PrevHash: ph,
		CurrHash: ch,
	}, nil
}

// CompareJSONBytes parses two raw JSON documents and compares them semantically.
func CompareJSONBytes(prevRaw, currRaw []byte, ignoreKeys ...string) (Result, error) {
	prev, err := DecodeAny(prevRaw)
	if err != nil {
		return Result{}, fmt.Errorf("decode prev: %w", err)
	}
	curr, err := DecodeAny(currRaw)
	if err != nil {
		return Result{}, fmt.Errorf("decode curr: %w", err)
	}
	return Compare(prev, curr, ignoreKeys...)
}

// DecodeAny unmarshals JSON using UseNumber so integer/float formatting is preserved.
func DecodeAny(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// SHA256Hex returns the lowercase hex-encoded SHA-256 digest of b.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// normalizeMaps converts map[string]any recursively so encoding/json always
// emits sorted keys cleanly (Go's encoding/json already sorts string map keys,
// and we keep this helper explicit for deterministic slice/object normalization).
func normalizeMaps(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeMaps(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = normalizeMaps(item)
		}
		return out
	default:
		return v
	}
}

// SortedKeys returns the keys of m sorted lexicographically.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
