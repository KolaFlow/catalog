package schema

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateCheckedInContracts(t *testing.T) {
	root := filepath.Join("..", "..")
	cases := []struct {
		schema string
		file   string
	}{
		{"sources", filepath.Join(root, "catalog", "sources.json")},
		{"health", filepath.Join(root, "catalog", "health.json")},
		{"producer-manifest", filepath.Join(root, "catalog", "dist", "producer-manifest.json")},
		{"public-release", filepath.Join(root, "catalog", "dist", "public-release.json")},
	}
	for _, tc := range cases {
		t.Run(tc.schema, func(t *testing.T) {
			if tc.schema != "sources" {
				if _, err := os.Stat(tc.file); err != nil {
					t.Skipf("%s not present (generated artifacts live on orphan data branch)", tc.file)
				}
			}
			if err := ValidateFile(tc.schema, tc.file); err != nil {
				t.Fatalf("schema %s failed on %s: %v", tc.schema, tc.file, err)
			}
		})
	}
}

func TestValidateRejectsInvalidPointer(t *testing.T) {
	bad := []byte(`{"schemaVersion":2,"snapshotVersion":""}`)
	if err := Validate("public-release", bad); err == nil {
		t.Fatalf("expected validation error for invalid public-release pointer")
	}
}
