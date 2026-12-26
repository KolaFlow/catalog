#!/usr/bin/env python3
"""Generate reproducible provenance ledger from sources, provenance, and dist shards."""

from __future__ import annotations

import argparse
import collections
import datetime
import json
import subprocess
from pathlib import Path
from typing import Any
from urllib.parse import urlparse

SCHEMA_VERSION = 1
PROVENANCE_STATUSES = ("verified-author", "unknown", "converted-hold", "aggregate")
FORMAT_ORIGINS = ("native-surge", "converted", "unknown")
RISK_TAGS = ("cookie", "credential", "mitm", "script", "unlock")
STALE_DAYS = 180


def _read_json(path: Path) -> Any:
    with path.open("r", encoding="utf-8") as f:
        return json.load(f)


def _git_head(repo_root: Path) -> str:
    return subprocess.check_output(
        ["git", "-C", str(repo_root), "rev-parse", "HEAD"],
        text=True,
    ).strip()


def _extract_path(rec: dict[str, Any]) -> str:
    for key in ("rawUrl", "canonicalUrl", "sourceUrl"):
        val = (rec.get(key) or "").strip()
        if not val:
            continue
        parsed = urlparse(val)
        return parsed.path.lstrip("/")
    return ""


def _parse_date(raw: str) -> datetime.date | None:
    s = (raw or "").strip()
    if len(s) < 10:
        return None
    try:
        return datetime.date.fromisoformat(s[:10])
    except ValueError:
        return None


def _validate_entry(scope: str, entry: dict[str, Any], expected_spdx: str | None = None) -> None:
    if entry.get("provenanceStatus") not in PROVENANCE_STATUSES:
        raise ValueError(f"{scope}: invalid provenanceStatus {entry.get('provenanceStatus')!r}")
    if entry.get("formatOrigin") not in FORMAT_ORIGINS:
        raise ValueError(f"{scope}: invalid formatOrigin {entry.get('formatOrigin')!r}")
    lic = entry.get("license")
    if not isinstance(lic, dict):
        raise ValueError(f"{scope}: license must be an object")
    for field in ("spdx", "source", "note"):
        if field not in lic or not isinstance(lic[field], str):
            raise ValueError(f"{scope}: license.{field} must be a string")
    if not lic["spdx"].strip():
        raise ValueError(f"{scope}: license.spdx must be non-empty")
    if expected_spdx is not None and lic["spdx"] != expected_spdx:
        raise ValueError(f"{scope}: license.spdx {lic['spdx']!r} != sources.json {expected_spdx!r}")
    tags = entry.get("riskTags")
    if not isinstance(tags, list) or any(t not in RISK_TAGS for t in tags):
        raise ValueError(f"{scope}: invalid riskTags {tags!r}")
    if tags != sorted(set(tags)):
        raise ValueError(f"{scope}: riskTags must be sorted and unique")
    if not isinstance(entry.get("decisionBasis"), str) or not entry["decisionBasis"].strip():
        raise ValueError(f"{scope}: decisionBasis must be non-empty")


