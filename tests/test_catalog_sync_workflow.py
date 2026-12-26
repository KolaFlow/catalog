from __future__ import annotations

import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile
import unittest

REPO = Path(__file__).resolve().parents[1]
WORKFLOW = REPO / ".github" / "workflows" / "catalog-sync.yml"


def extract_dispatch_step(text: str) -> tuple[str, str]:
    """Return (step_yaml, run_script) for the repository_dispatch step."""
    lines = text.splitlines()
    start = None
    step_indent = 0
    for i, line in enumerate(lines):
        match = re.match(r"^(\s*)-\s+name:\s*.*miniapp-server.*$", line)
        if match:
            start = i
            step_indent = len(match.group(1))
            break
    if start is None:
        raise AssertionError("dispatch step not found in catalog-sync.yml")

    end = len(lines)
    for i in range(start + 1, len(lines)):
        line = lines[i]
        if line.strip() == "":
            continue
        if re.match(rf"^\s{{0,{step_indent}}}-\s+", line):
            end = i
            break
        if len(line) - len(line.lstrip(" ")) <= step_indent and not line.lstrip().startswith("#"):
            end = i
            break

    step_lines = lines[start:end]
    step_yaml = "\n".join(step_lines) + "\n"

    run_idx = None
    run_indent = 0
    for i, line in enumerate(step_lines):
        match = re.match(r"^(\s*)run:\s*\|\s*$", line)
        if match:
            run_idx = i
            run_indent = len(match.group(1))
            break
    if run_idx is None:
        raise AssertionError("run block not found in dispatch step")

    raw: list[str] = []
    for line in step_lines[run_idx + 1 :]:
        if line.strip() == "":
            raw.append("")
            continue
        if len(line) - len(line.lstrip(" ")) <= run_indent:
            break
        raw.append(line)

    indents = [len(line) - len(line.lstrip(" ")) for line in raw if line.strip()]
    indent = min(indents) if indents else 0
    script = "\n".join(line[indent:] if line.strip() else "" for line in raw) + "\n"
    return step_yaml, script


def write_executable(path: Path, content: str) -> None:
    path.write_text(content, encoding="utf-8")
    path.chmod(path.stat().st_mode | stat.S_IXUSR)


class CatalogSyncWorkflowTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.workflow_text = WORKFLOW.read_text(encoding="utf-8")
        cls.step_yaml, cls.dispatch_script = extract_dispatch_step(cls.workflow_text)

    def test_no_stale_schedule_comments(self) -> None:
        for stale in ("15 分钟", "15-minute", "每 6 小时"):
            self.assertNotIn(stale, self.workflow_text, f"stale comment found: {stale}")

    def test_dispatch_script_passes_bash_n(self) -> None:
        proc = subprocess.run(["bash", "-n"], input=self.dispatch_script, text=True, capture_output=True)
        self.assertEqual(proc.returncode, 0, proc.stderr)

    def test_dispatch_required_and_error_reporting_contract(self) -> None:
        self.assertIn("DISPATCH_REQUIRED: ${{ vars.SERVER_DISPATCH_REQUIRED }}", self.step_yaml)
        self.assertIn("DISPATCH_TOKEN: ${{ secrets.SERVER_DISPATCH_TOKEN }}", self.step_yaml)
        self.assertIn("if [ \"${DISPATCH_REQUIRED:-0}\" = \"1\" ]; then", self.dispatch_script)
        self.assertIn("::error title=Catalog dispatch failed::", self.dispatch_script)
        self.assertIn('>> "$GITHUB_STEP_SUMMARY"', self.dispatch_script)
        self.assertGreaterEqual(self.dispatch_script.count("exit 1"), 2)
        self.assertIn("--retry 3 --retry-all-errors --retry-delay 2", self.dispatch_script)

    def test_telegram_alert_gated_on_both_secrets(self) -> None:
        self.assertIn("TG_CHANNEL_BOT_TOKEN: ${{ secrets.TG_CHANNEL_BOT_TOKEN }}", self.step_yaml)
        self.assertIn("TG_ALERT_CHAT_ID: ${{ secrets.TG_ALERT_CHAT_ID }}", self.step_yaml)
        self.assertIn('if [ -z "${TG_CHANNEL_BOT_TOKEN:-}" ] || [ -z "${TG_CHANNEL_BOT_TOKEN//[[:space:]]/}" ]', self.dispatch_script)
        self.assertIn('|| [ -z "${TG_ALERT_CHAT_ID:-}" ] || [ -z "${TG_ALERT_CHAT_ID//[[:space:]]/}" ]; then', self.dispatch_script)
        # Ensure stderr from Telegram curl is suppressed so bot token URL cannot leak.
        self.assertIn("2>/dev/null || true", self.dispatch_script)

    def test_no_secret_interpolation_or_echo_in_run_script(self) -> None:
        self.assertNotIn("${{", self.dispatch_script)
        for line in self.dispatch_script.splitlines():
            stripped = line.strip()
            if stripped.startswith(("echo ", "printf ")):
                for secret_var in ("DISPATCH_TOKEN", "TG_CHANNEL_BOT_TOKEN", "TG_ALERT_CHAT_ID"):
                    self.assertIsNone(
                        re.search(rf"\$(?:\{{{secret_var}\b|{secret_var}\b)", stripped),
                        f"secret value expanded in line: {stripped}",
                    )

    def _run_dispatch(
        self,
        *,
        dispatch_token: str,
        dispatch_required: str,
        tg_token: str = "",
        tg_chat_id: str = "",
        dispatch_http: str = "204",
        dispatch_exit: int = 0,
        tg_http: str = "200",
        tg_exit: int = 0,
    ) -> tuple[subprocess.CompletedProcess[str], str, list[dict[str, object]]]:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dist = root / "catalog" / "dist"
            dist.mkdir(parents=True)
            (dist / "catalog-index.json").write_text(
                json.dumps(
                    {
                        "snapshotVersion": "snap-20261226",
                        "summary": {"totalSources": 12, "totalModules": 345},
                    }
                ),
                encoding="utf-8",
            )
            (dist / "producer-manifest.json").write_text('{"schemaVersion":1}\n', encoding="utf-8")

            bin_dir = root / "bin"
            bin_dir.mkdir()
            calls_log = root / "curl-calls.jsonl"
            summary = root / "step-summary.md"

            write_executable(
                bin_dir / "sha256sum",
                """#!/usr/bin/env bash
python3 - "$1" <<'PY'
import hashlib, sys
p = sys.argv[1]
with open(p, "rb") as f:
    print(f"{hashlib.sha256(f.read()).hexdigest()}  {p}")
PY
""",
            )
            write_executable(
                bin_dir / "curl",
                """#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
url = args[-1] if args else ""
is_tg = "api.telegram.org" in url
log_path = os.environ["CURL_CALLS_LOG"]
record = {
    "target": "telegram" if is_tg else "github_dispatch",
    "has_payload": "-d" in args or "--data-urlencode" in args,
}
with open(log_path, "a", encoding="utf-8") as f:
    f.write(json.dumps(record) + "\\n")
if is_tg:
    sys.stdout.write(os.environ["MOCK_TG_HTTP"])
    sys.stderr.write(f"simulated tg stderr {url}\\n")
    sys.exit(int(os.environ["MOCK_TG_EXIT"]))
sys.stdout.write(os.environ["MOCK_DISPATCH_HTTP"])
sys.exit(int(os.environ["MOCK_DISPATCH_EXIT"]))
""",
            )

            env = {
                **os.environ,
                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                "PRODUCER_SHA": "deadbeef" * 5,
                "DISPATCH_TOKEN": dispatch_token,
                "DISPATCH_REQUIRED": dispatch_required,
                "TG_CHANNEL_BOT_TOKEN": tg_token,
                "TG_ALERT_CHAT_ID": tg_chat_id,
                "WORKFLOW_RUN_URL": "https://github.com/KolaFlow/catalog/actions/runs/42",
                "REPOSITORY": "KolaFlow/catalog",
                "GITHUB_STEP_SUMMARY": str(summary),
                "CURL_CALLS_LOG": str(calls_log),
                "MOCK_DISPATCH_HTTP": dispatch_http,
                "MOCK_DISPATCH_EXIT": str(dispatch_exit),
                "MOCK_TG_HTTP": tg_http,
                "MOCK_TG_EXIT": str(tg_exit),
            }
            proc = subprocess.run(
                ["bash", "-c", self.dispatch_script],
                cwd=str(root),
                env=env,
                text=True,
                capture_output=True,
            )
            summary_text = summary.read_text(encoding="utf-8") if summary.exists() else ""
            calls = (
                [json.loads(line) for line in calls_log.read_text(encoding="utf-8").splitlines() if line]
                if calls_log.exists()
                else []
            )
            return proc, summary_text, calls

    def test_missing_token_required_fails_fast_without_tg(self) -> None:
        proc, summary, calls = self._run_dispatch(dispatch_token="", dispatch_required="1")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("::error title=Catalog dispatch failed::", proc.stdout)
        self.assertIn("SERVER_DISPATCH_REQUIRED=1", proc.stdout)
        self.assertIn("### 跨仓通知", summary)
        self.assertIn("snap-20261226", summary)
        self.assertEqual(calls, [])

    def test_whitespace_token_required_sends_tg_alert_when_configured(self) -> None:
        tg_token = "tg-bot-secret-99999"
        proc, summary, calls = self._run_dispatch(
            dispatch_token="   ",
            dispatch_required="1",
            tg_token=tg_token,
            tg_chat_id="-1001234567890",
        )
        self.assertEqual(proc.returncode, 1)
        self.assertIn("::error title=Catalog dispatch failed::", proc.stdout)
        self.assertIn("### 跨仓通知", summary)
        self.assertEqual([c["target"] for c in calls], ["telegram"])
        combined = proc.stdout + proc.stderr + summary
        self.assertNotIn(tg_token, combined)

    def test_missing_token_optional_warns_and_exits_zero(self) -> None:
        proc, summary, calls = self._run_dispatch(
            dispatch_token="",
            dispatch_required="0",
            tg_token="tg-bot-secret-99999",
            tg_chat_id="-1001234567890",
        )
        self.assertEqual(proc.returncode, 0)
        self.assertIn("::warning title=Catalog dispatch skipped::", proc.stdout)
        self.assertIn("跳过", summary)
        self.assertEqual(calls, [])

    def test_dispatch_failure_triggers_non_fatal_tg_alert_and_hides_secrets(self) -> None:
        dispatch_token = "ghp_super_secret_dispatch_token_123"
        tg_token = "tg_super_secret_bot_token_456"
        proc, summary, calls = self._run_dispatch(
            dispatch_token=dispatch_token,
            dispatch_required="1",
            tg_token=tg_token,
            tg_chat_id="-100987654321",
            dispatch_http="403",
            dispatch_exit=22,
            tg_http="500",
            tg_exit=0,
        )
        self.assertEqual(proc.returncode, 1)
        self.assertIn("::error title=Catalog dispatch failed::", proc.stdout)
        self.assertIn("HTTP 403", proc.stdout)
        self.assertIn("::warning title=Telegram alert failed::", proc.stdout)
        self.assertIn("### 跨仓通知", summary)
        self.assertIn("`403`", summary)
        self.assertEqual([c["target"] for c in calls], ["github_dispatch", "telegram"])
        combined = proc.stdout + proc.stderr + summary
        self.assertNotIn(dispatch_token, combined)
        self.assertNotIn(tg_token, combined)

    def test_dispatch_non_2xx_redirect_fails_with_alert(self) -> None:
        dispatch_token = "ghp_super_secret_dispatch_token_301"
        tg_token = "tg_super_secret_bot_token_301"
        proc, summary, calls = self._run_dispatch(
            dispatch_token=dispatch_token,
            dispatch_required="1",
            tg_token=tg_token,
            tg_chat_id="-100301301",
            dispatch_http="301",
            dispatch_exit=0,
            tg_http="200",
            tg_exit=0,
        )
        self.assertEqual(proc.returncode, 1)
        self.assertIn("::error title=Catalog dispatch failed::", proc.stdout)
        self.assertIn("HTTP 301", proc.stdout)
        self.assertIn("### 跨仓通知", summary)
        self.assertIn("`301`", summary)
        self.assertEqual([c["target"] for c in calls], ["github_dispatch", "telegram"])
        combined = proc.stdout + proc.stderr + summary
        self.assertNotIn(dispatch_token, combined)
        self.assertNotIn(tg_token, combined)

    def test_missing_token_unset_required_warns_and_exits_zero(self) -> None:
        proc, summary, calls = self._run_dispatch(
            dispatch_token="",
            dispatch_required="",
            tg_token="tg-bot-secret-99999",
            tg_chat_id="-1001234567890",
        )
        self.assertEqual(proc.returncode, 0)
        self.assertIn("::warning title=Catalog dispatch skipped::", proc.stdout)
        self.assertIn("跳过", summary)
        self.assertEqual(calls, [])

    def test_partial_or_whitespace_tg_secrets_skip_alert(self) -> None:
        cases = (
            ("tg-only-token", ""),
            ("", "-100123456"),
            ("   ", "-100123456"),
            ("tg-only-token", "   "),
        )
        for tg_token, tg_chat_id in cases:
            with self.subTest(tg_token=bool(tg_token.strip()), tg_chat_id=bool(tg_chat_id.strip())):
                proc, summary, calls = self._run_dispatch(
                    dispatch_token="",
                    dispatch_required="1",
                    tg_token=tg_token,
                    tg_chat_id=tg_chat_id,
                )
                self.assertEqual(proc.returncode, 1)
                self.assertIn("::error title=Catalog dispatch failed::", proc.stdout)
                self.assertIn("### 跨仓通知", summary)
                self.assertEqual(calls, [])

    def test_dispatch_success_writes_summary_without_tg(self) -> None:
        dispatch_token = "ghp_super_secret_dispatch_token_789"
        proc, summary, calls = self._run_dispatch(
            dispatch_token=dispatch_token,
            dispatch_required="1",
            tg_token="tg_unused_token",
            tg_chat_id="-100111222333",
            dispatch_http="204",
            dispatch_exit=0,
        )
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertIn("已派发", summary)
        self.assertIn("`204`", summary)
        self.assertEqual([c["target"] for c in calls], ["github_dispatch"])
        self.assertNotIn(dispatch_token, proc.stdout + proc.stderr + summary)


if __name__ == "__main__":
    unittest.main()
