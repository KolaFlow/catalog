#!/usr/bin/env python3
"""Merge independent health observations into catalog/health.json without touching business dist.

Ownership model (schemaVersion 1):
  - sync (catalog-sync.yml): owns status.catalog and sourceHealth. Preserves linkCheck,
    ruleset, deadUrls and status.schemaVersion already published in catalog/health.json.
  - link-check (link-check.yml): owns status.linkCheck and top-level deadUrls. Preserves
    status.catalog, status.ruleset, sourceHealth and status.schemaVersion.
  - ruleset (ruleset-health.yml): owns status.ruleset only. Preserves status.catalog,
    status.linkCheck, sourceHealth and top-level deadUrls.

catalog/health.json is NEVER listed in producer-manifest.json and MUST stay outside
catalog/dist/. link-check and ruleset merges apply a monotonic guard on lastSuccessAt:
strictly older observations are skipped (exit 0, file untouched). Invalid inputs or
outputs exceeding MAX_HEALTH_BYTES are rejected atomically before any file replace.

Only Python 3.9+ standard library is used.
"""
import argparse
import copy
from datetime import datetime
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

MAX_HEALTH_BYTES = 261120
CONSUMER_LIMIT_BYTES = 262144
MAX_DEAD_URLS = 50000
MAX_URL_LEN = 2048
DEFAULT_HEALTH_REL = "catalog/health.json"


class HealthError(ValueError):
    """Invalid health payload or unsafe operation."""


def _strict_loads(raw: bytes, label: str):
    def no_dup(pairs):
        out = {}
        for k, v in pairs:
            if k in out:
                raise HealthError(f"{label}: duplicate JSON key {k!r}")
            out[k] = v
        return out

    def no_const(value):
        raise HealthError(f"{label}: non-finite JSON constant {value}")

    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise HealthError(f"{label}: invalid UTF-8") from exc
    try:
        return json.loads(text, object_pairs_hook=no_dup, parse_constant=no_const)
    except json.JSONDecodeError as exc:
        raise HealthError(f"{label}: invalid JSON: {exc}") from exc


def read_json_file(path, label=None):
    p = Path(path)
    label = label or str(p)
    try:
        raw = p.read_bytes()
    except OSError as exc:
        raise HealthError(f"{label}: cannot read file: {exc}") from exc
    return _strict_loads(raw, label)