def build_ledger(
    sources_path: Path,
    provenance_path: Path,
    dist_dir: Path,
    baseline_commit: str,
) -> dict[str, Any]:
    sources_doc = _read_json(sources_path)
    prov_doc = _read_json(provenance_path)
    index_doc = _read_json(dist_dir / "catalog-index.json")

    if prov_doc.get("schemaVersion") != SCHEMA_VERSION:
        raise ValueError(f"unsupported provenance schemaVersion: {prov_doc.get('schemaVersion')!r}")

    sources_list = sources_doc.get("sources") or []
    source_map = {s["sourceId"]: s for s in sources_list}
    prov_sources = prov_doc.get("sources") or {}
    overrides = prov_doc.get("moduleOverrides") or {}

    if set(source_map.keys()) != set(prov_sources.keys()):
        missing = sorted(set(source_map.keys()) - set(prov_sources.keys()))
        extra = sorted(set(prov_sources.keys()) - set(source_map.keys()))
        raise ValueError(f"provenance coverage mismatch: missing={missing} extra={extra}")

    for sid, src in source_map.items():
        _validate_entry(f"sources.{sid}", prov_sources[sid], expected_spdx=src["license"])
    for mod_id, entry in overrides.items():
        if mod_id.count(":") != 1:
            raise ValueError(f"invalid moduleOverrides key: {mod_id!r}")
        sid, slug = mod_id.split(":", 1)
        if not sid or not slug or sid not in source_map:
            raise ValueError(f"invalid moduleOverrides key: {mod_id!r}")
        _validate_entry(f"moduleOverrides.{mod_id}", entry)

    ref_date = _parse_date(index_doc.get("generatedAt", "")) or datetime.date.today()
    stale_cutoff = ref_date - datetime.timedelta(days=STALE_DAYS)

    modules: list[dict[str, Any]] = []
    blob_groups: dict[str, list[str]] = collections.defaultdict(list)
    latest_date_by_source: dict[str, datetime.date] = {}

    for shard_meta in index_doc.get("shards") or []:
        shard_path = dist_dir / shard_meta["file"]
        shard = _read_json(shard_path)
        fields = shard["fields"]
        for row in shard["rows"]:
            rec = dict(zip(fields, row))
            sid = rec["sourceId"]
            mod_id = rec["id"]
            if sid not in prov_sources:
                raise ValueError(f"shard module {mod_id!r} references unknown sourceId {sid!r}")
            eff = overrides.get(mod_id, prov_sources[sid])
            blob_sha = (rec.get("blobSha") or "").strip()
            if blob_sha:
                blob_groups[blob_sha].append(mod_id)

            d = _parse_date(rec.get("sourceCommittedAt") or "") or _parse_date(rec.get("updatedAt") or "")
            if d is not None:
                prev = latest_date_by_source.get(sid)
                if prev is None or d > prev:
                    latest_date_by_source[sid] = d

            modules.append(
                {
                    "sourceId": sid,
                    "moduleId": mod_id,
                    "path": _extract_path(rec),
                    "blobSha": blob_sha,
                    "provenanceStatus": eff["provenanceStatus"],
                    "formatOrigin": eff["formatOrigin"],
                    "license": {
                        "spdx": eff["license"]["spdx"],
                        "source": eff["license"]["source"],
                        "note": eff["license"]["note"],
                    },
                    "riskTags": list(eff["riskTags"]),
                    "decisionBasis": eff["decisionBasis"],
                }
            )

    modules.sort(key=lambda m: m["moduleId"])

    exact_duplicate_groups = [
        {"blobSha": sha, "count": len(ids), "moduleIds": sorted(ids)}
        for sha, ids in blob_groups.items()
        if len(ids) > 1
    ]
    exact_duplicate_groups.sort(key=lambda g: (-g["count"], g["blobSha"]))

    unique_blobs = len(blob_groups)
    non_empty_blob_rows = sum(len(ids) for ids in blob_groups.values())
    duplicate_display_count = non_empty_blob_rows - unique_blobs

    src_status_counts = collections.Counter(prov_sources[sid]["provenanceStatus"] for sid in source_map)
    mod_status_counts = collections.Counter(m["provenanceStatus"] for m in modules)

    total_sources = len(source_map)
    total_modules = len(modules)

    provenance_counts: dict[str, dict[str, Any]] = {}
    for status in PROVENANCE_STATUSES:
        sc = src_status_counts[status]
        mc = mod_status_counts[status]
        provenance_counts[status] = {
            "sources": sc,
            "sourcePct": round((sc / total_sources) * 100, 2) if total_sources else 0.0,
            "modules": mc,
            "modulePct": round((mc / total_modules) * 100, 2) if total_modules else 0.0,
        }

    stale_sources_count = sum(
        1
        for sid in source_map
        if sid not in latest_date_by_source or latest_date_by_source[sid] < stale_cutoff
    )

    return {
        "schemaVersion": SCHEMA_VERSION,
        "baselineCommit": baseline_commit,
        "staleReferenceDate": ref_date.isoformat(),
        "totalSources": total_sources,
        "totalModules": total_modules,
        "uniqueBlobs": unique_blobs,
        "duplicateDisplayCount": duplicate_display_count,
        "exactDuplicateGroupCount": len(exact_duplicate_groups),
        "exactDuplicateGroups": exact_duplicate_groups,
        "provenanceCounts": provenance_counts,
        "convertedHoldCount": mod_status_counts["converted-hold"],
        "staleSourcesCount": stale_sources_count,
        "modules": modules,
    }


def main() -> None:
    repo_root = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(description="Build catalog provenance ledger JSON.")
    parser.add_argument("--sources", type=Path, default=repo_root / "catalog" / "sources.json")
    parser.add_argument("--provenance", type=Path, default=repo_root / "catalog" / "provenance.json")
    parser.add_argument("--dist-dir", type=Path, default=repo_root / "catalog" / "dist")
    parser.add_argument("--out", type=Path, default=repo_root / "catalog" / "provenance-ledger.json")
    parser.add_argument("--baseline-commit", type=str, default="")
    args = parser.parse_args()

    baseline = args.baseline_commit.strip() or _git_head(repo_root)
    ledger = build_ledger(args.sources, args.provenance, args.dist_dir, baseline)
    args.out.parent.mkdir(parents=True, exist_ok=True)
    with args.out.open("w", encoding="utf-8") as f:
        json.dump(ledger, f, ensure_ascii=False, indent=2)
        f.write("\n")


if __name__ == "__main__":
    main()
