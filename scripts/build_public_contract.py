#!/usr/bin/env python3
"""Build verifiable public catalog policy and bundle artifacts into catalog/dist.

Pure stdlib, deterministic output (no wall-clock timestamps). Consumes only public
inputs already committed in KolaFlow/catalog: catalog/dist snapshot shards, registry
sources/authors, provenance, aliases (module folds + tombstones) and the public legacy
zhiaon ID migration map. No private overlay (kolaflow/community) is merged here; those
remain owned by miniapp-server. Health observations stay outside these files so they
never overwrite business versions.

Outputs (all hashed by publish_manifest.py via OPTIONAL_AUX, except the pointer):
  authorization.json, aliases.json, legacy-id-aliases.json, source-contract.json,
  provenance.json (compact), catalog-bundle.json, catalog-meta-bundle.json,
  public-release.json (written by publish_manifest.py after producer-manifest.json).

Shapes intentionally match miniapp-server data_candidate.py outputs so existing
loadCatalog/Worker consumers and direct Raw/CDN readers speak the same contract.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
from urllib.parse import unquote, urlsplit

MAX_JSON_BYTES = 4 << 20
MAX_SHARD_BYTES = 512 * 1024
MAX_ALIAS_DEPTH = 8

MODULE_ID_RE = re.compile(r"^[a-z0-9][a-z0-9-]*:[A-Za-z0-9._~-]+$")
SOURCE_ID_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,47}$")
REPO_RE = re.compile(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
BLOB_SHA = re.compile(r"^(?:[0-9a-f]{40}|(?:sha256:)?[0-9a-f]{64})$")
SHARD_FILE_RE = re.compile(r"^catalog-[a-z0-9][a-z0-9-]*(?:-p[1-9][0-9]*)?\.json$")
UNSAFE_ICON_CHARS = re.compile(r"[\x00-\x1f\x7f-\x9f\s\\]")
TRAVERSAL_PATH = re.compile(r"/(?:\.|%2e){1,2}(?:/|$)", re.IGNORECASE)
UNSAFE_URL_CHARS_RE = re.compile("[\x00-\x1f\x7f-\x9f\u061c\u200b-\u200f\u202a-\u202e\u2066-\u2069]")
BAD_PERCENT_SYNTAX_RE = re.compile(r"%(?![0-9A-Fa-f]{2})")
BAD_PERCENT_TOKEN_RE = re.compile(r"%(?:25|00|2e|2f|5c)", re.IGNORECASE)

RESERVED_SOURCE_IDS = {"kolaflow", "community"}
SOURCE_TYPES = {"official", "third_party", "community"}
ADAPTER_TYPES = {"content-snapshot", "official-catalog", "github-repo", "github-release", "community-queue"}
PUBLIC_ADAPTERS = {"github-repo", "github-release"}

# Must equal catalog/internal/catalogsync ShardFields and miniapp-server SHARD_FIELDS.
SHARD_FIELDS = [
    "id",
    "sourceId",
    "sourceModuleId",
    "sourceType",
    "sourceName",
    "name",
    "description",
    "author",
    "maintainer",
    "categoryId",
    "rawCategory",
    "tags",
    "sourceUrl",
    "canonicalUrl",
    "rawUrl",
    "avatarOwner",
    "version",
    "updatedAt",
    "sourceCommittedAt",
    "blobSha",
    "fetchedAt",
    "platforms",
    "requirements",
    "capabilities",
    "riskFlags",
    "status",
    "reviewStatus",
]

TRUSTED_ICON_HOSTS = frozenset({
    "raw.githubusercontent.com", "is1-ssl.mzstatic.com", "avatars.githubusercontent.com",
    "cdn.jsdelivr.net", "fastly.jsdelivr.net", "gcore.jsdelivr.net",
})
ICON_TONES = frozenset({"teal", "blue", "green", "amber", "plum"})
NONE_LICENSE_POLICY_NOTE = "2026-12-23 维护者确认产品内可预览、复制与导入。原作者许可仍以原文或单独授权为准。"

CONTRACT_FILES = (
    "authorization.json",
    "aliases.json",
    "legacy-id-aliases.json",
    "source-contract.json",
    "provenance.json",
    "catalog-bundle.json",
    "catalog-meta-bundle.json",
)


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def digest(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def canonical_bytes(doc) -> bytes:
    return (json.dumps(doc, ensure_ascii=False, sort_keys=True, separators=(",", ":"), allow_nan=False) + "\n").encode("utf-8")


def _pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key: " + key)
        result[key] = value
    return result


def _constant(value):
    raise ValueError("invalid JSON constant: " + value)


def _reject_surrogates(value):
    if isinstance(value, str):
        require(not any(0xD800 <= ord(ch) <= 0xDFFF for ch in value), "invalid Unicode surrogate in string")
    elif isinstance(value, list):
        for item in value:
            _reject_surrogates(item)
    elif isinstance(value, dict):
        for key, item in value.items():
            _reject_surrogates(key)
            _reject_surrogates(item)


def strict_loads(data: bytes, max_bytes: int = MAX_JSON_BYTES):
    require(isinstance(data, (bytes, bytearray)), "JSON bytes required")
    require(len(data) <= max_bytes, "JSON document too large")
    try:
        text = bytes(data).decode("utf-8")
    except UnicodeDecodeError as exc:
        raise ValueError("invalid UTF-8") from exc
    require(not text.startswith("\ufeff"), "BOM rejected")
    require("\r" not in text, "CRLF rejected; LF required")
    try:
        value = json.loads(text, object_pairs_hook=_pairs, parse_constant=_constant)
    except json.JSONDecodeError as exc:
        raise ValueError("invalid JSON: " + exc.msg) from exc
    _reject_surrogates(value)
    return value


def is_int(value) -> bool:
    return isinstance(value, int) and not isinstance(value, bool)


def is_safe_https_url(value) -> bool:
    if not isinstance(value, str) or not value:
        return False
    try:
        parsed = urlsplit(value)
        port = parsed.port
    except ValueError:
        return False
    if parsed.scheme != "https" or not parsed.netloc:
        return False
    if parsed.username or parsed.password or parsed.fragment or parsed.query or port is not None:
        return False
    return True


def is_valid_release_url(raw_url, repo) -> bool:
    if not isinstance(raw_url, str) or not raw_url:
        return False
    if UNSAFE_URL_CHARS_RE.search(raw_url):
        return False
    if "?" in raw_url or "#" in raw_url or "\\" in raw_url:
        return False
    if not raw_url.startswith("https://github.com/"):
        return False
    url = urlsplit(raw_url)
    if url.scheme != "https" or url.netloc != "github.com" or url.query or url.fragment:
        return False
    if url.username or url.password:
        return False
    if BAD_PERCENT_SYNTAX_RE.search(url.path) or BAD_PERCENT_TOKEN_RE.search(url.path):
        return False
    prefix = "/" + repo + "/releases/latest/download/"
    if not url.path.startswith(prefix):
        return False
    asset = url.path[len(prefix):]
    if not asset or "/" in asset or "\\" in asset:
        return False
    try:
        unq_path = unquote(url.path, errors="strict")
        unq_asset = unquote(asset, errors="strict")
    except UnicodeDecodeError:
        return False
    if UNSAFE_URL_CHARS_RE.search(unq_path) or UNSAFE_URL_CHARS_RE.search(unq_asset):
        return False
    if "\\" in unq_path or (set(unq_path.split("/")) & {".", ".."}):
        return False
    if "/" in unq_asset or "\\" in unq_asset or unq_asset in {".", ".."}:
        return False
    return unq_asset.lower().endswith(".sgmodule") and len(unq_asset) > len(".sgmodule")


def valid_origin_url(raw_url: str, source: dict) -> bool:
    if source["adapter"] == "github-release":
        return is_valid_release_url(raw_url, source["repo"])
    if source["adapter"] != "github-repo":
        return False
    try:
        url = urlsplit(raw_url)
    except ValueError:
        return False
    return (
        url.scheme == "https"
        and url.netloc == "raw.githubusercontent.com"
        and not url.query
        and not url.fragment
        and not url.username
        and not url.password
        and not UNSAFE_URL_CHARS_RE.search(raw_url)
        and url.path.startswith("/" + source["repo"] + "/" + source["branch"] + "/")
        and not (set(unquote(url.path).split("/")) & {".", ".."})
    )


def validate_sources(doc) -> dict:
    require(isinstance(doc, dict) and set(doc) == {"schemaVersion", "sources"}, "sources config must have schemaVersion and sources")
    require(is_int(doc["schemaVersion"]) and doc["schemaVersion"] == 1, "sources schemaVersion must be 1")
    require(isinstance(doc["sources"], list), "sources must be a list")
    seen = set()
    for entry in doc["sources"]:
        require(isinstance(entry, dict), "source entry must be an object")
        for key in ("sourceId", "sourceType", "adapter", "name", "enabled"):
            require(key in entry, "source entry missing required field: " + key)
        sid = entry["sourceId"]
        require(isinstance(sid, str) and bool(SOURCE_ID_RE.match(sid)), "invalid sourceId: " + repr(sid))
        require(sid not in seen, "duplicate sourceId: " + sid)
        seen.add(sid)
        require(entry["sourceType"] in SOURCE_TYPES, "invalid sourceType for " + sid)
        require(entry["adapter"] in ADAPTER_TYPES, "invalid adapter for " + sid)
        require(isinstance(entry["enabled"], bool), "enabled must be boolean for " + sid)
        if entry["adapter"] in PUBLIC_ADAPTERS:
            repo = entry.get("repo")
            require(isinstance(repo, str) and bool(REPO_RE.match(repo)), "source requires valid owner/repo: " + sid)
            if entry["adapter"] == "github-repo":
                branch = entry.get("branch")
                require(isinstance(branch, str) and bool(branch.strip()), "github-repo source requires explicit branch: " + sid)
    return doc


def validate_public_registry(doc) -> dict:
    validate_sources(doc)
    for entry in doc["sources"]:
        sid = entry["sourceId"]
        require(sid not in RESERVED_SOURCE_IDS and entry["sourceType"] == "third_party", "public registry cannot contain internal source: " + sid)
        require(entry["adapter"] in PUBLIC_ADAPTERS, "public registry adapter must be public github adapter: " + sid)
    return doc


def validate_legacy_aliases(doc) -> dict:
    require(isinstance(doc, dict) and set(doc) == {"schemaVersion", "aliases"}, "legacy aliases must have schemaVersion and aliases")
    require(is_int(doc["schemaVersion"]) and doc["schemaVersion"] == 1, "legacy aliases schemaVersion must be 1")
    aliases = doc["aliases"]
    require(isinstance(aliases, dict), "aliases must be an object")
    for old_id, new_id in aliases.items():
        require(isinstance(old_id, str) and bool(MODULE_ID_RE.fullmatch(old_id)), "invalid legacy alias key")
        require(isinstance(new_id, str) and bool(MODULE_ID_RE.fullmatch(new_id)), "invalid legacy alias target")
        require(old_id != new_id, "self-referencing legacy alias: " + old_id)
    return doc


def valid_icon_url(raw) -> bool:
    if not isinstance(raw, str) or not raw or len(raw) > 512 or raw != raw.strip():
        return False
    if UNSAFE_ICON_CHARS.search(raw) or TRAVERSAL_PATH.search(raw):
        return False
    try:
        parts = urlsplit(raw)
        port = parts.port
    except ValueError:
        return False
    if parts.scheme != "https" or not raw.startswith("https://"):
        return False
    if parts.username is not None or parts.password is not None or port is not None:
        return False
    return parts.hostname in TRUSTED_ICON_HOSTS and bool(parts.path) and parts.path != "/"


def validate_module_icons(doc):
    require(isinstance(doc, dict) and is_int(doc.get("schemaVersion")) and doc["schemaVersion"] == 1 and isinstance(doc.get("icons"), dict), "invalid module-icons contract")
    for mod_id, entry in doc["icons"].items():
        require(isinstance(mod_id, str) and bool(mod_id) and isinstance(entry, dict), "invalid module-icons contract")
        if "u" in entry and entry["u"] not in (None, ""):
            require(valid_icon_url(entry["u"]), "invalid module-icons url")
        if "i" in entry:
            require(isinstance(entry["i"], str) and bool(entry["i"]), "invalid module-icons icon")
        if "t" in entry:
            require(isinstance(entry["t"], str) and entry["t"] in ICON_TONES, "invalid module-icons tone")


def verify_snapshot(root: Path) -> dict:
    idx_path = root / "catalog-index.json"
    require(idx_path.is_file() and not idx_path.is_symlink(), "missing catalog-index.json")
    index_doc = strict_loads(idx_path.read_bytes())
    required = {
        "schemaVersion", "snapshotVersion", "generatedAt", "taxonomyVersion",
        "taxonomySha256", "inputs", "categories", "sourceTypes", "shards", "summary",
    }
    require(isinstance(index_doc, dict) and set(index_doc) == required, "catalog-index.json keys mismatch")
    require(is_int(index_doc["schemaVersion"]) and index_doc["schemaVersion"] == 1, "invalid catalog-index schemaVersion")
    require(isinstance(index_doc["taxonomySha256"], str) and bool(SHA256_RE.fullmatch(index_doc["taxonomySha256"])), "invalid taxonomySha256")
    require(isinstance(index_doc["snapshotVersion"], str) and bool(index_doc["snapshotVersion"]), "invalid snapshotVersion")
    require(isinstance(index_doc["shards"], list) and isinstance(index_doc.get("summary"), dict), "invalid index shards/summary")

    expected_files = set()
    seen_ids = set()
    seen_sources = set()
    total = 0
    for entry in index_doc["shards"]:
        require(isinstance(entry, dict), "shard entry must be an object")
        fname = entry.get("file")
        require(isinstance(fname, str) and bool(SHARD_FILE_RE.fullmatch(fname)), "invalid shard filename")
        require(fname not in expected_files, "duplicate shard file in index: " + fname)
        expected_files.add(fname)
        sid = entry.get("sourceId")
        require(isinstance(sid, str) and bool(SOURCE_ID_RE.fullmatch(sid)), "invalid shard sourceId")
        require(sid not in RESERVED_SOURCE_IDS and entry.get("sourceType") == "third_party", "public snapshot shard must be third_party: " + sid)
        seen_sources.add(sid)
        shard_path = root / fname
        require(shard_path.is_file() and not shard_path.is_symlink(), "missing or symlinked shard: " + fname)
        raw = shard_path.read_bytes()
        require(len(raw) <= MAX_SHARD_BYTES, "shard exceeds 512 KiB: " + fname)
        require(is_int(entry.get("bytes")) and len(raw) == entry["bytes"], "shard byte size mismatch: " + fname)
        require(isinstance(entry.get("sha256"), str) and digest(raw) == entry["sha256"], "shard sha256 mismatch: " + fname)
        shard = strict_loads(raw, max_bytes=MAX_SHARD_BYTES)
        require(isinstance(shard, dict) and is_int(shard.get("v")) and shard.get("v") == 1 and shard.get("sourceId") == sid and shard.get("fields") == SHARD_FIELDS, "invalid shard schema: " + fname)
        rows = shard.get("rows")
        require(isinstance(rows, list) and is_int(entry.get("count")) and len(rows) == entry["count"], "shard count mismatch: " + fname)
        for row in rows:
            require(isinstance(row, list) and len(row) == len(SHARD_FIELDS), "malformed shard row in " + fname)
            item = dict(zip(SHARD_FIELDS, row))
            mid = item["id"]
            require(isinstance(mid, str) and bool(MODULE_ID_RE.fullmatch(mid)), "invalid module id")
            require(mid not in seen_ids, "duplicate module id across shards: " + mid)
            seen_ids.add(mid)
            require(item["reviewStatus"] == "approved" and item["status"] != "removed", "unapproved or removed module: " + mid)
            require(is_safe_https_url(item["rawUrl"]), "unsafe rawUrl in module: " + mid)
            require(item["sourceId"] == sid and item["sourceType"] == "third_party" and mid.startswith(sid + ":"), "catalog identity mismatch: " + mid)
        total += len(rows)

    actual_files = {
        p.name for p in root.glob("catalog-*.json")
        if p.name not in ("catalog-index.json", "catalog-audit.json", "catalog-bundle.json", "catalog-meta-bundle.json")
        and p.is_file()
    }
    require(actual_files == expected_files, "unexpected shard files: " + ", ".join(sorted(actual_files ^ expected_files)))
    require(index_doc["summary"].get("totalModules") == total, "summary.totalModules mismatch")
    require(index_doc["summary"].get("totalSources") == len(seen_sources), "summary.totalSources mismatch")
    return index_doc


def parse_provenance(raw: bytes | None) -> dict | None:
    if raw is None:
        return None
    doc = strict_loads(raw)
    require(isinstance(doc, dict) and is_int(doc.get("schemaVersion")) and doc["schemaVersion"] == 1, "invalid provenance contract")
    require(isinstance(doc.get("sources", {}), dict) and isinstance(doc.get("moduleOverrides", {}), dict), "invalid provenance contract")
    return doc


def effective_provenance_status(provenance_doc: dict | None, source_id: str, module_id: str) -> str:
    if not provenance_doc:
        return "unknown"
    override = (provenance_doc.get("moduleOverrides") or {}).get(module_id)
    if isinstance(override, dict):
        status = override.get("provenanceStatus")
        if isinstance(status, str) and status.strip():
            return status.strip()
    src = (provenance_doc.get("sources") or {}).get(source_id)
    if isinstance(src, dict):
        status = src.get("provenanceStatus")
        if isinstance(status, str) and status.strip():
            return status.strip()
    return "unknown"


def compact_provenance(provenance_doc: dict | None) -> dict | None:
    if provenance_doc is None:
        return None
    sources = {
        k: {"provenanceStatus": v["provenanceStatus"].strip()}
        for k, v in (provenance_doc.get("sources") or {}).items()
        if isinstance(v, dict) and isinstance(v.get("provenanceStatus"), str) and v["provenanceStatus"].strip()
    }
    overrides = {
        k: {"provenanceStatus": v["provenanceStatus"].strip()}
        for k, v in (provenance_doc.get("moduleOverrides") or {}).items()
        if isinstance(v, dict) and isinstance(v.get("provenanceStatus"), str) and v["provenanceStatus"].strip()
    }
    return {"schemaVersion": 1, "sources": sources, "moduleOverrides": overrides}


def valid_policy_id(mid) -> bool:
    return (
        isinstance(mid, str)
        and bool(MODULE_ID_RE.fullmatch(mid))
        and bool(SOURCE_ID_RE.fullmatch(mid.partition(":")[0]))
    )


def alias_policy(raw: bytes | None) -> tuple[dict, set[str]]:
    if raw is None:
        return {"schemaVersion": 1, "aliases": {}}, set()
    doc = strict_loads(raw)
    require(isinstance(doc, dict) and is_int(doc.get("schemaVersion")) and doc["schemaVersion"] == 1, "invalid aliases contract")
    entries = doc.get("tombstones", [])
    require(isinstance(entries, list), "invalid tombstones")
    tombstones = set()
    for entry in entries:
        mid = entry.get("moduleId") if isinstance(entry, dict) else entry
        if isinstance(entry, dict):
            require(entry.get("noResurrect", True) is True, "invalid tombstone noResurrect")
        require(valid_policy_id(mid), "invalid tombstone ID")
        require(not mid.startswith(("kolaflow:", "community:")), "reserved tombstone ID")
        tombstones.add(mid)
    if "aliases" not in doc or not isinstance(doc["aliases"], (list, dict)):
        require(False, "invalid aliases contract")
    return doc, tombstones


def resolve_module_aliases(doc, tombstones, authorized_ids, held_ids, blobs):
    def blob(mid):
        source = blobs.get(mid.partition(":")[0]) if isinstance(blobs, dict) else None
        value = source.get(mid) if isinstance(source, dict) else None
        return value if isinstance(value, str) and BLOB_SHA.fullmatch(value) else None

    raw_aliases = doc.get("aliases")
    raw_edges: dict[str, str] = {}
    if isinstance(raw_aliases, list):
        for entry in raw_aliases:
            if not isinstance(entry, dict) or entry.get("status") != "active":
                continue
            old_id = entry.get("oldId")
            new_id = entry.get("canonicalId")
            if not (valid_policy_id(old_id) and valid_policy_id(new_id)):
                continue
            if old_id == new_id or old_id in tombstones or new_id in tombstones:
                continue
            require(old_id not in raw_edges or raw_edges[old_id] == new_id, "conflicting active alias edges for " + old_id)
            raw_edges[old_id] = new_id
    elif isinstance(raw_aliases, dict):
        for old_id, new_id in raw_aliases.items():
            if not (valid_policy_id(old_id) and valid_policy_id(new_id)):
                continue
            if old_id == new_id or old_id in tombstones or new_id in tombstones:
                continue
            raw_edges[old_id] = new_id
    else:
        raise ValueError("invalid aliases contract")

    resolved: dict[str, str] = {}
    for old_id in sorted(raw_edges):
        if old_id.startswith(("kolaflow:", "community:", "zhiaon:")):
            continue
        visited = {old_id}
        cur = old_id
        steps = 0
        valid = True
        while cur in raw_edges:
            if steps >= MAX_ALIAS_DEPTH:
                valid = False
                break
            nxt = raw_edges[cur]
            if nxt in visited or nxt in tombstones or cur in held_ids or nxt.startswith(("kolaflow:", "community:", "zhiaon:")):
                valid = False
                break
            visited.add(nxt)
            cur = nxt
            steps += 1
        if valid and cur != old_id and cur not in tombstones and cur in authorized_ids:
            if old_id in authorized_ids:
                fingerprint = blob(old_id)
                if not fingerprint or fingerprint != blob(cur):
                    continue
            resolved[old_id] = cur
    return resolved


def _with_policy_note(entry: dict) -> dict:
    out = dict(entry)
    if out.get("license") == "NONE" and out.get("enabled"):
        note = str(out.get("notes") or "").strip()
        if NONE_LICENSE_POLICY_NOTE not in note:
            out["notes"] = (note + "；" if note else "") + NONE_LICENSE_POLICY_NOTE
    return out


def generate_public_contract(registry_entries: list[dict]) -> dict:
    third: dict[str, dict] = {}
    for entry in registry_entries:
        sid = entry["sourceId"]
        require(entry.get("sourceType") == "third_party" and entry.get("adapter") in PUBLIC_ADAPTERS and sid not in RESERVED_SOURCE_IDS, "non-public entry in public contract")
        third[sid] = _with_policy_note(entry)
    return {"schemaVersion": 1, "sources": [third[k] for k in sorted(third)]}


def compute_contract(out: Path, registry_dir: Path) -> tuple[dict[str, bytes], dict]:
    index = verify_snapshot(out)
    sources_doc = validate_public_registry(strict_loads((registry_dir / "sources.json").read_bytes()))
    registry_by_id = {s["sourceId"]: s for s in sources_doc["sources"]}

    audit = strict_loads((out / "catalog-audit.json").read_bytes())
    health = audit.get("sourceHealth", {}) if isinstance(audit, dict) else {}
    require(isinstance(health, dict), "invalid sourceHealth")
    published = {s["sourceId"] for s in index["shards"]}
    enabled = {s["sourceId"] for s in sources_doc["sources"] if s["enabled"]}
    require(published <= enabled, "snapshot includes disabled or unregistered source")
    missing = enabled - published
    require(all(health.get(s, {}).get("status") == "isolated" for s in missing), "missing healthy source")

    # Public contract: third-party registry sources only, preserving registry order.
    effective = [s for s in sources_doc["sources"] if s["sourceId"] not in missing]
    # Keep non-internal entries in registry order while matching enabled shard sourceIds exactly.
    contract = generate_public_contract(effective)
    enabled_contract = {s["sourceId"] for s in contract["sources"] if s["enabled"]}
    require(enabled_contract == published, "public contract enabled sources must match published shards")

    blobs = strict_loads((out / "module-blobs.json").read_bytes())
    require(isinstance(blobs, dict), "invalid module-blobs")

    prov_raw = (registry_dir / "provenance.json").read_bytes() if (registry_dir / "provenance.json").is_file() else None
    provenance_doc = parse_provenance(prov_raw)
    if provenance_doc is not None:
        for sid in provenance_doc.get("sources", {}):
            require(sid in registry_by_id, "provenance references unregistered source: " + sid)
        for mid in provenance_doc.get("moduleOverrides", {}):
            require(valid_policy_id(mid) and mid.partition(":")[0] in registry_by_id, "provenance override references non-public module: " + mid)

    aliases_raw = (registry_dir / "aliases.json").read_bytes() if (registry_dir / "aliases.json").is_file() else None
    alias_doc, revoked = alias_policy(aliases_raw)

    ids: dict[str, str] = {}
    held_ids: set[str] = set()
    external_ids: set[str] = set()
    shard_docs = {}
    for entry in index["shards"]:
        doc = strict_loads((out / entry["file"]).read_bytes(), max_bytes=MAX_SHARD_BYTES)
        shard_docs[entry["file"]] = doc
        source = registry_by_id[entry["sourceId"]]
        for row in doc["rows"]:
            item = dict(zip(doc["fields"], row))
            require(valid_origin_url(item["rawUrl"], source), "unapproved external origin for " + item["id"])
            external_ids.add(item["id"])
            if item["sourceType"] == "official" or item["reviewStatus"] != "approved" or item["status"] == "removed":
                continue
            if item["id"] in revoked:
                continue
            if effective_provenance_status(provenance_doc, item["sourceId"], item["id"]) == "converted-hold":
                held_ids.add(item["id"])
            else:
                ids[item["id"]] = item["rawUrl"]

    module_aliases = resolve_module_aliases(alias_doc, revoked, ids, held_ids, blobs)
    for old_id in module_aliases:
        ids.pop(old_id, None)
    # Held/revoked tombstones can never be fold targets (resolve_module_aliases already gates).

    legacy_path = registry_dir / "legacy-id-aliases.json"
    require(legacy_path.is_file() and not legacy_path.is_symlink(), "missing catalog/legacy-id-aliases.json")
    legacy_in = validate_legacy_aliases(strict_loads(legacy_path.read_bytes()))
    for old_id in legacy_in["aliases"]:
        require(old_id.startswith("zhiaon:"), "legacy alias key must use zhiaon namespace")
    legacy_aliases = {
        a: module_aliases.get(target, target)
        for a, target in legacy_in["aliases"].items()
        if a not in revoked and module_aliases.get(target, target) in ids
    }
    legacy_out = validate_legacy_aliases({"schemaVersion": 1, "aliases": legacy_aliases})
    require(external_ids and all(old.startswith("zhiaon:") and target in external_ids for old, target in legacy_out["aliases"].items()), "legacy aliases must target external modules")

    policy = {"ids": dict(sorted(ids.items()))}
    if held_ids:
        policy["heldModuleIds"] = sorted(held_ids)
    if revoked:
        policy["revokedModuleIds"] = sorted(revoked)
    aliases_doc = {"schemaVersion": 1, "aliases": dict(sorted(module_aliases.items()))}
    compact_prov = compact_provenance(provenance_doc)

    bundle_shards = []
    for s in index["shards"]:
        if s.get("sourceType") == "official" or s.get("count", 0) == 0:
            continue
        doc = shard_docs[s["file"]]
        entry = {"sourceId": doc["sourceId"], "fields": doc["fields"], "rows": doc["rows"]}
        if s.get("part") is not None:
            entry["part"] = s["part"]
        bundle_shards.append(entry)
    bundle = {"v": 1, "snapshotVersion": index["snapshotVersion"], "shards": bundle_shards}

    status = strict_loads((out / "status.json").read_bytes())
    require(isinstance(status.get("catalog"), dict), "producer status missing catalog object")
    require(status["catalog"].get("snapshotVersion") == index["snapshotVersion"], "status snapshotVersion must equal index snapshotVersion")
    require(status["catalog"].get("totalModules") == index["summary"]["totalModules"], "status totalModules must equal index")

    authors = strict_loads((registry_dir / "authors.json").read_bytes())
    out_authors = out / "authors.json"
    if out_authors.is_file():
        require(strict_loads(out_authors.read_bytes()) == authors, "out authors.json differs from registry authors")
    meta_files = {
        "status.json": status,
        "changelog.json": strict_loads((out / "changelog.json").read_bytes()),
        "authors.json": authors,
        "module-notes.json": strict_loads((out / "module-notes.json").read_bytes()),
        "dead-links.json": strict_loads((out / "dead-links.json").read_bytes()),
    }
    if (out / "module-icons.json").is_file():
        icons_doc = strict_loads((out / "module-icons.json").read_bytes())
        validate_module_icons(icons_doc)
        meta_files["module-icons.json"] = icons_doc
    meta_files["aliases.json"] = aliases_doc
    if compact_prov is not None:
        meta_files["provenance.json"] = compact_prov
    meta_bundle = {"v": 1, "files": meta_files}

    outputs = {
        "authorization.json": canonical_bytes(policy),
        "aliases.json": canonical_bytes(aliases_doc),
        "legacy-id-aliases.json": canonical_bytes(legacy_out),
        "source-contract.json": canonical_bytes(contract),
        "catalog-bundle.json": canonical_bytes(bundle),
        "catalog-meta-bundle.json": canonical_bytes(meta_bundle),
    }
    if compact_prov is not None:
        outputs["provenance.json"] = canonical_bytes(compact_prov)

    for name, raw in outputs.items():
        require(len(raw) <= MAX_JSON_BYTES, name + " exceeds 4 MiB")
    # Every meta file packed into the meta bundle is bound by producer-manifest.json (or core AUX).
    summary = {
        "snapshotVersion": index["snapshotVersion"],
        "modules": index["summary"]["totalModules"],
        "sources": len(published),
        "authorizedIds": len(ids),
        "heldModuleIds": len(held_ids),
        "revokedModuleIds": len(revoked),
        "moduleAliases": len(module_aliases),
        "legacyAliases": len(legacy_out["aliases"]),
        "metaFiles": sorted(meta_files),
        "bundleBytes": len(outputs["catalog-bundle.json"]),
        "metaBundleBytes": len(outputs["catalog-meta-bundle.json"]),
    }
    return outputs, summary


def check_release(out: Path) -> dict:
    manifest_path = out / "producer-manifest.json"
    require(manifest_path.is_file() and not manifest_path.is_symlink(), "missing producer-manifest.json")
    manifest_raw = manifest_path.read_bytes()
    manifest = strict_loads(manifest_raw)
    require(isinstance(manifest.get("files"), dict), "invalid producer manifest files")
    files = manifest["files"]
    for name in CONTRACT_FILES:
        if name == "provenance.json" and name not in files:
            continue
        meta = files.get(name)
        fp = out / name
        require(meta is not None and fp.is_file(), "contract file missing from manifest: " + name)
        raw = fp.read_bytes()
        require(len(raw) == meta.get("bytes") and digest(raw) == meta.get("sha256"), "contract file hash mismatch: " + name)
    pointer_path = out / "public-release.json"
    require(pointer_path.is_file() and not pointer_path.is_symlink(), "missing public-release.json")
    pointer = strict_loads(pointer_path.read_bytes())
    require(
        pointer.get("schemaVersion") == 1
        and pointer.get("producerManifestSha256") == digest(manifest_raw)
        and pointer.get("producerManifestBytes") == len(manifest_raw)
        and pointer.get("snapshotVersion") == manifest.get("snapshotVersion")
        and pointer.get("semanticDigest") == manifest.get("semanticDigest"),
        "public-release.json does not bind producer-manifest.json",
    )
    return {"producerManifestSha256": digest(manifest_raw), "snapshotVersion": manifest["snapshotVersion"], "files": len(files)}


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True, help="Snapshot output dir (catalog/dist)")
    parser.add_argument("--registry", type=Path, default=Path("catalog"), help="Public catalog sidecar/registry dir")
    parser.add_argument("--check", action="store_true", help="Verify on-disk contract files and release pointer without writing")
    args = parser.parse_args(argv)
    outputs, summary = compute_contract(args.out, args.registry)
    if args.check:
        for name, expected in outputs.items():
            fp = args.out / name
            require(fp.is_file() and not fp.is_symlink() and fp.read_bytes() == expected, "stale or missing contract file: " + name)
        check_release(args.out)
        print(json.dumps({"status": "ok", **summary}, ensure_ascii=False, sort_keys=True))
        return 0
    for name, raw in outputs.items():
        (args.out / name).write_bytes(raw)
    print(json.dumps({"status": "written", **summary}, ensure_ascii=False, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
