from __future__ import annotations

import copy
import hashlib
import itertools
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest

REPO = Path(__file__).resolve().parents[1]
SCRIPT = REPO / "scripts" / "update_health.py"

sys.path.insert(0, str(REPO / "scripts"))
import update_health as uh  # noqa: E402


def clean_env(extra=None):
    env = {
        k: v
        for k, v in os.environ.items()
        if k.lower() not in ("http_proxy", "https_proxy", "all_proxy", "git_dir", "git_work_tree")
    }
    env["PYTHONDONTWRITEBYTECODE"] = "1"
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    env["GIT_TERMINAL_PROMPT"] = "0"
    env["http_proxy"] = ""
    env["https_proxy"] = ""
    if extra:
        env.update(extra)
    return env


def run_cli(*args, cwd=None, check=False, env=None):
    proc = subprocess.run(
        [sys.executable, "-B", str(SCRIPT)] + [str(a) for a in args],
        cwd=str(cwd) if cwd else str(REPO),
        env=clean_env(env),
        text=True,
        capture_output=True,
    )
    if check and proc.returncode != 0:
        raise AssertionError(f"CLI failed ({proc.returncode}): {proc.stdout}\n{proc.stderr}")
    return proc


def git(cwd, *args, check=True):
    proc = subprocess.run(
        ["git", "-c", "http.proxy=", "-c", "commit.gpgsign=false", "-C", str(cwd)] + list(args),
        env=clean_env(),
        text=True,
        capture_output=True,
    )
    if check and proc.returncode != 0:
        raise AssertionError(f"git {' '.join(args)} failed: {proc.stderr}\n{proc.stdout}")
    return proc


def base_health():
    return {
        "schemaVersion": 1,
        "status": {
            "catalog": {
                "snapshotVersion": "snap-base",
                "lastCheckedAt": "2026-12-31T00:00:00Z",
                "lastSuccessAt": "2026-12-31T00:00:00Z",
                "totalModules": 100,
            },
            "linkCheck": {
                "lastSuccessAt": "2026-12-31T01:00:00Z",
                "dead": 2,
                "ok": 98,
                "probed": 100,
                "unknown": 0,
            },
            "ruleset": {
                "lastSuccessAt": "2026-12-31T00:30:00Z",
                "okCount": 10,
                "totalRulesets": 12,
                "totalSources": 3,
            },
            "schemaVersion": 1,
        },
        "sourceHealth": {"src-a": {"status": "ok", "lastSuccessAt": "2026-12-31T00:00:00Z"}},
        "deadUrls": ["https://example.com/dead-a.js"],
    }


def link_payload(ts="2027-01-01T01:00:00Z", dead=None):
    if dead is None:
        dead = ["https://example.com/dead-a.js", "https://example.com/dead-new.js"]
    return (
        {
            "schemaVersion": 1,
            "catalog": {"snapshotVersion": "MUST-NOT-LEAK", "lastSuccessAt": "2099-01-01T00:00:00Z"},
            "ruleset": {"lastSuccessAt": "2099-01-01T00:00:00Z", "okCount": 999},
            "linkCheck": {
                "lastSuccessAt": ts,
                "dead": len(dead),
                "ok": 97,
                "probed": 100,
                "unknown": 3 - len(dead) if len(dead) <= 3 else 0,
            },
        },
        {"schemaVersion": 1, "generatedAt": ts, "count": len(dead), "deadUrls": dead},
    )


def ruleset_payload(ts="2027-01-01T01:05:00Z", ok=11, total=12):
    return {
        "schemaVersion": 1,
        "catalog": {"snapshotVersion": "MUST-NOT-LEAK", "lastSuccessAt": "2099-01-01T00:00:00Z"},
        "linkCheck": {"lastSuccessAt": "2099-01-01T00:00:00Z", "dead": 999},
        "ruleset": {
            "lastSuccessAt": ts,
            "okCount": ok,
            "totalRulesets": total,
            "totalSources": 4,
        },
    }


