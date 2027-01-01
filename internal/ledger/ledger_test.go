package ledger

import (
	"path/filepath"
	"testing"
)

func TestBuildAndExportOnCheckedInCatalog(t *testing.T) {
	root := filepath.Join("..", "..")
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
