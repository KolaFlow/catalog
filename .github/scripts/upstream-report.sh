#!/usr/bin/env bash
# 把模块级与仓库级上游哨兵报告汇总到同一张 open 母单。
# 调用方通过 --module-report / --repo-report 传入非空报告文件；两者都没有时不做任何事。
# 同一上游变更只保留一张 open 母单：已有 open 母单时追加评论，没有才新建；
# 同一份报告（相同内容标记）已落库时跳过，写入失败后只回查确认、不自动重试。
set -euo pipefail

module_report=""
repo_report=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --module-report)
      module_report="${2:-}"
      shift 2
      ;;
    --repo-report)
      repo_report="${2:-}"
      shift 2
      ;;
    *)
      echo "未知参数：$1" >&2
      exit 2
      ;;
  esac
done

if [ -z "$module_report" ] && [ -z "$repo_report" ]; then
  exit 0
fi

for report in "$module_report" "$repo_report"; do
  if [ -n "$report" ] && [ ! -s "$report" ]; then
    echo "报告文件不存在或为空：$report" >&2
    exit 2
  fi
done

retries="${UPSTREAM_REPORT_RETRIES:-3}"
retry_delay="${UPSTREAM_REPORT_RETRY_DELAY:-3}"
retry() {
  local attempt=1
  local rc=0
  while :; do
    if "$@"; then
      return 0
    else
      rc=$?
    fi
    if [ "$attempt" -ge "$retries" ]; then
      return "$rc"
    fi
    sleep "$retry_delay"
    attempt=$((attempt + 1))
  done
}

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT
body="$tmp_dir/body.md"
now="$(TZ="${TZ:-Asia/Shanghai}" date '+%F %H:%M %Z')"
today="$(TZ="${TZ:-Asia/Shanghai}" date '+%F')"
sha256_hex() {
  if command -v sha256sum >/dev/null 2>&1; then
    LC_ALL=C sha256sum | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    LC_ALL=C shasum -a 256 | awk '{print $1}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 | awk '{print $NF}'
  else
    echo "缺少 SHA-256 摘要工具：需要 sha256sum、shasum 或 openssl" >&2
    return 1
  fi
}

if [ -n "${UPSTREAM_REPORT_MARKER:-}" ]; then
  run_marker="$UPSTREAM_REPORT_MARKER"
else
  # 标记由报告内容的 SHA-256 稳定派生，不依赖 GITHUB_RUN_ATTEMPT：同一份报告重跑得到同一标记，
  # 用于写入前查重与失败后回查，避免 rerun 重复开单或重复评论；SHA-256 避免弱校验和碰撞误跳过报告。
  # 每段附带 type 与字节长度，避免不同切分方式拼出同一哈希输入（如模块内容含 "repo\n"）。
  if ! digest="$({
    if [ -n "$module_report" ]; then
      module_bytes="$(LC_ALL=C wc -c < "$module_report" | awk '{print $1}')"
      if ! printf '%s' "$module_bytes" | grep -Eq '^[0-9]+$'; then
        echo "无法读取模块报告字节数" >&2
        exit 2
      fi
      printf 'module %s\n' "$module_bytes"
      cat "$module_report"
    fi
    if [ -n "$repo_report" ]; then
      repo_bytes="$(LC_ALL=C wc -c < "$repo_report" | awk '{print $1}')"
      if ! printf '%s' "$repo_bytes" | grep -Eq '^[0-9]+$'; then
        echo "无法读取仓库报告字节数" >&2
        exit 2
      fi
      printf 'repo %s\n' "$repo_bytes"
      cat "$repo_report"
    fi
  } | sha256_hex)"; then
    echo "无法计算报告内容的 SHA-256 摘要" >&2
    exit 2
  fi
  if [ "${#digest}" -ne 64 ]; then
    echo "报告内容摘要长度异常：${digest}" >&2
    exit 2
  fi
  case "$digest" in
    *[!0123456789abcdef]*)
      echo "报告内容摘要包含非法字符：${digest}" >&2
      exit 2
      ;;
  esac
  run_marker="report-${digest}"
fi
marker_html="<!-- upstream-report:${run_marker} -->"

case_contains_marker() {
  case "$1" in
    *"$marker_html"*) return 0 ;;
    *) return 1 ;;
  esac
}

