package ledger

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildAndExportOnCheckedInCatalog(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, "catalog", "dist", "catalog-index.json")); err != nil {
		t.Skip("catalog/dist/catalog-index.json not present (generated artifacts live on orphan data branch)")
	}
	l, err := Build(
		filepath.Join(root, "catalog", "sources.json"),
		filepath.Join(root, "catalog", "provenance.json"),
		filepath.Join(root, "catalog", "dist"),
		"0000000000000000000000000000000000000000",
	)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if l.TotalSources == 0 || l.TotalModules == 0 {
		t.Fatalf("expected non-empty ledger, got %d sources / %d modules", l.TotalSources, l.TotalModules)
	}
	hold := ExportConvertedHold(l)
	if hold.ConvertedHoldCount != len(hold.Items) {
		t.Fatalf("convertedHoldCount mismatch: %d != %d", hold.ConvertedHoldCount, len(hold.Items))
	}
}
