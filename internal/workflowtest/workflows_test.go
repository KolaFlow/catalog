package workflowtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowsArePureGoAndTargetDataBranch(t *testing.T) {
	wfDir := filepath.Join("..", "..", ".github", "workflows")
	entries, err := os.ReadDir(wfDir)
	if err != nil {
		t.Fatalf("read workflows dir: %v", err)
	}

	dataWorkflows := map[string]bool{
		"catalog-sync.yml":       true,
		"link-check.yml":         true,
		"ruleset-health.yml":     true,
		"mtproto-dc-publish.yml": true,
		"surge-beta.yml":         true,
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(wfDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		content := string(raw)

		// Zero Python references across all workflows.
		if strings.Contains(content, "python3") || strings.Contains(content, "scripts/") && strings.Contains(content, ".py") {
			t.Errorf("workflow %s still references python3 or scripts/*.py", e.Name())
		}

		if dataWorkflows[e.Name()] {
			// Zero pushes to main.
			for _, forbidden := range []string{"HEAD:main", "origin main", "--branch main", "git push\n"} {
				if strings.Contains(content, forbidden) {
					t.Errorf("data workflow %s contains forbidden main push pattern %q", e.Name(), forbidden)
				}
			}
			// Must publish to data branch via unified Go Publisher.
			if !strings.Contains(content, "--branch data") || !strings.Contains(content, "publish") {
				t.Errorf("data workflow %s must publish via feeds publish --branch data", e.Name())
			}
			// Must contain bootstrap-orphan flag for smooth orphan branch initialization.
			if !strings.Contains(content, "--bootstrap-orphan=true") {
				t.Errorf("data workflow %s must pass --bootstrap-orphan=true", e.Name())
			}
		}
	}

	// Verify semantic gating markers on specific workflows.
	checks := map[string][]string{
		"catalog-sync.yml":       {"--semantic-skip=true", "--etag-cache-file", "semantic-digest.txt"},
		"link-check.yml":         {"--semantic-skip=true"},
		"ruleset-health.yml":     {"--semantic-skip=true", "--prev-out", "--workers 8"},
		"mtproto-dc-publish.yml": {"dc-meta", "--prev", "mtdc-bin-"},
		"ci.yml":                 {"go vet ./...", "go test -race -count=1 ./..."},
	}
	for name, mustHave := range checks {
		raw, err := os.ReadFile(filepath.Join(wfDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		content := string(raw)
		for _, tok := range mustHave {
			if !strings.Contains(content, tok) {
				t.Errorf("workflow %s missing expected P0/perf token %q", name, tok)
			}
		}
	}
}