format_module_report() {
  local file="$1"
  local changed_lines
  changed_lines="$(awk '
    /^\[相对基线的变化\]/ { flag=1; next }
    /^\[/ { flag=0 }
    flag && NF { print }
  ' "$file")"
  local change_count
  change_count="$(printf '%s\n' "$changed_lines" | grep -c '^[[:space:]]*- ' || true)"
  local total_count
  total_count="$(awk '
    /^\[采集\]/ { flag=1; next }
    /^\[/ { flag=0 }
    flag && /\.sgmodule/ { c++ }
    END { print c+0 }
  ' "$file")"

  echo "| 指标 | 数值 |"
  echo "| --- | --- |"
  echo "| 已采集模块 | ${total_count} |"
  echo "| 相对基线变更 | ${change_count} |"
  echo
  if [ "$change_count" -gt 0 ]; then
    echo "> [!IMPORTANT]"
    echo "> **检测到实质变更（${change_count} 条）**"
    echo
    printf '%s\n' "$changed_lines"
  else
    echo "> [!NOTE]"
    echo "> 本次无相对基线的实质变更。"
  fi
  echo
  echo "<details>"
  echo "<summary>展开完整采集明细与原始报告（${total_count} 个模块）</summary>"
  echo
  echo '```text'
  cat "$file"
  echo '```'
  echo
  echo "</details>"
}

{
  echo "$marker_html"
  echo
  echo "## 上游变更报告 · ${now}"
  echo
  echo "> 提示：本 Issue 仅用于人工核定上游哨兵变化；小程序「更新」页的模块变动时间线请直接消费 \`catalog/dist/status.json\` 与 \`catalog/dist/changelog.json\`。"
  if [ -n "$module_report" ]; then
    echo
    echo "### 模块级：zhiaon/Modules 内容指纹"
    echo
    format_module_report "$module_report"
    echo
    echo '> 基线与判定规则见 `internal/upstream/watch.go`；核定后请在 PR 中更新 `rulesets/upstream-baseline.json` 并关闭本 issue。'
  fi
  if [ -n "$repo_report" ]; then
    echo
    echo "### 仓库级：上游仓库最新提交"
    echo
    cat "$repo_report"
  fi
  echo
  echo '> 本任务零模型调用，不修改模块、不改 REJECT / DIRECT 结论。'
} > "$body"

list_mother_issues() {
  # 用仓库 issue API 分页而不是搜索索引（搜索索引存在同步延迟，且列表必须完整，不能以单页上限判断不存在）。
  # 兼容历史标题「上游模块变更」「上游仓库变更」以及新的统一标题「上游变更」；排除 PR。
  local numbers=""
  if ! numbers="$(retry gh api --paginate "repos/{owner}/{repo}/issues?state=open&per_page=100" \
    --jq '.[] | select(.pull_request == null) | select(.title | test("^上游(模块变更|仓库变更|变更)")) | .number')"; then
    return 1
  fi
  if [ -z "$numbers" ]; then
    return 0
  fi
  printf '%s\n' "$numbers" | awk 'NF && !seen[$0]++' | sort -n
}

# 返回 0=找到标记，1=确认没有标记，2=回查失败无法确认。
issue_body_has_marker() {
  local number="$1"
  local issue_body=""
  if ! issue_body="$(retry gh issue view "$number" --json body --jq .body)"; then
    return 2
  fi
  if case_contains_marker "$issue_body"; then
    return 0
  fi
  return 1
}

issue_comments_have_marker() {
  local number="$1"
  local comments=""
  # 分页读取全部评论，避免长评论线程中较早的标记因评论 API 单页上限被漏判。
  if ! comments="$(retry gh api --paginate "repos/{owner}/{repo}/issues/${number}/comments?per_page=100" --jq '.[].body')"; then
    return 2
  fi
  if case_contains_marker "$comments"; then
    return 0
  fi
  return 1
}

post_comment() {
  local number="$1"
  local rc=0
  local check=0
  if gh issue comment "$number" --body-file "$body"; then
    return 0
  else
    rc=$?
  fi
  # 写入失败后只做回查确认：找到本次标记视为成功；查重失败或无法确认时返回原始错误，不自动重发。
  issue_comments_have_marker "$number" || check=$?
  if [ "$check" -eq 0 ]; then
    return 0
  fi
  return "$rc"
}

create_issue() {
  local rc=0
  local numbers=""
  local number=""
  local check=0
  if gh issue create --title "上游变更 · ${today}" --body-file "$body" --label "待确认"; then
    return 0
  else
    rc=$?
  fi
  # 创建失败后检查所有匹配的 open 母单是否已有本次标记；已落库则视为成功。
  # 查重失败或任何母单里都没有本次标记时，不能证明创建未发生，返回原始错误且不自动重复创建。
  if numbers="$(list_mother_issues)"; then
    while IFS= read -r number; do
      [ -n "$number" ] || continue
      check=0
      issue_body_has_marker "$number" || check=$?
      if [ "$check" -eq 0 ]; then
        return 0
      fi
    done <<< "$numbers"
  fi
  return "$rc"
}

numbers="$(list_mother_issues)"
first_number=""
while IFS= read -r number; do
  [ -n "$number" ] || continue
  if [ -z "$first_number" ]; then
    first_number="$number"
  fi
  # 写入前查重：同一份报告可能在上一次运行已落库为母单正文或评论，查到后直接跳过。
  check=0
  issue_body_has_marker "$number" || check=$?
  if [ "$check" -eq 0 ]; then
    exit 0
  fi
  if [ "$check" -eq 2 ]; then
    echo "写入前查重失败：无法读取 issue #${number} 正文" >&2
    exit 1
  fi
  check=0
  issue_comments_have_marker "$number" || check=$?
  if [ "$check" -eq 0 ]; then
    exit 0
  fi
  if [ "$check" -eq 2 ]; then
    echo "写入前查重失败：无法读取 issue #${number} 评论" >&2
    exit 1
  fi
done <<< "$numbers"

if [ -n "$first_number" ]; then
  post_comment "$first_number"
else
  create_issue
fi
