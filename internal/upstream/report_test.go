package upstream

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fakeGH = `#!/usr/bin/env bash
set -euo pipefail
state="${FAKE_GH_STATE:?}"
printf '%s\n' "$*" >> "$state/calls.log"
consume_fail() {
  local file="$state/$1"
  if [ -s "$file" ]; then
    local n
    n="$(cat "$file")"
    if [ "$n" -gt 0 ]; then
      echo $((n - 1)) > "$file"
      return 0
    fi
  fi
  return 1
}
if [ "${1:-}" = "api" ]; then
  api_args="$*"
  if [[ "$api_args" == *"/issues?state=open"* ]]; then
    if consume_fail fail_list_remaining; then exit 1; fi
    if [ -f "$state/create_count" ]; then
      if consume_fail fail_list_after_create_remaining; then exit 1; fi
      if consume_fail hide_list_after_create_remaining; then exit 0; fi
      if [ -f "$state/after_create_issues" ]; then cat "$state/after_create_issues"; exit 0; fi
    fi
    if [ -f "$state/issues" ]; then cat "$state/issues"; elif [ -f "$state/issue" ]; then cat "$state/issue"; fi
    exit 0
  fi
  if [[ "$api_args" == *"/comments?per_page="* ]]; then
    if consume_fail fail_view_remaining; then exit 1; fi
    if [ -f "$state/comment_count" ] && consume_fail fail_view_after_comment_remaining; then exit 1; fi
    number="$(printf '%s\n' "$api_args" | sed -n 's#.*issues/\([0-9][0-9]*\)/comments.*#\1#p')"
    for file in "$state"/comment-"$number"-*.md; do
      [ -e "$file" ] || continue
      cat "$file"
      echo
    done
    exit 0
  fi
  echo "unexpected api invocation: $*" >&2
  exit 1
fi
if [ "${1:-}" = "issue" ] && [ "${2:-}" = "list" ]; then
  echo "issue list should be replaced by paginated api" >&2
  exit 1
fi
if [ "${1:-}" = "issue" ] && [ "${2:-}" = "view" ]; then
  if consume_fail fail_view_remaining; then exit 1; fi
  if [ -f "$state/comment_count" ] && consume_fail fail_view_after_comment_remaining; then exit 1; fi
  number="${3:-}"
  json=""
  prev=""
  for arg in "$@"; do
    if [ "$prev" = "--json" ]; then json="$arg"; fi
    prev="$arg"
  done
  if [ "$json" = "body" ]; then
    if [ -f "$state/issue-${number}-body.md" ]; then cat "$state/issue-${number}-body.md"
    elif [ -f "$state/issue-body.md" ]; then cat "$state/issue-body.md"; fi
    exit 0
  fi
  if [ "$json" = "comments" ]; then
    for file in "$state"/comment-"$number"-*.md; do
      [ -e "$file" ] || continue
      cat "$file"
      echo
    done
    exit 0
  fi
  echo "unexpected issue view json: $json" >&2
  exit 1
fi
if [ "${1:-}" = "issue" ] && [ "${2:-}" = "comment" ]; then
  fail_after=0
  if consume_fail fail_comment_after_write_remaining; then fail_after=1; fi
  if consume_fail fail_comment_remaining; then exit 1; fi
  number="${3:-}"
  body=""
  prev=""
  for arg in "$@"; do
    if [ "$prev" = "--body-file" ]; then body="$arg"; fi
    prev="$arg"
  done
  count=0
  if [ -f "$state/comment_count" ]; then count="$(cat "$state/comment_count")"; fi
  count=$((count + 1))
  echo "$count" > "$state/comment_count"
  cp "$body" "$state/comment-${number}-${count}.md"
  if [ "$fail_after" -ne 0 ]; then exit 1; fi
  exit 0
fi
if [ "${1:-}" = "issue" ] && [ "${2:-}" = "create" ]; then
  fail_after=0
  if consume_fail fail_create_after_write_remaining; then fail_after=1; fi
  if consume_fail fail_create_remaining; then exit 1; fi
  title=""
  body=""
  prev=""
  for arg in "$@"; do
    case "$prev" in
      --title) title="$arg" ;;
      --body-file) body="$arg" ;;
    esac
    prev="$arg"
  done
  count=0
  if [ -f "$state/create_count" ]; then count="$(cat "$state/create_count")"; fi
  count=$((count + 1))
  echo "$count" > "$state/create_count"
  printf '%s\n' "$title" > "$state/create-title-$count"
  cp "$body" "$state/create-body-$count.md"
  number=77
  if [ -f "$state/next_issue_number" ]; then number="$(cat "$state/next_issue_number")"; fi
  echo $((number + 1)) > "$state/next_issue_number"
  cp "$body" "$state/issue-body.md"
  cp "$body" "$state/issue-${number}-body.md"
  if [ -f "$state/issues" ]; then printf '%s\n' "$number" >> "$state/issues"; else printf '%s\n' "$number" > "$state/issues"; fi
  if [ ! -s "$state/issue" ]; then echo "$number" > "$state/issue"; fi
  if [ "$fail_after" -ne 0 ]; then exit 1; fi
  exit 0
fi
echo "unexpected gh invocation: $*" >&2
exit 1
`