def sync_payload(ts="2027-01-01T02:00:00Z", snap="snap-20270101"):
    return (
        {
            "schemaVersion": 1,
            "catalog": {
                "snapshotVersion": snap,
                "lastCheckedAt": ts,
                "lastSuccessAt": ts,
                "totalModules": 123,
            },
            "linkCheck": {"lastSuccessAt": "2020-01-01T00:00:00Z", "dead": 0},
            "ruleset": {"lastSuccessAt": "2020-01-01T00:00:00Z", "okCount": 0},
        },
        {"sourceHealth": {"src-a": {"status": "ok", "lastSuccessAt": ts}, "src-b": {"status": "ok"}}},
    )


def write_json(path, doc):
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    Path(path).write_text(json.dumps(doc, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def extract_run_blocks(text):
    lines = text.splitlines()
    blocks = []
    i = 0
    while i < len(lines):
        match = re.match(r"^(\s*)run:\s*\|\s*$", lines[i])
        if not match:
            i += 1
            continue
        indent = len(match.group(1))
        i += 1
        raw = []
        while i < len(lines):
            line = lines[i]
            if not line.strip() or len(line) - len(line.lstrip(" ")) > indent:
                raw.append(line)
                i += 1
            else:
                break
        indents = [len(l) - len(l.lstrip(" ")) for l in raw if l.strip()]
        base = min(indents) if indents else 0
        blocks.append("\n".join(l[base:] if l.strip() else "" for l in raw) + "\n")
    return blocks


class HealthMergeTests(unittest.TestCase):
    def _dir_with_health(self, root, health=None):
        health_file = Path(root) / "catalog" / "health.json"
        write_json(health_file, base_health() if health is None else health)
        return health_file

    def test_link_check_merge_changes_only_owned_fields_and_leaves_dist_untouched(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            hf = self._dir_with_health(root)
            dist = root / "catalog" / "dist"
            dist.mkdir()
            (dist / "status.json").write_bytes(b'{"business":"status"}\n')
            (dist / "dead-links.json").write_bytes(b'{"business":"dead"}\n')
            (dist / "producer-manifest.json").write_bytes(b'{"files":{}}\n')
            dist_hashes = {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in dist.iterdir()}

            status_p, dead_p = root / "tmp-status" / "status.json", None
            st_doc, dl_doc = link_payload()
            write_json(status_p, st_doc)
            write_json(status_p.with_name("dead-links.json"), dl_doc)

            proc = run_cli(
                "merge", "--mode", "link-check", "--health-file", hf, "--status-file", status_p,
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            after = json.loads(hf.read_text(encoding="utf-8"))
            before = base_health()
            self.assertEqual(after["status"]["linkCheck"], st_doc["linkCheck"])
            self.assertEqual(after["deadUrls"], dl_doc["deadUrls"])
            self.assertEqual(after["status"]["catalog"], before["status"]["catalog"])
            self.assertEqual(after["status"]["ruleset"], before["status"]["ruleset"])
            self.assertEqual(after["sourceHealth"], before["sourceHealth"])
            self.assertEqual(after["status"]["schemaVersion"], 1)
            self.assertEqual(after["schemaVersion"], 1)
            self.assertEqual(
                {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in dist.iterdir()},
                dist_hashes,
            )

    def test_ruleset_merge_changes_only_ruleset(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            hf = self._dir_with_health(root)
            st_p = root / "rs-status.json"
            rs_doc = ruleset_payload()
            write_json(st_p, rs_doc)
            proc = run_cli("merge", "--mode", "ruleset", "--health-file", hf, "--status-file", st_p)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            after = json.loads(hf.read_text(encoding="utf-8"))
            before = base_health()
            self.assertEqual(after["status"]["ruleset"], rs_doc["ruleset"])
            self.assertEqual(after["status"]["linkCheck"], before["status"]["linkCheck"])
            self.assertEqual(after["deadUrls"], before["deadUrls"])
            self.assertEqual(after["status"]["catalog"], before["status"]["catalog"])
            self.assertEqual(after["sourceHealth"], before["sourceHealth"])

    def test_sync_merge_preserves_concurrent_link_ruleset_deadurls(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            existing = base_health()
            existing["status"]["linkCheck"]["lastSuccessAt"] = "2027-01-01T01:30:00Z"
            existing["deadUrls"] = ["https://example.com/concurrent-dead.js"]
            hf = self._dir_with_health(root, existing)
            st_doc, audit_doc = sync_payload()
            write_json(root / "status.json", st_doc)
            write_json(root / "audit.json", audit_doc)
            proc = run_cli(
                "merge", "--mode", "sync", "--health-file", hf,
                "--status-file", root / "status.json", "--audit-file", root / "audit.json",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            after = json.loads(hf.read_text(encoding="utf-8"))
            self.assertEqual(after["status"]["catalog"], st_doc["catalog"])
            self.assertEqual(after["sourceHealth"], audit_doc["sourceHealth"])
            self.assertEqual(after["status"]["linkCheck"], existing["status"]["linkCheck"])
            self.assertEqual(after["status"]["ruleset"], existing["status"]["ruleset"])
            self.assertEqual(after["deadUrls"], existing["deadUrls"])

    def test_monotonic_guard_skips_older_timestamps_for_both_sections(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            hf = self._dir_with_health(root)
            for mode, builder in (
                ("link-check", lambda: link_payload("2026-12-31T00:59:59Z")[0]),
                ("ruleset", lambda: ruleset_payload("2026-12-31T00:29:59Z")),
            ):
                with self.subTest(mode=mode):
                    before_bytes = hf.read_bytes()
                    st_p = root / f"{mode}-old.json"
                    write_json(st_p, builder())
                    proc = run_cli("merge", "--mode", mode, "--health-file", hf, "--status-file", st_p)
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    self.assertIn("skip", proc.stdout.lower())
                    self.assertEqual(hf.read_bytes(), before_bytes)
            # Non-UTC timezone offsets are compared as absolute instants: +02:00 == 23:00Z (older than 01:00Z).
            st_p = root / "tz-old.json"
            st_doc, _ = link_payload("2026-12-31T03:00:00+02:00")  # 01:00Z? -> 01:00Z equal, use 02:30+02:00=00:30Z
            st_doc["linkCheck"]["lastSuccessAt"] = "2026-12-31T02:30:00+02:00"
            write_json(st_p, st_doc)
            before_bytes = hf.read_bytes()
            proc = run_cli("merge", "--mode", "link-check", "--health-file", hf, "--status-file", st_p)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(hf.read_bytes(), before_bytes)

    def test_invalid_inputs_rejected_atomically(self):
        bad_payloads = [
            ("link-check", {"linkCheck": {"lastSuccessAt": "2027-01-01T01:00:00"}}, {"deadUrls": []}),  # naive
            ("link-check", {"linkCheck": {"lastSuccessAt": "not-a-date"}}, {"deadUrls": []}),
            ("link-check", {"linkCheck": {"lastSuccessAt": ""}}, {"deadUrls": []}),
            ("link-check", {"linkCheck": "oops"}, {"deadUrls": []}),
            ("link-check", {"linkCheck": {"lastSuccessAt": "2027-01-01T01:00:00Z", "dead": -1}}, {"deadUrls": []}),
            ("link-check", {"linkCheck": {"lastSuccessAt": "2027-01-01T01:00:00Z", "ok": True}}, {"deadUrls": []}),
            ("link-check", link_payload()[0], {"deadUrls": "not-list"}),
            ("link-check", link_payload()[0], {"deadUrls": [123]}),
            ("link-check", link_payload()[0], {"deadUrls": [""]}),
            ("link-check", link_payload()[0], {"deadUrls": ["x" * 2049]}),
            ("ruleset", {"ruleset": {"lastSuccessAt": "2027-01-01 01:00:00Z"}}, None),
            ("ruleset", {"ruleset": {"lastSuccessAt": "2027-01-01T01:00:00Z", "okCount": True}}, None),
            ("ruleset", {"ruleset": []}, None),
        ]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for idx, (mode, st_doc, dl_doc) in enumerate(bad_payloads):
                with self.subTest(idx=idx, mode=mode):
                    hf = self._dir_with_health(root / str(idx))
                    before = hf.read_bytes()
                    st_p = root / str(idx) / "st.json"
                    write_json(st_p, st_doc)
                    args = ["merge", "--mode", mode, "--health-file", hf, "--status-file", st_p]
                    if dl_doc is not None:
                        dl_p = root / str(idx) / "dl.json"
                        write_json(dl_p, dl_doc)
                        args += ["--dead-links-file", dl_p]
                    else:
                        write_json(st_p.with_name("dead-links.json"), {"deadUrls": []})
                    proc = run_cli(*args)
                    self.assertNotEqual(proc.returncode, 0, f"expected failure for {st_doc} {dl_doc}")
                    self.assertEqual(hf.read_bytes(), before)
            # More than 50,000 dead URLs rejected.
            with self.assertRaises(uh.HealthError):
                uh.validate_dead_urls(["https://a.co/x"] * 50_001)
            # Oversize (>261,120 B) output rejected without touching file.
            hf = self._dir_with_health(root / "oversize")
            before = hf.read_bytes()
            big_dead = [f"https://example.com/{i}/" + "a" * 90 for i in range(4000)]
            st_doc, _ = link_payload(dead=big_dead)
            write_json(root / "big-st.json", st_doc)
            write_json(root / "big-dl.json", {"schemaVersion": 1, "deadUrls": big_dead})
            proc = run_cli(
                "merge", "--mode", "link-check", "--health-file", hf,
                "--status-file", root / "big-st.json", "--dead-links-file", root / "big-dl.json",
            )
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("cap", proc.stderr)
            self.assertEqual(hf.read_bytes(), before)
            self.assertEqual(list(hf.parent.glob(".health-*.tmp")), [])

    def test_interleaving_orders_converge_to_identical_owned_sections(self):
        payloads = {
            "link-check": link_payload("2027-01-01T01:10:00Z", ["https://example.com/l.js"]),
            "ruleset": ruleset_payload("2027-01-01T01:20:00Z", ok=9, total=12),
            "sync": sync_payload("2027-01-01T02:00:00Z", snap="snap-order"),
        }
        results = {}
        with tempfile.TemporaryDirectory() as tmp:
            for order in itertools.permutations(("sync", "link-check", "ruleset")):
                d = Path(tmp) / "-".join(order)
                hf = self._dir_with_health(d)
                for mode in order:
                    if mode == "link-check":
                        st_doc, dl_doc = payloads[mode]
                        write_json(d / "st.json", st_doc)
                        write_json(d / "dl.json", dl_doc)
                        uh.merge_health("link-check", hf, d / "st.json", dead_links_file=d / "dl.json")
                    elif mode == "ruleset":
                        write_json(d / "st.json", payloads[mode])
                        uh.merge_health("ruleset", hf, d / "st.json")
                    else:
                        st_doc, audit_doc = payloads["sync"]
                        write_json(d / "st.json", st_doc)
                        write_json(d / "audit.json", audit_doc)
                        uh.merge_health(
                            "sync", hf, d / "st.json", audit_file=d / "audit.json",
                            dead_links_file=None,
                        )
                results[order] = hf.read_bytes()
        first = next(iter(results.values()))
        for order, raw in results.items():
            self.assertEqual(raw, first, f"order {order} diverged")
        final = json.loads(first)
        self.assertEqual(final["status"]["catalog"]["snapshotVersion"], "snap-order")
        self.assertEqual(final["status"]["linkCheck"]["lastSuccessAt"], "2027-01-01T01:10:00Z")
        self.assertEqual(final["status"]["ruleset"]["okCount"], 9)
        self.assertEqual(final["deadUrls"], ["https://example.com/l.js"])
        self.assertEqual(final["sourceHealth"], payloads["sync"][1]["sourceHealth"])


class GitPushConflictTests(unittest.TestCase):
    def _setup_origin(self, root: Path):
        origin = root / "origin.git"
        git(root, "init", "--bare", str(origin))
        git(origin, "symbolic-ref", "HEAD", "refs/heads/main")
        seed = root / "seed"
        git(root, "init", "-b", "main", str(seed))
        git(seed, "config", "user.name", "Test Bot")
        git(seed, "config", "user.email", "bot@example.com")
        git(seed, "config", "commit.gpgsign", "false")
        write_json(seed / "catalog" / "health.json", base_health())
        write_json(seed / "catalog" / "dist" / "status.json", {"business": "status-v1"})
        write_json(seed / "catalog" / "dist" / "dead-links.json", {"business": "dead-v1"})
        write_json(seed / "catalog" / "dist" / "producer-manifest.json", {"files": {"status.json": {}}})
        write_json(seed / "rulesets" / "dist" / "ruleset-index.json", {"base": True})
        (seed / "README.md").write_text("seed readme\n", encoding="utf-8")
        git(seed, "add", ".")
        git(seed, "commit", "-m", "seed")
        git(seed, "remote", "add", "origin", str(origin))
        git(seed, "push", "origin", "main")
        base_sha = git(seed, "rev-parse", "HEAD").stdout.strip()
        return origin, seed, base_sha

    def _clone(self, root: Path, origin: Path, name: str):
        path = root / name
        git(root, "clone", "--branch", "main", str(origin), str(path))
        git(path, "config", "user.name", "Test Bot")
        git(path, "config", "user.email", "bot@example.com")
        git(path, "config", "commit.gpgsign", "false")
        return path

    def test_three_concurrent_writers_preserve_all_sections_and_dist(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            origin, _, base_sha = self._setup_origin(root)
            clones = {n: self._clone(root, origin, n) for n in ("sync-w", "link-w", "ruleset-w")}

            # Prepare payloads outside the worktrees.
            pdir = root / "payloads"
            sync_st, sync_audit = sync_payload("2027-01-01T03:00:00Z", snap="snap-concurrent")
            write_json(pdir / "sync" / "status.json", sync_st)
            write_json(pdir / "sync" / "audit.json", sync_audit)

            l_st, l_dl = link_payload("2027-01-01T01:30:00Z", ["https://example.com/c1.js", "https://example.com/c2.js"])
            write_json(pdir / "link" / "status.json", l_st)
            write_json(pdir / "link" / "dead-links.json", l_dl)

            r_st = ruleset_payload("2027-01-01T01:40:00Z", ok=12, total=12)
            write_json(pdir / "ruleset" / "status.json", r_st)
            rs_index = {"generatedBy": "ruleset-writer", "okCount": 12}
            write_json(pdir / "ruleset" / "ruleset-index.json", rs_index)

            procs = {
                "sync": subprocess.Popen(
                    [sys.executable, "-B", str(SCRIPT), "push-with-retry",
                     "--repo", str(clones["sync-w"]), "--mode", "sync",
                     "--status-file", str(pdir / "sync" / "status.json"),
                     "--audit-file", str(pdir / "sync" / "audit.json"),
                     "--message", "test: concurrent sync",
                     "--attempts", "10", "--sleep", "0.15"],
                    env=clean_env(), text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                ),
                "link": subprocess.Popen(
                    [sys.executable, "-B", str(SCRIPT), "push-with-retry",
                     "--repo", str(clones["link-w"]), "--mode", "link-check",
                     "--status-file", str(pdir / "link" / "status.json"),
                     "--dead-links-file", str(pdir / "link" / "dead-links.json"),
                     "--message", "test: concurrent link-check",
                     "--attempts", "10", "--sleep", "0.15"],
                    env=clean_env(), text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                ),
                "ruleset": subprocess.Popen(
                    [sys.executable, "-B", str(SCRIPT), "push-with-retry",
                     "--repo", str(clones["ruleset-w"]), "--mode", "ruleset",
                     "--status-file", str(pdir / "ruleset" / "status.json"),
                     "--extra-file", f"rulesets/dist/ruleset-index.json={pdir / 'ruleset' / 'ruleset-index.json'}",
                     "--message", "test: concurrent ruleset",
                     "--attempts", "10", "--sleep", "0.15"],
                    env=clean_env(), text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                ),
            }
            outputs = {}
            for name, p in procs.items():
                out, err = p.communicate(timeout=90)
                outputs[name] = (p.returncode, out, err)
                self.assertEqual(p.returncode, 0, f"{name} failed: {out}\n{err}")

            raw_health = git(origin, "show", "main:catalog/health.json").stdout.encode()
            self.assertLessEqual(len(raw_health), 261120)
            final = json.loads(raw_health)
            self.assertEqual(final["status"]["catalog"]["snapshotVersion"], "snap-concurrent")
            self.assertEqual(final["status"]["catalog"]["lastSuccessAt"], "2027-01-01T03:00:00Z")
            self.assertEqual(final["sourceHealth"], sync_audit["sourceHealth"])
            self.assertEqual(final["status"]["linkCheck"]["lastSuccessAt"], "2027-01-01T01:30:00Z")
            self.assertEqual(final["deadUrls"], l_dl["deadUrls"])
            self.assertEqual(final["status"]["ruleset"]["lastSuccessAt"], "2027-01-01T01:40:00Z")
            self.assertEqual(final["status"]["ruleset"]["okCount"], 12)
            self.assertEqual(final["status"]["ruleset"]["totalSources"], 4)

            # Business files byte-for-byte identical to base; ruleset index from its writer.
            for rel in (
                "catalog/dist/status.json",
                "catalog/dist/dead-links.json",
                "catalog/dist/producer-manifest.json",
            ):
                base_bytes = git(origin, "show", f"{base_sha}:{rel}").stdout.encode()
                now_bytes = git(origin, "show", f"main:{rel}").stdout.encode()
                self.assertEqual(now_bytes, base_bytes, f"{rel} was modified on remote")
            self.assertEqual(
                json.loads(git(origin, "show", "main:rulesets/dist/ruleset-index.json").stdout),
                rs_index,
            )
            touched = git(origin, "log", "--format=", "--name-only", f"{base_sha}..main").stdout.splitlines()
            self.assertFalse([t for t in touched if t.startswith("catalog/dist/")], touched)
            # No extra no-op commits beyond the 3 merged updates.
            commits = git(origin, "rev-list", "--count", f"{base_sha}..main").stdout.strip()
            self.assertEqual(commits, "3", outputs)

    def test_stale_writer_does_not_clobber_newer_upstream_and_idempotent_noop(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            origin, _, base_sha = self._setup_origin(root)
            first = self._clone(root, origin, "first")
            stale = self._clone(root, origin, "stale")

            # First writer pushes linkCheck at 05:00Z.
            st1, dl1 = link_payload("2027-01-01T05:00:00Z", ["https://example.com/first.js"])
            write_json(root / "p1" / "st.json", st1)
            write_json(root / "p1" / "dl.json", dl1)
            p = run_cli(
                "push-with-retry", "--repo", first, "--mode", "link-check",
                "--status-file", root / "p1" / "st.json",
                "--dead-links-file", root / "p1" / "dl.json",
                "--message", "link 05:00", "--sleep", "0",
            )
            self.assertEqual(p.returncode, 0, p.stderr + p.stdout)
            head1 = git(origin, "rev-parse", "main").stdout.strip()

            # Stale writer has older linkCheck (04:00Z): skipped by monotonic guard, exit 0, no new commit.
            st2, dl2 = link_payload("2027-01-01T04:00:00Z", ["https://example.com/stale.js"])
            write_json(root / "p2" / "st.json", st2)
            write_json(root / "p2" / "dl.json", dl2)
            p2 = run_cli(
                "push-with-retry", "--repo", stale, "--mode", "link-check",
                "--status-file", root / "p2" / "st.json",
                "--dead-links-file", root / "p2" / "dl.json",
                "--message", "link 04:00 stale", "--sleep", "0",
            )
            self.assertEqual(p2.returncode, 0, p2.stderr + p2.stdout)
            self.assertIn("no commit needed", p2.stdout)
            self.assertEqual(git(origin, "rev-parse", "main").stdout.strip(), head1)
            remote_h = json.loads(git(origin, "show", "main:catalog/health.json").stdout)
            self.assertEqual(remote_h["status"]["linkCheck"]["lastSuccessAt"], "2027-01-01T05:00:00Z")
            self.assertEqual(remote_h["deadUrls"], dl1["deadUrls"])
            self.assertNotEqual(head1, base_sha)

    def test_push_retry_gives_up_without_force_and_refuses_unrelated_edits(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            origin, _, base_sha = self._setup_origin(root)
            hook = origin / "hooks" / "pre-receive"
            hook.write_text("#!/bin/sh\nexit 1\n", encoding="utf-8")
            hook.chmod(0o755)

            writer = self._clone(root, origin, "writer")
            st_doc, _ = sync_payload()
            write_json(root / "st.json", st_doc)
            p = run_cli(
                "push-with-retry", "--repo", writer, "--mode", "sync",
                "--status-file", root / "st.json",
                "--message", "will fail", "--attempts", "3", "--sleep", "0",
            )
            self.assertNotEqual(p.returncode, 0)
            self.assertIn("gave up after 3 attempts", p.stderr)
            self.assertEqual(git(origin, "rev-parse", "main").stdout.strip(), base_sha)

            # Unrelated tracked modifications are never clobbered by reset.
            (writer / "README.md").write_text("uncommitted local edit\n", encoding="utf-8")
            p2 = run_cli(
                "push-with-retry", "--repo", writer, "--mode", "sync",
                "--status-file", root / "st.json",
                "--message", "must refuse", "--attempts", "2", "--sleep", "0",
            )
            self.assertNotEqual(p2.returncode, 0)
            self.assertIn("unrelated tracked file modified", p2.stderr)
            self.assertEqual((writer / "README.md").read_text(encoding="utf-8"), "uncommitted local edit\n")


class RepoFixtureImmutabilityTests(unittest.TestCase):
    def test_health_merges_leave_real_dist_and_manifest_immutable(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            cat = root / "catalog"
            shutil.copytree(
                REPO / "catalog",
                cat,
                ignore=shutil.ignore_patterns("provenance-ledger.json"),
            )
            dist = cat / "dist"
            before_hashes = {
                p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in dist.iterdir() if p.is_file()
            }
            ptr_before = (dist / "public-release.json").read_bytes()

            l_st, l_dl = link_payload("2027-01-01T01:00:00Z", base_health()["deadUrls"])
            # Use real dead-links list from repo plus no mutation of business dead-links.
            real_dl = json.loads((dist / "dead-links.json").read_text())["deadUrls"]
            l_dl["deadUrls"] = list(real_dl)
            write_json(root / "st" / "status.json", l_st)
            write_json(root / "st" / "dead-links.json", l_dl)
            run_cli(
                "merge", "--mode", "link-check", "--health-file", cat / "health.json",
                "--status-file", root / "st" / "status.json",
                "--dead-links-file", root / "st" / "dead-links.json", check=True,
            )
            rs_doc = ruleset_payload("2027-01-01T01:05:00Z")
            write_json(root / "rs.json", rs_doc)
            run_cli(
                "merge", "--mode", "ruleset", "--health-file", cat / "health.json",
                "--status-file", root / "rs.json", check=True,
            )

            after_hashes = {
                p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in dist.iterdir() if p.is_file()
            }
            self.assertEqual(after_hashes, before_hashes)
            self.assertEqual((dist / "public-release.json").read_bytes(), ptr_before)
            manifest_raw = (dist / "producer-manifest.json").read_bytes()
            manifest = json.loads(manifest_raw)
            self.assertNotIn("health.json", manifest["files"])
            self.assertNotIn("catalog/health.json", manifest["files"])
            for name, meta in manifest["files"].items():
                raw = (dist / name).read_bytes()
                self.assertEqual(hashlib.sha256(raw).hexdigest(), meta["sha256"], name)
                self.assertEqual(len(raw), meta["bytes"], name)
            ptr = json.loads(ptr_before)
            self.assertEqual(ptr["producerManifestSha256"], hashlib.sha256(manifest_raw).hexdigest())

            proc = subprocess.run(
                [sys.executable, "-B", str(REPO / "scripts" / "build_public_contract.py"),
                 "--out", str(dist), "--registry", str(cat), "--check"],
                cwd=str(REPO), env=clean_env(), text=True, capture_output=True,
            )
            self.assertEqual(proc.returncode, 0, proc.stderr + proc.stdout)


class WorkflowStaticTests(unittest.TestCase):
    def setUp(self):
        self.lc = (REPO / ".github" / "workflows" / "link-check.yml").read_text(encoding="utf-8")
        self.rs = (REPO / ".github" / "workflows" / "ruleset-health.yml").read_text(encoding="utf-8")
        self.cs = (REPO / ".github" / "workflows" / "catalog-sync.yml").read_text(encoding="utf-8")

    def test_all_modified_workflow_run_blocks_parse_with_bash_n(self):
        for name, text in (("link-check", self.lc), ("ruleset-health", self.rs), ("catalog-sync", self.cs)):
            blocks = extract_run_blocks(text)
            self.assertTrue(blocks, name)
            for idx, block in enumerate(blocks):
                p = subprocess.run(["bash", "-n"], input=block, text=True, capture_output=True)
                self.assertEqual(p.returncode, 0, f"{name} block {idx}: {p.stderr}")

    def test_link_check_never_touches_business_dist_files(self):
        for line in self.lc.splitlines():
            s = line.strip()
            if s.startswith(("#", "echo ", 'echo"')):
                continue
            if "git add" in s or "git commit" in s or "git push" in s:
                self.assertNotIn("catalog/dist", s)
                self.assertNotIn("status.json", s.replace("update_health.py", ""))
                self.assertNotIn("dead-links.json", s)
            self.assertNotIn("git pull --rebase", s)
            self.assertNotIn("--force", s)
            if "--status-file" in s and not s.startswith("#"):
                self.assertNotIn("catalog/dist", s)
                self.assertIn("status.json", s)
        self.assertIn('--status-file "$LINK_TMP/status.json"', self.lc)
        self.assertIn("update_health.py push-with-retry", self.lc)
        self.assertIn("--mode link-check", self.lc)
        self.assertIn("--health-file catalog/health.json", self.lc)
        self.assertIn("group: link-check", self.lc)
        self.assertIn("cancel-in-progress: false", self.lc)
        self.assertIn('cron: "30 20 * * *"', self.lc)
        self.assertIn("workflow_dispatch:", self.lc)
        self.assertIn("schedule:", self.lc)
        self.assertIn('if: steps.probe.outputs.skipped != \'true\'', self.lc)

    def test_ruleset_health_never_touches_catalog_dist_and_keeps_scope(self):
        for line in self.rs.splitlines():
            s = line.strip()
            if s.startswith("#"):
                continue
            if "git add" in s or "git commit" in s or "git push" in s:
                self.assertNotIn("catalog/dist", s)
            if "--status-file" in s:
                self.assertNotIn("catalog/dist", s)
            self.assertNotIn("--force", s)
        self.assertIn("update_health.py push-with-retry", self.rs)
        self.assertIn("--mode ruleset", self.rs)
        self.assertIn('rulesets/dist/ruleset-index.json=${RUNNER_TEMP}/ruleset-health/ruleset-index.json', self.rs)
        self.assertIn("group: ruleset-health", self.rs)
        self.assertIn("group: dc-source-health", self.rs)
        self.assertIn('cron: "30 1 1,15 * *"', self.rs)
        self.assertIn("permissions:\n  contents: read", self.rs)
        self.assertIn("permissions:\n      contents: write", self.rs)
        self.assertIn("ruleset-health --baseline rulesets/baseline.json", self.rs)

    def test_catalog_sync_keeps_dispatch_and_contract_checks(self):
        self.assertIn("catalog-updated", self.cs)
        self.assertIn('event_type:"catalog-updated"', self.cs)
        self.assertIn("scripts/publish_manifest.py --out \"$OUT\"", self.cs)
        self.assertIn("python3 scripts/build_public_contract.py --out catalog/dist --registry catalog --check", self.cs)
        self.assertIn("update_health.py merge --mode sync", self.cs)
        self.assertIn(":(exclude)catalog/health.json", self.cs)
        self.assertNotIn("git push --force", self.cs)
        self.assertNotIn("push --force", self.lc)
        self.assertNotIn("push --force", self.rs)
        # dist/status.json catalog.lastSuccessAt sync before publish_manifest hashes dist.
        pos_merge_prev = self.cs.index("tracking-previous")
        pos_manifest = self.cs.index("publish_manifest.py --out \"$OUT\"")
        self.assertLess(pos_merge_prev, pos_manifest)
        self.assertIn("health-sync-payload", self.cs)


if __name__ == "__main__":
    unittest.main()
