// Package schema provides declarative JSON Schema (Draft 2020-12) validation
// for top-level catalog configs and release contracts using
// github.com/santhosh-tekuri/jsonschema/v6.
//
// Schemas are compiled once via sync.Once and intentionally scoped to top-level
// contracts (NOT per-row shard loops) to avoid hot-path overhead.
package schema

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schemas/*.json
var embeddedFS embed.FS

var (
	once     sync.Once
	initErr  error
	compiled map[string]*jsonschema.Schema
)

var schemaNames = []string{
	"public-release",
	"producer-manifest",
	"health",
	"sources",
}

func loadAll() error {
	compiled = make(map[string]*jsonschema.Schema, len(schemaNames))
	for _, name := range schemaNames {
		raw, err := embeddedFS.ReadFile("schemas/" + name + ".schema.json")
		if err != nil {
			return fmt.Errorf("read embedded schema %s: %w", name, err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("parse schema %s: %w", name, err)
		}
		c := jsonschema.NewCompiler()
		url := "urn:kolaflow:" + name + ".schema.json"
		if err := c.AddResource(url, doc); err != nil {
			return fmt.Errorf("add schema resource %s: %w", name, err)
		}
		s, err := c.Compile(url)
		if err != nil {
			return fmt.Errorf("compile schema %s: %w", name, err)
		}
		compiled[name] = s
	}
	return nil
}

// Validate validates raw JSON bytes against the named embedded schema.
func Validate(name string, raw []byte) error {
	once.Do(func() { initErr = loadAll() })
	if initErr != nil {
		return initErr
	}
	s, ok := compiled[name]
	if !ok {
		return fmt.Errorf("unknown schema %q", name)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("invalid JSON for schema %s: %w", name, err)
	}
	if err := s.Validate(inst); err != nil {
		return fmt.Errorf("schema %s validation failed: %w", name, err)
	}
	return nil
}

// ValidateFile reads path and validates it against the named embedded schema.
func ValidateFile(name, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return Validate(name, raw)
}

// MustValidJSON is a helper to check JSON marshaling integrity.
var _ = json.Valid
