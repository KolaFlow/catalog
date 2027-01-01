package contract

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestComputeParityWithCheckedInDist(t *testing.T) {
	root := filepath.Join("..", "..")
	distDir := filepath.Join(root, "catalog", "dist")
	regDir := filepath.Join(root, "catalog")
	if _, err := os.Stat(filepath.Join(distDir, "authorization.json")); os.IsNotExist(err) {
		t.Skip("checked-in B1 contract files not present")
	}

	outputs, summary, err := Compute(distDir, regDir)
	if err != nil {
		t.Fatalf("Compute failed: %v", err)
	}
	if summary.Modules == 0 || summary.Sources == 0 {
		t.Fatalf("unexpected empty summary: %+v", summary)
	}
	for name, got := range outputs {
		want, err := os.ReadFile(filepath.Join(distDir, name))
		if err != nil {
			t.Fatalf("read checked-in %s: %v", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s differs from Python output: got %d bytes, want %d bytes", name, len(got), len(want))
		}
	}
	if err := CheckRelease(distDir); err != nil {
		t.Fatalf("CheckRelease failed: %v", err)
	}
}

func BenchmarkCompute(b *testing.B) {
	root := filepath.Join("..", "..")
	distDir := filepath.Join(root, "catalog", "dist")
	regDir := filepath.Join(root, "catalog")
	if _, err := os.Stat(filepath.Join(distDir, "authorization.json")); os.IsNotExist(err) {
		b.Skip("checked-in B1 contract files not present")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := Compute(distDir, regDir); err != nil {
			b.Fatal(err)
		}
	}
}