def parse_iso(value, field):
    """Parse an ISO-8601 timestamp with timezone; reject naive/unparseable values."""
    if not isinstance(value, str) or not value or value != value.strip():
        raise HealthError(f"{field} must be a non-empty ISO-8601 timestamp string")
    if len(value) < 20 or value[10] not in ("T", "t"):
        raise HealthError(f"{field} must use YYYY-MM-DDTHH:MM:SS ISO-8601 form: {value!r}")
    norm = value
    if norm.endswith(("Z", "z")):
        norm = norm[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(norm)
    except ValueError as exc:
        raise HealthError(f"{field} has invalid ISO-8601 timestamp {value!r}") from exc
    if dt.tzinfo is None or dt.utcoffset() is None:
        raise HealthError(f"{field} must include timezone offset (naive rejected): {value!r}")
    return dt


def _check_non_negative_ints(doc, keys, field):
    for key in keys:
        if key in doc and (type(doc[key]) is not int or doc[key] < 0):
            raise HealthError(f"{field}.{key} must be a non-negative integer")


def validate_link_check(value, field="linkCheck"):
    if not isinstance(value, dict):
        raise HealthError(f"{field} must be a JSON object")
    parse_iso(value.get("lastSuccessAt"), f"{field}.lastSuccessAt")
    _check_non_negative_ints(value, ("probed", "ok", "dead", "unknown"), field)
    return value


def validate_ruleset(value, field="ruleset"):
    if not isinstance(value, dict):
        raise HealthError(f"{field} must be a JSON object")
    parse_iso(value.get("lastSuccessAt"), f"{field}.lastSuccessAt")
    _check_non_negative_ints(value, ("okCount", "totalRulesets", "totalSources"), field)
    return value


def validate_catalog(value, field="catalog"):
    if not isinstance(value, dict) or not value:
        raise HealthError(f"{field} must be a non-empty JSON object")
    # Business status uses "" for catalog.lastSuccessAt when sources fall back/are isolated.
    ls = value.get("lastSuccessAt")
    if ls is not None and ls != "":
        parse_iso(ls, f"{field}.lastSuccessAt")
    lc = value.get("lastCheckedAt")
    if lc is not None and lc != "":
        parse_iso(lc, f"{field}.lastCheckedAt")
    return value


def validate_dead_urls(value, field="deadUrls"):
    if not isinstance(value, list):
        raise HealthError(f"{field} must be a list of URL strings")
    if len(value) > MAX_DEAD_URLS:
        raise HealthError(f"{field} has {len(value)} items, exceeding max {MAX_DEAD_URLS}")
    for i, url in enumerate(value):
        if not isinstance(url, str) or not (1 <= len(url) <= MAX_URL_LEN):
            raise HealthError(f"{field}[{i}] must be a string of length 1..{MAX_URL_LEN}")
    return value


def _load_existing_health(health_path: Path):
    if not health_path.exists():
        return None, None
    existing_raw = health_path.read_bytes()
    doc = _strict_loads(existing_raw, str(health_path))
    if not isinstance(doc, dict):
        raise HealthError("existing health.json must be a JSON object")
    sv = doc.get("schemaVersion", 1)
    if type(sv) is not int or sv != 1:
        raise HealthError("existing health.json schemaVersion must be 1")
    if "status" in doc and not isinstance(doc["status"], dict):
        raise HealthError("existing health.json status must be a JSON object")
    if "deadUrls" in doc:
        validate_dead_urls(doc["deadUrls"], "existing deadUrls")
    return doc, existing_raw


def _is_strictly_older(existing_section, incoming_last_str, label):
    """Return True when existing section has a parseable strictly newer lastSuccessAt."""
    if isinstance(existing_section, dict):
        prev = existing_section.get("lastSuccessAt")
        if isinstance(prev, str) and prev:
            try:
                prev_dt = parse_iso(prev, f"existing {label}.lastSuccessAt")
            except HealthError:
                return False
            inc_dt = parse_iso(incoming_last_str, f"incoming {label}.lastSuccessAt")
            if inc_dt < prev_dt:
                print(
                    f"update_health: skip {label} merge: incoming lastSuccessAt "
                    f"{incoming_last_str} is older than existing {prev}; file unchanged"
                )
                return True
    return False


def _render_health(doc) -> bytes:
    pretty = (json.dumps(doc, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    if len(pretty) <= MAX_HEALTH_BYTES:
        return pretty
    compact = (json.dumps(doc, ensure_ascii=False, separators=(",", ":")) + "\n").encode("utf-8")
    if len(compact) <= MAX_HEALTH_BYTES:
        return compact
    raise HealthError(
        f"health.json output ({len(compact)} bytes compact) exceeds hard cap {MAX_HEALTH_BYTES} bytes"
    )


def _write_atomic_if_changed(health_path: Path, doc, existing_raw) -> bool:
    new_raw = _render_health(doc)
    if existing_raw is not None and new_raw == existing_raw:
        return False
    health_path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(prefix=".health-", suffix=".tmp", dir=str(health_path.parent))
    try:
        with os.fdopen(fd, "wb") as fh:
            fh.write(new_raw)
            fh.flush()
            os.fsync(fh.fileno())
        os.replace(tmp_name, health_path)
    except BaseException:
        if os.path.exists(tmp_name):
            os.unlink(tmp_name)
        raise
    return True


def merge_health(mode, health_file, status_file, dead_links_file=None, audit_file=None) -> bool:
    """Apply one section merge. Returns True if health.json content changed on disk."""
    health_path = Path(health_file)
    existing, existing_raw = _load_existing_health(health_path)
    status_doc = read_json_file(status_file, "status payload")
    if not isinstance(status_doc, dict):
        raise HealthError("status payload must be a JSON object")

    if mode == "link-check":
        lc = validate_link_check(status_doc.get("linkCheck"), "status.linkCheck")
        if _is_strictly_older(
            (existing or {}).get("status", {}).get("linkCheck"),
            lc["lastSuccessAt"],
            "linkCheck",
        ):
            return False
        dl_path = Path(dead_links_file) if dead_links_file else Path(status_file).with_name("dead-links.json")
        dead_doc = read_json_file(dl_path, "dead-links payload")
        if not isinstance(dead_doc, dict):
            raise HealthError("dead-links payload must be a JSON object")
        dead_urls = validate_dead_urls(dead_doc.get("deadUrls"))
        doc = copy.deepcopy(existing) if existing is not None else {
            "schemaVersion": 1,
            "status": {"schemaVersion": 1},
            "sourceHealth": {},
            "deadUrls": [],
        }
        st = doc.setdefault("status", {})
        st.setdefault("schemaVersion", 1)
        doc["schemaVersion"] = 1
        st["linkCheck"] = copy.deepcopy(lc)
        doc["deadUrls"] = list(dead_urls)
        return _write_atomic_if_changed(health_path, doc, existing_raw)

    if mode == "ruleset":
        rs = validate_ruleset(status_doc.get("ruleset"), "status.ruleset")
        if _is_strictly_older(
            (existing or {}).get("status", {}).get("ruleset"),
            rs["lastSuccessAt"],
            "ruleset",
        ):
            return False
        doc = copy.deepcopy(existing) if existing is not None else {
            "schemaVersion": 1,
            "status": {"schemaVersion": 1},
            "sourceHealth": {},
            "deadUrls": [],
        }
        st = doc.setdefault("status", {})
        st.setdefault("schemaVersion", 1)
        doc["schemaVersion"] = 1
        st["ruleset"] = copy.deepcopy(rs)
        return _write_atomic_if_changed(health_path, doc, existing_raw)

    if mode == "sync":
        cat = validate_catalog(status_doc.get("catalog"), "status.catalog")
        source_health = None
        if audit_file:
            audit_doc = read_json_file(audit_file, "catalog audit payload")
            if not isinstance(audit_doc, dict):
                raise HealthError("catalog audit payload must be a JSON object")
            source_health = audit_doc.get("sourceHealth", {})
            if not isinstance(source_health, dict):
                raise HealthError("audit sourceHealth must be a JSON object")
        if existing is None:
            # Bootstrap fallback when no health channel exists yet: seed non-catalog
            # sections from freshly built status so no observation is lost.
            status_out = copy.deepcopy(status_doc)
            status_out.setdefault("schemaVersion", 1)
            if dead_links_file:
                dead_doc = read_json_file(dead_links_file, "dead-links payload")
                dead_urls = validate_dead_urls(
                    dead_doc.get("deadUrls") if isinstance(dead_doc, dict) else None
                )
            else:
                dead_urls = validate_dead_urls(status_out.get("deadUrls", []))
            doc = {
                "schemaVersion": 1,
                "status": status_out,
                "sourceHealth": copy.deepcopy(source_health) if source_health is not None else {},
                "deadUrls": list(dead_urls),
            }
        else:
            doc = copy.deepcopy(existing)
            st = doc.setdefault("status", {})
            st.setdefault("schemaVersion", 1)
            doc["schemaVersion"] = 1
            st["catalog"] = copy.deepcopy(cat)
            if source_health is not None:
                doc["sourceHealth"] = copy.deepcopy(source_health)
        return _write_atomic_if_changed(health_path, doc, existing_raw)

    raise HealthError(f"unknown merge mode: {mode!r}")


def _git(repo: Path, *args, check=True, capture=False):
    proc = subprocess.run(
        ["git", "-C", str(repo)] + list(args),
        text=True,
        capture_output=capture,
    )
    if check and proc.returncode != 0:
        raise HealthError(
            f"git {' '.join(args)} failed (rc={proc.returncode}): {proc.stderr or proc.stdout}"
        )
    return proc


def _ensure_bot_identity(repo: Path):
    if _git(repo, "config", "--get", "user.name", check=False, capture=True).returncode != 0:
        _git(repo, "config", "user.name", "github-actions[bot]")
    if _git(repo, "config", "--get", "user.email", check=False, capture=True).returncode != 0:
        _git(repo, "config", "user.email", "41898282+github-actions[bot]@users.noreply.github.com")


def _assert_safe_owned_path(repo: Path, rel: str):
    norm = Path(rel)
    if norm.is_absolute() or ".." in norm.parts:
        raise HealthError(f"owned path must be repo-relative without '..': {rel!r}")
    posix = norm.as_posix()
    if posix.startswith("catalog/dist/") or posix == "catalog/dist":
        raise HealthError(f"refusing to own business manifest path {posix}")


def push_with_retry(args) -> int:
    repo = Path(args.repo).resolve()
    health_rel = Path(args.health_file).as_posix() if not Path(args.health_file).is_absolute() else None
    if health_rel is None:
        try:
            health_rel = Path(args.health_file).resolve().relative_to(repo).as_posix()
        except ValueError as exc:
            raise HealthError("--health-file must be inside --repo for git commits") from exc
    _assert_safe_owned_path(repo, health_rel)

    extra_sources = {}
    for item in args.extra_file or []:
        if "=" not in item:
            raise HealthError(f"--extra-file expects DEST=SRC, got {item!r}")
        dest, src = item.split("=", 1)
        _assert_safe_owned_path(repo, dest)
        extra_sources[Path(dest).as_posix()] = Path(src).read_bytes()

    owned = []
    for rel in [health_rel] + list(extra_sources.keys()) + list(args.path or []):
        rel_posix = Path(rel).as_posix()
        _assert_safe_owned_path(repo, rel_posix)
        if rel_posix not in owned:
            owned.append(rel_posix)
    owned_set = set(owned)

    # Snapshot merge payloads once so retries after reset never lose the observation.
    with tempfile.TemporaryDirectory(prefix="update-health-payload-") as payload_dir:
        pdir = Path(payload_dir)
        saved_status = pdir / "status.json"
        saved_status.write_bytes(Path(args.status_file).read_bytes())
        saved_dead = None
        if args.dead_links_file or args.mode == "link-check":
            src_dead = Path(args.dead_links_file) if args.dead_links_file else Path(args.status_file).with_name("dead-links.json")
            if src_dead.exists():
                saved_dead = pdir / "dead-links.json"
                saved_dead.write_bytes(src_dead.read_bytes())
        saved_audit = None
        if args.audit_file and Path(args.audit_file).exists():
            saved_audit = pdir / "catalog-audit.json"
            saved_audit.write_bytes(Path(args.audit_file).read_bytes())

        # Validate payload early (fail before touching git state).
        tmp_probe = pdir / "probe-health.json"
        merge_health(
            args.mode, tmp_probe, saved_status,
            dead_links_file=saved_dead, audit_file=saved_audit,
        )

        # Refuse to clobber unrelated tracked worktree edits before any reset.
        status_porcelain = _git(
            repo, "status", "--porcelain", "--untracked-files=no", capture=True
        ).stdout
        for line in status_porcelain.splitlines():
            if len(line) < 4:
                continue
            path_part = line[3:]
            if " -> " in path_part:
                path_part = path_part.split(" -> ", 1)[1]
            if path_part not in owned_set:
                raise HealthError(
                    f"refusing to reset worktree: unrelated tracked file modified: {path_part}"
                )

        _ensure_bot_identity(repo)
        last_err = ""
        for attempt in range(1, args.attempts + 1):
            fetch_p = _git(repo, "fetch", "--no-tags", args.remote, args.branch, check=False)
            if fetch_p.returncode != 0:
                last_err = f"git fetch failed on attempt {attempt}"
                print(f"::warning::{last_err}", file=sys.stderr)
            else:
                _git(repo, "reset", "--hard", "FETCH_HEAD")
                for dest, data in extra_sources.items():
                    out_fp = repo / dest
                    out_fp.parent.mkdir(parents=True, exist_ok=True)
                    out_fp.write_bytes(data)
                changed = merge_health(
                    args.mode,
                    repo / health_rel,
                    saved_status,
                    dead_links_file=saved_dead,
                    audit_file=saved_audit,
                )
                print(f"update_health: attempt {attempt} merge changed health={changed}")
                _git(repo, "add", "--", *owned)
                staged = _git(repo, "diff", "--cached", "--quiet", check=False)
                if staged.returncode == 0:
                    print(
                        f"update_health: owned paths already up to date on {args.branch} "
                        f"(attempt {attempt}); no commit needed"
                    )
                    return 0
                _git(repo, "commit", "--quiet", "-m", args.message)
                push_p = _git(repo, "push", args.remote, f"HEAD:{args.branch}", check=False)
                if push_p.returncode == 0:
                    print(f"update_health: pushed {args.remote}/{args.branch} on attempt {attempt}")
                    return 0
                last_err = f"git push rejected/failed on attempt {attempt} (never force-pushing)"
                print(f"::warning::{last_err}", file=sys.stderr)

            if attempt < args.attempts and args.sleep > 0:
                time.sleep(args.sleep)

        print(
            f"::error::update_health: push-with-retry gave up after {args.attempts} attempts "
            f"for {args.remote}/{args.branch} (last: {last_err}); no force push performed",
            file=sys.stderr,
        )
        return 1


def build_parser():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)

    def add_merge_opts(p):
        p.add_argument("--mode", required=True, choices=("link-check", "ruleset", "sync"))
        p.add_argument("--health-file", default=DEFAULT_HEALTH_REL)
        p.add_argument("--status-file", required=True)
        p.add_argument("--dead-links-file", default=None)
        p.add_argument("--audit-file", default=None)

    p_merge = sub.add_parser("merge", help="Merge one owned section into health.json atomically")
    add_merge_opts(p_merge)

    p_push = sub.add_parser("push-with-retry", help="Merge, commit owned paths only, and push with retry")
    add_merge_opts(p_push)
    p_push.add_argument("--repo", default=".")
    p_push.add_argument("--remote", default="origin")
    p_push.add_argument("--branch", default="main")
    p_push.add_argument("--message", required=True)
    p_push.add_argument("--extra-file", action="append", default=[], help="DEST=SRC restored on each retry")
    p_push.add_argument("--path", action="append", default=[], help="Additional owned repo-relative path")
    p_push.add_argument("--attempts", type=int, default=5)
    p_push.add_argument("--sleep", type=float, default=2.0)
    return parser


def main(argv=None) -> int:
    args = build_parser().parse_args(argv)
    try:
        if args.command == "merge":
            changed = merge_health(
                args.mode,
                args.health_file,
                args.status_file,
                dead_links_file=args.dead_links_file,
                audit_file=args.audit_file,
            )
            print(f"update_health: mode={args.mode} changed={str(changed).lower()} file={args.health_file}")
            return 0
        if args.command == "push-with-retry":
            if args.attempts < 1:
                raise HealthError("--attempts must be >= 1")
            return push_with_retry(args)
    except HealthError as exc:
        print(f"::error::update_health: {exc}", file=sys.stderr)
        return 2
    except OSError as exc:
        print(f"::error::update_health I/O error: {exc}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