func repoPath(t *testing.T, parts ...string) string {
	t.Helper()
	all := append([]string{"..", ".."}, parts...)
	return filepath.Join(all...)
}

func setupReportEnv(t *testing.T) (script, fakeBin, state string) {
	t.Helper()
	script = repoPath(t, ".github", "scripts", "upstream-report.sh")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("missing report script: %v", err)
	}
	root := t.TempDir()
	fakeBin = filepath.Join(root, "bin")
	state = filepath.Join(root, "state")
	for _, dir := range []string{fakeBin, state} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gh := filepath.Join(fakeBin, "gh")
	if err := os.WriteFile(gh, []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, fakeBin, state
}

func runReport(t *testing.T, script, fakeBin, state string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	path := fakeBin + string(os.PathListSeparator) + os.Getenv("PATH")
	baseEnv := []string{
		"PATH=" + path,
		"FAKE_GH_STATE=" + state,
		"TZ=Asia/Shanghai",
		"UPSTREAM_REPORT_RETRY_DELAY=0",
	}
	cmd.Env = append(baseEnv, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func writeReport(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readState(t *testing.T, state, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(state, name))
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestUpstreamReportMergesModuleAndRepoIntoOneIssue(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	module := writeReport(t, reports, "module.txt", "上游模块变更哨兵\n  demo.sgmodule sha=1111111111\n")
	repo := writeReport(t, reports, "repo.md", "以下上游仓库有新提交：\n```\nzhiaon/Modules  0bd5c9705542fdbe9aa4afa15cd28be7d199fa94 -> bf13f9a437b5dee7131836d7bfe49708970b809e  (全部模块 )\n```\n")

	out, err := runReport(t, script, fakeBin, state, nil, "--module-report", module, "--repo-report", repo)
	if err != nil {
		t.Fatalf("report failed: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
	if got := readState(t, state, "comment_count"); got != "" {
		t.Fatalf("unexpected comment_count = %q", got)
	}
	title := readState(t, state, "create-title-1")
	if !strings.HasPrefix(title, "上游变更 · ") {
		t.Fatalf("title = %q, want 上游变更 prefix", strings.TrimSpace(title))
	}
	body := readState(t, state, "create-body-1.md")
	for _, want := range []string{
		"上游变更报告",
		"### 模块级：zhiaon/Modules 内容指纹",
		"demo.sgmodule",
		"### 仓库级：上游仓库最新提交",
		"0bd5c9705542fdbe9aa4afa15cd28be7d199fa94 -> bf13f9a437b5dee7131836d7bfe49708970b809e",
		"本任务零模型调用",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("issue body missing %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "本任务零模型调用") != 1 {
		t.Fatalf("common footer should appear once:\n%s", body)
	}
}

func TestUpstreamReportReusesMotherIssueAcrossRunsAndSHAs(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	if _, err := runReport(t, script, fakeBin, state, nil, "--repo-report", repo); err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	if err := os.WriteFile(repo, []byte("zhiaon/Modules  bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb -> cccccccccccccccccccccccccccccccccccccccc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runReport(t, script, fakeBin, state, nil, "--repo-report", repo); err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	if got := readState(t, state, "create_count"); got != "" {
		t.Fatalf("should reuse open mother issue, create_count = %q", got)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "2" {
		t.Fatalf("comment_count = %q, want 2", got)
	}
	if c1 := readState(t, state, "comment-549-1.md"); !strings.Contains(c1, "aaaa") || !strings.Contains(c1, "bbbb") {
		t.Fatalf("first comment missing SHA pair:\n%s", c1)
	}
	if c2 := readState(t, state, "comment-549-2.md"); !strings.Contains(c2, "bbbb") || !strings.Contains(c2, "cccc") {
		t.Fatalf("second comment missing SHA pair:\n%s", c2)
	}
}

func TestUpstreamReportRetriesTransientReadFailure(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_list_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("transient read failure should be retried: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "1" {
		t.Fatalf("comment_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "/issues?state=open&per_page=100") != 2 {
		t.Fatalf("expected 2 paginated list attempts (1 fail + 1 retry), calls:\n%s", calls)
	}
	if strings.Count(calls, "issue comment 549") != 1 {
		t.Fatalf("expected exactly one comment write, calls:\n%s", calls)
	}
}

func TestUpstreamReportFailsLoudlyWhenReportingKeepsFailing(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_list_remaining"), []byte("9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("persistent API failure must fail the job, got success:\n%s", out)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "/issues?state=open&per_page=100") != 3 {
		t.Fatalf("expected 3 retry attempts, calls:\n%s", calls)
	}
	if got := readState(t, state, "create_count"); got != "" {
		t.Fatalf("must not create issue after failed lookup, create_count = %q", got)
	}
}

func TestUpstreamReportNoReportsAndMissingFile(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	if out, err := runReport(t, script, fakeBin, state, nil); err != nil {
		t.Fatalf("no reports should be a no-op: %v\n%s", err, out)
	}
	if calls := readState(t, state, "calls.log"); calls != "" {
		t.Fatalf("no reports should not call gh:\n%s", calls)
	}
	out, err := runReport(t, script, fakeBin, state, nil, "--module-report", filepath.Join(t.TempDir(), "missing.txt"))
	if err == nil {
		t.Fatalf("missing report file must fail, got success:\n%s", out)
	}
	if calls := readState(t, state, "calls.log"); calls != "" {
		t.Fatalf("missing report should fail before calling gh:\n%s", calls)
	}
}

func TestUpstreamReportCommentRetryIsIdempotentAfterServerSuccess(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_comment_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-comment-once"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("failed write already landed should be detected as success: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "1" {
		t.Fatalf("comment_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue comment 549") != 1 {
		t.Fatalf("must not re-submit after write landed, calls:\n%s", calls)
	}
	if !strings.Contains(calls, "api --paginate repos/{owner}/{repo}/issues/549/comments?per_page=100") {
		t.Fatalf("expected paginated marker re-query via issue comments API, calls:\n%s", calls)
	}
	if body := readState(t, state, "comment-549-1.md"); !strings.Contains(body, "<!-- upstream-report:test-comment-once -->") {
		t.Fatalf("comment missing idempotency marker:\n%s", body)
	}
}

func TestUpstreamReportCreateRetryIsIdempotentAfterServerSuccess(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-create-once"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("failed create that landed on server should be detected as success: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
	if got := readState(t, state, "comment_count"); got != "" {
		t.Fatalf("unexpected comment_count = %q", got)
	}
	if body := readState(t, state, "issue-body.md"); !strings.Contains(body, "<!-- upstream-report:test-create-once -->") {
		t.Fatalf("created issue body missing idempotency marker:\n%s", body)
	}
}

func TestUpstreamReportAbortsWhenCommentReadbackFails(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_comment_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_view_after_comment_remaining"), []byte("9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-readback-fail", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("failed readback must fail the job rather than resubmit, got success:\n%s", out)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "1" {
		t.Fatalf("comment_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue comment 549") != 1 {
		t.Fatalf("must not resubmit comment when readback failed, calls:\n%s", calls)
	}
	if strings.Count(calls, "issue view 549") != 1 || strings.Count(calls, "issues/549/comments?per_page=100") != 4 {
		t.Fatalf("expected 1 body view + 1 pre-write comments read + 3 readback comment attempts, calls:\n%s", calls)
	}
}

func TestUpstreamReportAbortsWhenCreateViewReadbackFails(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_view_remaining"), []byte("9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-create-readback-fail", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("failed issue view readback must fail the job, got success:\n%s", out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue create") != 1 {
		t.Fatalf("must not create a second mother issue, calls:\n%s", calls)
	}
	if strings.Count(calls, "issue view 77") != 3 {
		t.Fatalf("expected 3 readback attempts, calls:\n%s", calls)
	}
}

func TestUpstreamReportAbortsWhenCreateListReadbackFails(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_list_after_create_remaining"), []byte("9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-create-list-fail", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("failed issue list readback must fail the job, got success:\n%s", out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue create") != 1 {
		t.Fatalf("must not create a second mother issue, calls:\n%s", calls)
	}
	if strings.Count(calls, "/issues?state=open&per_page=100") != 4 {
		t.Fatalf("expected 1 initial list + 3 readback attempts, calls:\n%s", calls)
	}
}

func TestUpstreamReportDoesNotRetryCreateOnEmptyReadback(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "hide_list_after_create_remaining"), []byte("9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-lag", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("inconclusive empty list readback must fail the job, got success:\n%s", out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1 (no blind retry)", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue create") != 1 {
		t.Fatalf("must not create a second issue after empty readback, calls:\n%s", calls)
	}
}

func TestUpstreamReportChecksAllOpenIssuesForMarker(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "after_create_issues"), []byte("10\n77\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "issue-10-body.md"), []byte("旧母单，没有本次标记\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-multi", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("marker in a newer open issue should be found: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue view 10") != 1 || strings.Count(calls, "issue view 77") != 1 {
		t.Fatalf("readback should inspect all open mother issues, calls:\n%s", calls)
	}
}

func TestUpstreamReportDoesNotRetryCreateOnMarkerlessOpenIssue(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "after_create_issues"), []byte("10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "issue-10-body.md"), []byte("别的母单，没有本次标记\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-no-marker", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("markerless open issue after failed create is ambiguous and must fail, got success:\n%s", out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
}

func TestUpstreamReportLargePayloadMarkerReadback(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	large := strings.Repeat("中文报告内容\n", 20000)
	repo := writeReport(t, reports, "repo.md", large)
	if err := os.WriteFile(filepath.Join(state, "fail_create_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-large-create"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("large body readback should find marker without pipefail false negative: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
}

func TestUpstreamReportLargeCommentMarkerReadback(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldComment := strings.Repeat("旧评论内容\n", 12000)
	if err := os.WriteFile(filepath.Join(state, "comment-549-1.md"), []byte(oldComment), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "comment_count"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_comment_after_write_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-large-comment"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("large comments readback should find marker without pipefail false negative: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "2" {
		t.Fatalf("comment_count = %q, want 2", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue comment 549") != 1 {
		t.Fatalf("must not resubmit after large-body readback matched, calls:\n%s", calls)
	}
}

func TestUpstreamReportDefaultMarkerIsStableAcrossReruns(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	content := "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"
	repo := writeReport(t, reports, "repo.md", content)
	wantMarker := fmt.Sprintf("<!-- upstream-report:report-%x -->", sha256.Sum256([]byte(fmt.Sprintf("repo %d\n%s", len(content), content))))
	out, err := runReport(t, script, fakeBin, state, []string{"GITHUB_RUN_ID=12345", "GITHUB_RUN_ATTEMPT=1"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("first run failed: %v\n%s", err, out)
	}
	body := readState(t, state, "issue-body.md")
	if !strings.Contains(body, wantMarker) {
		t.Fatalf("default marker should be SHA-256 of report content, want %s:\n%s", wantMarker, body[:min(len(body), 240)])
	}
	if strings.Contains(body, "attempt-") || strings.Contains(body, "run-12345") {
		t.Fatalf("default marker must not depend on run attempt:\n%s", body[:min(len(body), 200)])
	}
	// 同一份报告在 rerun（GITHUB_RUN_ATTEMPT 变化）时应命中写入前查重并直接跳过，不重复开单/评论。
	out, err = runReport(t, script, fakeBin, state, []string{"GITHUB_RUN_ID=12345", "GITHUB_RUN_ATTEMPT=2"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("rerun should be a no-op success: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "create_count")); got != "1" {
		t.Fatalf("create_count = %q, want 1", got)
	}
	if got := readState(t, state, "comment_count"); got != "" {
		t.Fatalf("rerun must not comment again, comment_count = %q", got)
	}
	// 报告内容变化必须产生不同 SHA-256 标记并按新报告追加评论，不能被旧标记误判为已处理。
	nextContent := "zhiaon/Modules  bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb -> cccccccccccccccccccccccccccccccccccccccc\n"
	if err := os.WriteFile(repo, []byte(nextContent), 0o644); err != nil {
		t.Fatal(err)
	}
	nextMarker := fmt.Sprintf("<!-- upstream-report:report-%x -->", sha256.Sum256([]byte(fmt.Sprintf("repo %d\n%s", len(nextContent), nextContent))))
	if nextMarker == wantMarker {
		t.Fatal("test setup produced identical SHA-256 markers")
	}
	out, err = runReport(t, script, fakeBin, state, []string{"GITHUB_RUN_ID=12345", "GITHUB_RUN_ATTEMPT=3"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("changed report should be processed: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "1" {
		t.Fatalf("changed report comment_count = %q, want 1", got)
	}
	comment := readState(t, state, "comment-77-1.md")
	if !strings.Contains(comment, nextMarker) || strings.Contains(comment, wantMarker) {
		t.Fatalf("changed report should use distinct SHA-256 marker %s:\n%s", nextMarker, comment[:min(len(comment), 240)])
	}
}

func TestUpstreamReportDefaultMarkerHashesModuleAndRepoOrder(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	moduleContent := "上游模块变更哨兵\n  demo.sgmodule sha=1111111111\n"
	repoContent := "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"
	module := writeReport(t, reports, "module.txt", moduleContent)
	repo := writeReport(t, reports, "repo.md", repoContent)
	out, err := runReport(t, script, fakeBin, state, nil, "--module-report", module, "--repo-report", repo)
	if err != nil {
		t.Fatalf("combined report failed: %v\n%s", err, out)
	}
	wantMarker := fmt.Sprintf("<!-- upstream-report:report-%x -->", sha256.Sum256([]byte(fmt.Sprintf("module %d\n%srepo %d\n%s", len(moduleContent), moduleContent, len(repoContent), repoContent))))
	body := readState(t, state, "issue-body.md")
	if !strings.Contains(body, wantMarker) {
		t.Fatalf("combined marker should hash length-prefixed module and repo content, want %s:\n%s", wantMarker, body[:min(len(body), 240)])
	}
}

func TestUpstreamReportDefaultMarkerEncodesSectionsUnambiguously(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	// 旧编码下这两份输入都会拼成 "module\nxrepo\nY"；加长度前缀后必须得到不同标记。
	moduleOnly := writeReport(t, reports, "module-only.txt", "xrepo\nY")
	out, err := runReport(t, script, fakeBin, state, nil, "--module-report", moduleOnly)
	if err != nil {
		t.Fatalf("module-only report failed: %v\n%s", err, out)
	}
	onlyMarker := fmt.Sprintf("<!-- upstream-report:report-%x -->", sha256.Sum256([]byte("module 7\nxrepo\nY")))
	body := readState(t, state, "issue-body.md")
	if !strings.Contains(body, onlyMarker) {
		t.Fatalf("module-only marker should use length-prefixed input %s:\n%s", onlyMarker, body[:min(len(body), 240)])
	}

	otherState := t.TempDir()
	module := writeReport(t, reports, "module.txt", "x")
	repo := writeReport(t, reports, "repo.md", "Y")
	out, err = runReport(t, script, fakeBin, otherState, nil, "--module-report", module, "--repo-report", repo)
	if err != nil {
		t.Fatalf("module+repo report failed: %v\n%s", err, out)
	}
	bothMarker := fmt.Sprintf("<!-- upstream-report:report-%x -->", sha256.Sum256([]byte("module 1\nxrepo 1\nY")))
	if bothMarker == onlyMarker {
		t.Fatal("不同切分不得得到同一标记")
	}
	otherBody := readState(t, otherState, "issue-body.md")
	if !strings.Contains(otherBody, bothMarker) {
		t.Fatalf("module+repo marker should use length-prefixed input %s:\n%s", bothMarker, otherBody[:min(len(otherBody), 240)])
	}
}

func TestUpstreamReportPreWriteCommentDedup(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	env := []string{"UPSTREAM_REPORT_MARKER=test-prewrite-dedup"}
	if out, err := runReport(t, script, fakeBin, state, env, "--repo-report", repo); err != nil {
		t.Fatalf("first run failed: %v\n%s", err, out)
	}
	if out, err := runReport(t, script, fakeBin, state, env, "--repo-report", repo); err != nil {
		t.Fatalf("second run should skip via pre-write marker check: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(readState(t, state, "comment_count")); got != "1" {
		t.Fatalf("comment_count = %q, want 1", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue comment 549") != 1 {
		t.Fatalf("pre-write dedup should skip second comment, calls:\n%s", calls)
	}
}

func TestUpstreamReportDoesNotRetryCommentWhenMarkerAbsent(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "issue"), []byte("549\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "fail_comment_remaining"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-no-land", "UPSTREAM_REPORT_RETRIES=3"}, "--repo-report", repo)
	if err == nil {
		t.Fatalf("failed comment with marker-absent readback must fail, got success:\n%s", out)
	}
	if got := readState(t, state, "comment_count"); got != "" {
		t.Fatalf("comment should not land or be retried, comment_count = %q", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue comment 549") != 1 {
		t.Fatalf("must not resend comment when marker is absent, calls:\n%s", calls)
	}
	if strings.Count(calls, "issue view 549") != 1 || strings.Count(calls, "issues/549/comments?per_page=100") != 2 {
		t.Fatalf("expected 1 pre-write body view + 1 pre-write and 1 readback paginated comments read, calls:\n%s", calls)
	}
	if strings.Contains(calls, "--search") || !strings.Contains(calls, "api --paginate repos/{owner}/{repo}/issues?state=open&per_page=100") {
		t.Fatalf("list query must fetch all open issues with pagination and no search index, calls:\n%s", calls)
	}
	for _, want := range []string{`select(.pull_request == null)`, `test("^上游(模块变更|仓库变更|变更)")`} {
		if !strings.Contains(calls, want) {
			t.Fatalf("list query missing filter %q, calls:\n%s", want, calls)
		}
	}
}

func TestUpstreamReportPreWriteDedupChecksAllOpenIssues(t *testing.T) {
	script, fakeBin, state := setupReportEnv(t)
	reports := t.TempDir()
	for name, content := range map[string]string{
		"issues":            "10\n549\n",
		"issue-10-body.md":  "旧母单，没有本次标记\n",
		"issue-549-body.md": "另一张母单正文\n",
		"comment-549-1.md":  "<!-- upstream-report:test-prewrite-multi -->\n已有报告\n",
	} {
		if err := os.WriteFile(filepath.Join(state, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := writeReport(t, reports, "repo.md", "zhiaon/Modules  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -> bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")
	out, err := runReport(t, script, fakeBin, state, []string{"UPSTREAM_REPORT_MARKER=test-prewrite-multi"}, "--repo-report", repo)
	if err != nil {
		t.Fatalf("marker in a later open mother issue should skip all writes: %v\n%s", err, out)
	}
	if got := readState(t, state, "comment_count"); got != "" {
		t.Fatalf("rerun must not comment again, comment_count = %q", got)
	}
	if got := readState(t, state, "create_count"); got != "" {
		t.Fatalf("rerun must not create another issue, create_count = %q", got)
	}
	calls := readState(t, state, "calls.log")
	if strings.Count(calls, "issue view 10") != 1 || strings.Count(calls, "issue view 549") != 1 ||
		strings.Count(calls, "issues/10/comments?per_page=100") != 1 || strings.Count(calls, "issues/549/comments?per_page=100") != 1 {
		t.Fatalf("pre-write check should inspect body and paginated comments of all open mother issues, calls:\n%s", calls)
	}
	if strings.Contains(calls, "issue comment") || strings.Contains(calls, "issue create") {
		t.Fatalf("pre-write dedup should skip all writes, calls:\n%s", calls)
	}
}

func TestUpstreamWatchWorkflowUsesSingleMotherAndConcurrencyGuard(t *testing.T) {
	raw, err := os.ReadFile(repoPath(t, ".github", "workflows", "upstream-watch.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(raw)
	for _, want := range []string{
		"group: upstream-watch",
		"cancel-in-progress: false",
		"needs: [upstream-sentinel, repo-sentinel]",
		"code: ${{ steps.watch.outputs.code }}",
		"changed: ${{ steps.repo.outputs.changed }}",
		`bash .github/scripts/upstream-report.sh "${args[@]}"`,
	} {
		if !strings.Contains(wf, want) {
			t.Fatalf("workflow missing %q", want)
		}
	}
	if strings.Count(wf, `bash .github/scripts/upstream-report.sh`) != 1 {
		t.Fatal("workflow should have exactly one issue reporting step")
	}
	if strings.Contains(wf, "gh issue create") || strings.Contains(wf, "gh issue comment") {
		t.Fatal("issue writes must live in upstream-report.sh, not parallel workflow jobs")
	}
}
