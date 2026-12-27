import importlib.util
import io
import json
import os
from pathlib import Path
import unittest
from unittest.mock import patch
from urllib.error import HTTPError

spec = importlib.util.spec_from_file_location(
    "report_source_drift", Path(__file__).parents[1] / "scripts" / "report_source_drift.py"
)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

BRANCH = {"kind": "default-branch", "expected": "main", "observed": "Main"}
PATHS = {"kind": "outside-paths", "count": 2, "paths": ["new.sgmodule"], "digest": "a" * 64}
TOKEN = "mock-test-token"


def health(drift=BRANCH, source="sample", status="fallback"):
    return {"sourceHealth": {source: {"status": status, "drift": drift}}}


def existing(drift=BRANCH, state="open"):
    _, _, payload = next(module.pending(health(drift)))
    return {**payload, "user": {"login": "github-actions[bot]"}, "state": state}


def response(doc, status=200):
    data = io.BytesIO(json.dumps(doc).encode())
    data.status = status
    return data


class DriftReportTests(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.dict(os.environ, GITHUB_REPOSITORY="KolaFlow/catalog", GITHUB_TOKEN=TOKEN))
        self.opener = self.enterContext(patch.object(module, "build_opener"))
        self.send = self.opener.return_value.open

    def test_no_api_for_ordinary_failure_or_healthy_source(self):
        doc = health(status="ok")
        doc["sourceHealth"]["other"] = {"status": "fallback", "reason": "HTTP 404"}
        self.assertEqual(module.report(doc), 0)
        self.send.assert_not_called()

    def test_scoped_creation_and_no_redirects(self):
        self.send.side_effect = [response([]), response({"number": 12}, 201)]
        self.assertEqual(module.report(health(PATHS, status="isolated")), 1)
        get, post = [call.args[0] for call in self.send.call_args_list]
        self.assertIn("state=all", get.full_url)
        self.assertEqual(post.full_url, "https://api.github.com/repos/KolaFlow/catalog/issues")
        self.assertEqual(post.get_method(), "POST")
        self.assertEqual(post.get_header("Authorization"), "Bearer " + TOKEN)
        self.assertEqual(set(json.loads(post.data)), {"title", "body"})
        self.assertNotIn(TOKEN, post.data.decode())
        self.assertIsNone(self.opener.call_args.args[0].redirect_request(None))

    def test_dedup_checks_all_pages_and_open_issue_of_same_kind(self):
        old = existing({**BRANCH, "observed": "old"})
        self.send.side_effect = [response([{"user": None}] * 100), response([old])]
        self.assertEqual(module.report(health()), 0)
        self.assertIn("&page=2", self.send.call_args.args[0].full_url)
        self.assertEqual(self.send.call_count, 2)

    def test_closed_exact_evidence_suppressed_but_changes_reported(self):
        prior = existing(PATHS, state="closed")
        self.send.side_effect = [response([prior]), response([prior]), response({"number": 1}, 201)]
        self.assertEqual(module.report(health({**PATHS, "paths": ["other-sample.sgmodule"]})), 0)
        self.assertEqual(module.report(health({**PATHS, "digest": "f" * 64})), 1)

    def test_closed_branch_evidence_uses_both_branch_names(self):
        prior = existing(state="closed")
        self.send.side_effect = [response([prior]), response([prior]), response({}, 201)]
        self.assertEqual(module.report(health()), 0)
        self.assertEqual(module.report(health({**BRANCH, "expected": "other"})), 1)

    def test_different_kind_and_different_source_are_independent(self):
        doc = health(PATHS)
        doc["sourceHealth"].update(health(source="another")["sourceHealth"])
        self.send.side_effect = [response([existing()]), response({}, 201), response({}, 201)]
        self.assertEqual(module.report(doc), 2)

    def test_imitators_pull_requests_and_quotes_cannot_suppress(self):
        known = existing()
        fake = [
            {**known, "user": {"login": "github-actions[bot]-fake"}},
            {**known, "pull_request": {}},
            {**known, "body": "quoted\n" + known["body"]},
        ]
        self.send.side_effect = [response(fake), response({}, 201)]
        self.assertEqual(module.report(health()), 1)

    def test_untrusted_evidence_stays_inside_a_single_json_block(self):
        text = "\n```\n@somebody #123 </details> [x](https://invalid.example)\x00\u202e"
        for drift, key in [({**BRANCH, "observed": text}, "observed"), ({**PATHS, "paths": [text]}, "sample")]:
            _, _, payload = next(module.pending(health(drift)))
            body = payload["body"]
            self.assertEqual(body.count("```"), 2)
            for value in ("@", "#", "</details>", "](https", "\x00", "\u202e"):
                self.assertNotIn(value, body)
            detail = json.loads(body.split("```json\n")[1].split("```")[0])
            self.assertEqual(detail[key], text if key == "observed" else [text])

    def test_malformed_or_wrong_target_never_written(self):
        for doc in (health(source="@bad"), health({**BRANCH, "observed": "main"}),
                    health({**PATHS, "digest": "\n" + "0" * 64}), health({**PATHS, "count": True})):
            with self.assertRaises(ValueError):
                module.report(doc)
        for env in ({"GITHUB_REPOSITORY": "other/catalog"}, {"GITHUB_TOKEN": ""}):
            with patch.dict(os.environ, **env), self.assertRaises(module.ReportError):
                module.report(health())
        self.send.assert_not_called()

    def test_api_failures_fail_the_cli_without_echoing_secrets(self):
        self.send.side_effect = [HTTPError(module.URL, 403, TOKEN, {}, None),
                                 response([]), response({"error": TOKEN}, 503), OSError(TOKEN)]
        with patch("sys.argv", ["report", "health.json"]), patch.object(Path, "read_bytes", return_value=json.dumps(health()).encode()):
            for message in ("HTTP 403", "HTTP 503", "reporting failed"):
                with self.assertRaisesRegex(SystemExit, message) as caught:
                    module.main()
                self.assertNotIn(TOKEN, str(caught.exception))
