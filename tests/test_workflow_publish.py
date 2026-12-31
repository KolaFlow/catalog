import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest

REPO = Path(__file__).parents[1]
WORKFLOW = REPO / ".github" / "workflows" / "catalog-sync.yml"

_spec = importlib.util.spec_from_file_location("publish_manifest", REPO / "scripts" / "publish_manifest.py")
pm = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(pm)


def extract_run_blocks(text):
    lines = text.splitlines()
    blocks = []
    i = 0
    while i < len(lines):
        match = re.match(r"^(\s*)run:\s*\|\s*$", lines[i])
        if not match:
            i += 1
            continue
        i += 1
        raw = []
        while i < len(lines):
            line = lines[i]
            if line.strip() == "":
                raw.append("")
                i += 1
                continue
            if len(line) - len(line.lstrip(" ")) <= len(match.group(1)):
                break
            raw.append(line)
            i += 1
        indents = [len(line) - len(line.lstrip(" ")) for line in raw if line.strip()]
        indent = min(indents) if indents else 0
        blocks.append("\n".join(line[indent:] if line.strip() else "" for line in raw) + "\n")
    return blocks


def git(cwd, *args, check=True):
    return subprocess.run(["git", "-C", str(cwd)] + list(args), capture_output=True, text=True, check=check)


def populate_dist(dist_dir, registry_dir, commit):
    dist_dir.mkdir(parents=True, exist_ok=True)
    (registry_dir / "sources.json").write_text('{"sources":[{"sourceId":"a"}]}\n', encoding="utf-8")
    (registry_dir / "authors.json").write_text('{"authors":{}}\n', encoding="utf-8")
    (registry_dir / "taxonomy.json").write_text('{"version":"1","categories":[]}\n', encoding="utf-8")
    docs = {
        "catalog-audit.json": {"sourceHealth": {"a": {"status": "ok"}}},
        "changelog.json": {"schemaVersion": 1, "events": []},
        "module-notes.json": {"notes": {}},
        "module-blobs.json": {"a": {"m": "sha"}},
        "status.json": {
            "schemaVersion": 1,
            "catalog": {"lastCheckedAt": "2026-12-25T00:00:00Z", "lastSuccessAt": "2026-12-25T00:00:00Z"},
            "linkCheck": {"lastSuccessAt": "2026-12-25T01:00:00Z", "dead": 0},
        },
        "dead-links.json": {"schemaVersion": 1, "count": 0, "deadUrls": []},
    }
    for name, doc in docs.items():
        (dist_dir / name).write_text(json.dumps(doc), encoding="utf-8")
    (dist_dir / "semantic-digest.txt").write_text("d" * 64 + "\n", encoding="utf-8")
    (dist_dir / "catalog-a.json").write_text('{"v":1,"sourceId":"a","fields":[],"rows":[]}', encoding="utf-8")
    (dist_dir / "catalog-index.json").write_text(
        json.dumps({"snapshotVersion": "snap-1", "shards": [{"file": "catalog-a.json"}]}), encoding="utf-8"
    )
    return pm.build(dist_dir, registry_dir, commit)


