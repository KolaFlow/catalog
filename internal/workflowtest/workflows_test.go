package workflowtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	externalUsesRe = regexp.MustCompile(`uses:\s*([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)@([^\s#]+)`)
	fullSHARe      = regexp.MustCompile(`^[0-9a-f]{40}$`)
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
		// Zero unpinned @latest references.
		if strings.Contains(content, "@latest") {
			t.Errorf("workflow %s contains unpinned @latest tool reference", e.Name())
		}
		// All external Actions must be pinned by full 40-char commit SHA.
		for _, m := range externalUsesRe.FindAllStringSubmatch(content, -1) {
			action, ref := m[1], m[2]
			if !fullSHARe.MatchString(ref) {
				t.Errorf("workflow %s uses %s@%s which is not a full 40-char commit SHA", e.Name(), action, ref)
			}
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
			// Must reuse cached prebuilt binary.
			if !strings.Contains(content, "./.github/actions/setup-catalog-bin") {
				t.Errorf("data workflow %s must reuse ./.github/actions/setup-catalog-bin", e.Name())
			}
		}
	}

	// Verify semantic gating markers on specific workflows.
	checks := map[string][]string{
		"catalog-sync.yml":       {"--semantic-skip=true", "--etag-cache-file", "semantic-digest.txt"},
		"link-check.yml":         {"--semantic-skip=true"},
		"ruleset-health.yml":     {"--semantic-skip=true", "--prev-out", "--workers 8"},
		"mtproto-dc-publish.yml": {"dc-meta", "--prev", "mtdc-bin-"},
		"ci.yml":                 {"go vet ./...", "go test -race -count=1 ./...", "go tool -modfile=tools/go.mod govulncheck", "go tool -modfile=tools/go.mod actionlint"},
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

	// Verify Dependabot stays strictly on main, uses weekly cadence,
	// caps open PRs at 3, keeps major updates ungrouped, and covers /tools.
	depRaw, err := os.ReadFile(filepath.Join("..", "..", ".github", "dependabot.yml"))
	if err != nil {
		t.Fatalf("read dependabot.yml: %v", err)
	}
	dep := string(depRaw)
	if strings.Count(dep, `target-branch: "main"`) < 3 {
		t.Errorf("dependabot.yml must explicitly pin target-branch: \"main\" for all 3 ecosystems")
	}
	if strings.Count(dep, `interval: "weekly"`) < 3 {
		t.Errorf("dependabot.yml must use weekly interval for all 3 ecosystems")
	}
	if strings.Count(dep, "open-pull-requests-limit: 3") < 3 {
		t.Errorf("dependabot.yml must cap open-pull-requests-limit at 3 for all 3 ecosystems")
	}
	if !strings.Contains(dep, `directory: "/tools"`) {
		t.Errorf("dependabot.yml must cover /tools Go native tool module")
	}
	for _, forbidden := range []string{"actions-major:", "gomod-major:", "tools-major:"} {
		if strings.Contains(dep, forbidden) {
			t.Errorf("dependabot.yml must keep major updates independent (found %s)", forbidden)
		}
	}

	// Ensure dependency updates cannot trigger catalog-sync data publishing or cross-repo dispatch.
	syncRaw, err := os.ReadFile(filepath.Join(wfDir, "catalog-sync.yml"))
	if err != nil {
		t.Fatalf("read catalog-sync.yml: %v", err)
	}
	syncWF := string(syncRaw)
	for _, forbiddenPath := range []string{"go.mod", "go.sum", "tools/", ".github/"} {
		if strings.Contains(syncWF, "- "+forbiddenPath) || strings.Contains(syncWF, " "+forbiddenPath) {
			t.Errorf("catalog-sync.yml must not trigger on dependency/tool path %q", forbiddenPath)
		}
	}
}