class WorkflowChecks(unittest.TestCase):
    def test_all_run_blocks_pass_bash_n(self):
        text = WORKFLOW.read_text(encoding="utf-8")
        blocks = extract_run_blocks(text)
        self.assertGreaterEqual(len(blocks), 3)
        for idx, block in enumerate(blocks):
            proc = subprocess.run(["bash", "-n"], input=block, text=True, capture_output=True)
            self.assertEqual(proc.returncode, 0, "run block %d syntax error: %s" % (idx, proc.stderr))

    def test_dispatch_gated_on_business_change(self):
        text = WORKFLOW.read_text(encoding="utf-8")
        self.assertIn(
            "if: steps.publish.outcome == 'success' && steps.publish.outputs.changed == 'true' "
            "&& steps.publish.outputs.producer_sha != ''",
            text,
        )

    def test_health_and_dead_links_schema_simulation(self):
        text = WORKFLOW.read_text(encoding="utf-8")
        publish = next(b for b in extract_run_blocks(text) if "publish_manifest.py" in b)
        start = publish.index('if [ -f catalog/dist/dead-links.json ]')
        end = publish.index('if [ "$changed" = true ]; then')
        fragment = publish[start:end]

        for case in ("missing", "present", "malformed"):
            with self.subTest(case=case), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                runner_temp = root / "runner-temp"
                out = runner_temp / "catalog-snapshot"
                (root / "scripts").mkdir()
                shutil.copyfile(REPO / "scripts" / "update_health.py", root / "scripts" / "update_health.py")
                (root / "catalog" / "dist").mkdir(parents=True)
                out.mkdir(parents=True)
                status = {
                    "schemaVersion": 1,
                    "catalog": {
                        "lastCheckedAt": "2026-12-25T02:00:00Z",
                        "lastSuccessAt": "2026-12-25T01:00:00Z",
                        "fallbackSources": 1,
                        "isolatedSources": 2,
                        "degradedSources": 3,
                    },
                    "linkCheck": {"lastSuccessAt": "2026-12-25T01:00:00Z", "dead": 1},
                    "ruleset": {"lastSuccessAt": "2026-12-20T00:00:00Z"},
                }
                (out / "status.json").write_text(json.dumps(status), encoding="utf-8")
                (out / "catalog-audit.json").write_text(
                    json.dumps({"sourceHealth": {"a": {"status": "fallback"}, "b": {"status": "isolated"}}}),
                    encoding="utf-8",
                )
                dead_file = root / "catalog" / "dist" / "dead-links.json"
                expected_dead = []
                if case == "present":
                    expected_dead = ["https://example.com/a.js"]
                    dead_file.write_text(
                        json.dumps({"schemaVersion": 1, "count": 1, "deadUrls": expected_dead}), encoding="utf-8"
                    )
                elif case == "malformed":
                    dead_file.write_text('{"schemaVersion":1,"deadUrls":"oops"}', encoding="utf-8")

                env = dict(os.environ, RUNNER_TEMP=str(runner_temp), OUT=str(out))
                proc = subprocess.run(["bash", "-c", "set -euo pipefail\n" + fragment], cwd=str(root), env=env, text=True, capture_output=True)
                self.assertEqual(proc.returncode, 0, proc.stderr)

                health = json.loads((root / "catalog" / "health.json").read_text(encoding="utf-8"))
                self.assertEqual(set(health), {"schemaVersion", "status", "sourceHealth", "deadUrls"})
                self.assertEqual(health["schemaVersion"], 1)
                self.assertEqual(health["status"], status)
                self.assertEqual(
                    health["sourceHealth"], {"a": {"status": "fallback"}, "b": {"status": "isolated"}}
                )
                self.assertEqual(health["deadUrls"], expected_dead)
                self.assertLess(len(json.dumps(health).encode()), 256 * 1024)
                # status.json must remain untouched in dist when fragment runs before publish copy.
                self.assertFalse((root / "catalog" / "dist" / "status.json").exists())

    def _setup_repos(self, tmp):
        root = Path(tmp)
        origin = root / "origin.git"
        git(root, "init", "--bare", str(origin))
        seed = root / "seed"
        git(root, "init", "-b", "main", str(seed))
        git(seed, "config", "user.name", "Kolacc")
        git(seed, "config", "user.email", "kolacc@users.noreply.github.com")
        (seed / "README.md").write_text("initial\n", encoding="utf-8")
        (seed / "scripts").mkdir(exist_ok=True)
        shutil.copyfile(REPO / "scripts" / "update_health.py", seed / "scripts" / "update_health.py")
        cat = seed / "catalog"
        populate_dist(cat / "dist", cat, "0" * 40)
        (cat / "health.json").write_text(
            json.dumps({"schemaVersion": 1, "status": {"catalog": {"lastCheckedAt": "2026-12-25T00:00:00Z"}}}),
            encoding="utf-8",
        )
        git(seed, "add", ".")
        git(seed, "commit", "-m", "seed catalog")
        git(seed, "remote", "add", "origin", str(origin))
        git(seed, "push", "origin", "main")
        base = git(seed, "rev-parse", "HEAD").stdout.strip()
        pm.build(cat / "dist", cat, base)
        git(seed, "add", ".")
        git(seed, "commit", "-m", "bind manifest to seed commit")
        git(seed, "push", "origin", "main")
        base = git(seed, "rev-parse", "HEAD").stdout.strip()

        clones = {}
        for name in ("producer", "competitor"):
            path = root / name
            git(root, "clone", "--branch", "main", str(origin), str(path))
            git(path, "config", "user.name", "Kolacc")
            git(path, "config", "user.email", "kolacc@users.noreply.github.com")
            clones[name] = path
        return origin, base, clones

    def _push_fragment(self, workflow_text):
        publish = next(b for b in extract_run_blocks(workflow_text) if "publish_manifest.py" in b)
        start = publish.index("git add -A catalog/dist catalog/health.json")
        return 'BASE="$(git rev-parse HEAD)"\nchanged=false\n' + publish[start:]

    def _run_push_fragment(self, repo, fragment, extra_env=None):
        out_file = repo / "github-output.txt"
        if out_file.exists():
            out_file.unlink()
        env = dict(os.environ, GITHUB_OUTPUT=str(out_file))
        if extra_env:
            env.update(extra_env)
        proc = subprocess.run(
            ["bash", "-c", "set -euo pipefail\n" + fragment],
            cwd=str(repo), env=env, text=True, capture_output=True,
        )
        outputs = {}
        if out_file.exists():
            for line in out_file.read_text(encoding="utf-8").splitlines():
                if "=" in line:
                    k, v = line.split("=", 1)
                    outputs[k] = v
        return proc, outputs

    def test_push_retry_rebase_on_unrelated_upstream_commit(self):
        fragment = self._push_fragment(WORKFLOW.read_text(encoding="utf-8"))
        with tempfile.TemporaryDirectory() as tmp:
            origin, base, repos = self._setup_repos(tmp)
            prod, comp = repos["producer"], repos["competitor"]

            # Producer builds new business status and binds manifest to BASE.
            status_path = prod / "catalog" / "dist" / "status.json"
            st = json.loads(status_path.read_text(encoding="utf-8"))
            st["catalog"]["lastSuccessAt"] = "2026-12-25T03:00:00Z"
            status_path.write_text(json.dumps(st), encoding="utf-8")
            pm.build(prod / "catalog" / "dist", prod / "catalog", base)

            # Competitor advances only README.md on origin/main (outside guarded paths).
            (comp / "README.md").write_text("upstream docs\n", encoding="utf-8")
            git(comp, "add", "README.md")
            git(comp, "commit", "-m", "docs: update readme")
            git(comp, "push", "origin", "main")
            remote_before = git(origin, "rev-parse", "main").stdout.strip()

            proc, outputs = self._run_push_fragment(prod, fragment)
            self.assertEqual(proc.returncode, 0, proc.stderr + proc.stdout)
            remote_after = git(origin, "rev-parse", "main").stdout.strip()
            self.assertNotEqual(remote_after, remote_before)
            head = git(prod, "rev-parse", "HEAD").stdout.strip()
            self.assertEqual(head, remote_after)
            self.assertEqual(outputs["producer_sha"], head)

            # Server validate_producer contract: registryCommit is ancestor of pinned producer_sha
            # and registry files at registryCommit match bytes in catalog/dist.
            git(prod, "merge-base", "--is-ancestor", base, head)
            manifest = json.loads(git(prod, "show", "%s:catalog/dist/producer-manifest.json" % head).stdout)
            self.assertEqual(manifest["registryCommit"], base)
            for name, orig in (("registry.json", "sources.json"), ("authors.json", "authors.json"), ("taxonomy.json", "taxonomy.json")):
                self.assertEqual(
                    git(prod, "show", "%s:catalog/%s" % (base, orig)).stdout,
                    git(prod, "show", "%s:catalog/dist/%s" % (head, name)).stdout,
                )
            # Competitor's README change survived rebase and push.
            self.assertEqual((prod / "README.md").read_text(encoding="utf-8"), "upstream docs\n")

    def test_push_retry_health_only_keeps_previous_producer_sha(self):
        fragment = self._push_fragment(WORKFLOW.read_text(encoding="utf-8"))
        with tempfile.TemporaryDirectory() as tmp:
            _, base, repos = self._setup_repos(tmp)
            prod = repos["producer"]
            health = json.loads((prod / "catalog" / "health.json").read_text(encoding="utf-8"))
            health["status"]["catalog"]["lastCheckedAt"] = "2026-12-25T04:00:00Z"
            (prod / "catalog" / "health.json").write_text(json.dumps(health), encoding="utf-8")
            proc, outputs = self._run_push_fragment(prod, fragment)
            self.assertEqual(proc.returncode, 0, proc.stderr + proc.stdout)
            self.assertEqual(outputs["producer_sha"], base)
            self.assertNotIn("drift_commit", outputs)

    def test_health_only_drift_binds_report_to_pushed_health_without_dispatch(self):
        workflow = WORKFLOW.read_text(encoding="utf-8")
        with tempfile.TemporaryDirectory() as tmp:
            origin, base, repos = self._setup_repos(tmp)
            prod = repos["producer"]
            path = prod / "catalog" / "health.json"
            health = json.loads(path.read_text(encoding="utf-8"))
            health["sourceHealth"] = {"a": {"status": "fallback", "drift": {
                "kind": "default-branch", "expected": "main", "observed": "trunk",
            }}}
            path.write_text(json.dumps(health), encoding="utf-8")
            proc, outputs = self._run_push_fragment(prod, self._push_fragment(workflow))
            self.assertEqual(proc.returncode, 0, proc.stderr + proc.stdout)
            head = git(origin, "rev-parse", "main").stdout.strip()
            self.assertNotEqual(head, base)
            self.assertEqual(outputs["drift_commit"], head)
            self.assertEqual(outputs["producer_sha"], base)
            self.assertEqual(outputs["changed"], "false")
        build, report = workflow.split("  report-source-drift:", 1)
        self.assertIn("--previous-health catalog/health.json", build)
        self.assertNotIn("issues: write", build)
        self.assertIn("github.repository == 'KolaFlow/catalog'", report)
        self.assertIn("github.ref == 'refs/heads/main'", report)
        self.assertIn("ref: ${{ needs.sync.outputs.drift_commit }}", report)
        self.assertIn("issues: write", report)
        self.assertNotIn("contents: write", report)

    def test_push_retry_aborts_when_upstream_dist_advanced(self):
        fragment = self._push_fragment(WORKFLOW.read_text(encoding="utf-8"))
        with tempfile.TemporaryDirectory() as tmp:
            origin, _, repos = self._setup_repos(tmp)
            prod, comp = repos["producer"], repos["competitor"]
            (prod / "catalog" / "health.json").write_text('{"schemaVersion":1,"local":true}\n', encoding="utf-8")

            comp_status = comp / "catalog" / "dist" / "status.json"
            comp_status.write_text('{"upstream":"link-check-update"}\n', encoding="utf-8")
            git(comp, "add", "catalog/dist/status.json")
            git(comp, "commit", "-m", "chore: concurrent link check")
            git(comp, "push", "origin", "main")

            proc, _ = self._run_push_fragment(prod, fragment)
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("discard stale build", proc.stdout + proc.stderr)
            remote_status = git(origin, "show", "main:catalog/dist/status.json").stdout
            self.assertEqual(json.loads(remote_status), {"upstream": "link-check-update"})
            self.assertFalse((prod / ".git" / "rebase-merge").exists())
            self.assertFalse((prod / ".git" / "rebase-apply").exists())

    def test_push_retry_remerges_health_conflict_preserving_concurrent_sections(self):
        fragment = self._push_fragment(WORKFLOW.read_text(encoding="utf-8"))
        with tempfile.TemporaryDirectory() as tmp:
            origin, base, repos = self._setup_repos(tmp)
            prod, comp = repos["producer"], repos["competitor"]
            runner_temp = Path(tmp) / "runner-temp"
            payload_dir = runner_temp / "health-sync-payload"
            payload_dir.mkdir(parents=True)

            prod_h = json.loads((prod / "catalog" / "health.json").read_text(encoding="utf-8"))
            prod_h.setdefault("status", {}).setdefault("linkCheck", {"lastSuccessAt": "2026-12-25T01:00:00Z"})
            new_catalog = {
                "snapshotVersion": "snap-rebase",
                "lastCheckedAt": "2026-12-25T06:00:00Z",
                "lastSuccessAt": "2026-12-25T06:00:00Z",
            }
            prod_h["status"]["catalog"] = new_catalog
            (prod / "catalog" / "health.json").write_text(
                json.dumps(prod_h, indent=2) + "\n", encoding="utf-8"
            )
            (payload_dir / "status.json").write_text(
                json.dumps({"catalog": new_catalog, "linkCheck": {"lastSuccessAt": "2026-12-25T01:00:00Z"}}),
                encoding="utf-8",
            )
            (payload_dir / "catalog-audit.json").write_text(json.dumps({"sourceHealth": {}}), encoding="utf-8")
            (payload_dir / "dead-links.json").write_text(json.dumps({"deadUrls": []}), encoding="utf-8")

            # Competitor rewrites health.json formatting (compact) and updates linkCheck/deadUrls,
            # guaranteeing a line-level conflict on rebase while touching no business dist file.
            comp_h = json.loads((comp / "catalog" / "health.json").read_text(encoding="utf-8"))
            comp_h.setdefault("status", {})["linkCheck"] = {
                "lastSuccessAt": "2026-12-25T05:30:00Z", "dead": 3,
            }
            comp_h["deadUrls"] = ["https://example.com/concurrent-dead.js"]
            (comp / "catalog" / "health.json").write_text(
                json.dumps(comp_h, separators=(",", ":")) + "\n", encoding="utf-8"
            )
            git(comp, "add", "catalog/health.json")
            git(comp, "commit", "-m", "chore: concurrent link health observation")
            git(comp, "push", "origin", "main")

            proc, outputs = self._run_push_fragment(
                prod, fragment, extra_env={"RUNNER_TEMP": str(runner_temp)}
            )
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertFalse((prod / ".git" / "rebase-merge").exists())
            self.assertFalse((prod / ".git" / "rebase-apply").exists())
            self.assertEqual(git(prod, "rev-parse", "HEAD").stdout.strip(), git(origin, "rev-parse", "main").stdout.strip())
            self.assertEqual(
                outputs["producer_sha"],
                git(prod, "log", "-1", "--format=%H", "--", "catalog/dist/producer-manifest.json").stdout.strip(),
            )
            merged_h = json.loads((prod / "catalog" / "health.json").read_text(encoding="utf-8"))
            self.assertEqual(merged_h["status"]["catalog"]["snapshotVersion"], "snap-rebase")
            self.assertEqual(merged_h["status"]["linkCheck"]["lastSuccessAt"], "2026-12-25T05:30:00Z")
            self.assertEqual(merged_h["deadUrls"], ["https://example.com/concurrent-dead.js"])

    def test_push_retry_stops_after_three_failed_pushes(self):
        fragment = self._push_fragment(WORKFLOW.read_text(encoding="utf-8"))
        with tempfile.TemporaryDirectory() as tmp:
            origin, _, repos = self._setup_repos(tmp)
            prod = repos["producer"]
            counter = origin / "push-attempts.txt"
            hook = origin / "hooks" / "pre-receive"
            hook.write_text('#!/bin/sh\necho attempt >> "%s"\nexit 1\n' % counter, encoding="utf-8")
            hook.chmod(0o755)

            (prod / "catalog" / "health.json").write_text('{"schemaVersion":1,"health":2}\n', encoding="utf-8")
            proc, _ = self._run_push_fragment(prod, fragment)
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("连续三次推送", proc.stdout + proc.stderr)
            self.assertEqual(len(counter.read_text(encoding="utf-8").splitlines()), 3)


if __name__ == "__main__":
    unittest.main()
