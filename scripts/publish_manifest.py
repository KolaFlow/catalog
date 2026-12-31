#!/usr/bin/env python3
"""Bind a validated producer snapshot to its registry checkout, without a self-reference.

Only the 11 AUX files, the optional module-icons.json sidecar when present, plus the
shard files listed in catalog-index.json are hashed into manifest.files (the trusted
cross-repo input boundary). Operational sidecars such as script-urls.json are
intentionally excluded even when present in catalog/dist.

The commit argument is recorded as registryCommit: the input checkout commit that
supplied sources.json/authors.json/taxonomy.json. Downstream validate_producer checks
that registryCommit is an ancestor of the published producer commit and that the
registry files at registryCommit match the bytes hashed here. It is never the
self-referential SHA of the commit that contains producer-manifest.json.
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil

SHA = re.compile(r"^(?:[a-f0-9]{40}|[a-f0-9]{64})$")
SHARD = re.compile(r"catalog-[a-z0-9-]+\.json")
AUX = {
    "catalog-index.json", "catalog-audit.json", "registry.json", "authors.json",
    "taxonomy.json", "changelog.json", "module-notes.json", "module-blobs.json",
    "semantic-digest.txt", "status.json", "dead-links.json",
}
# Optional sidecars hashed only when the producer emitted them (keeps old snapshots valid).
OPTIONAL_AUX = {
    "module-icons.json",
    "authorization.json",
    "aliases.json",
    "legacy-id-aliases.json",
    "source-contract.json",
    "provenance.json",
    "catalog-bundle.json",
    "catalog-meta-bundle.json",
}
REGISTRY_FILES = {
    "registry.json": "sources.json",
    "authors.json": "authors.json",
    "taxonomy.json": "taxonomy.json",
}


def hash_bytes(raw):
    return hashlib.sha256(raw).hexdigest()


def build(out, registry, commit):
    if not SHA.fullmatch(commit):
        raise ValueError("invalid registry commit")
    for dst, src in REGISTRY_FILES.items():
        shutil.copyfile(registry / src, out / dst)
    idx = json.loads((out / "catalog-index.json").read_bytes())
    names = set(AUX)
    for name in OPTIONAL_AUX:
        optional = out / name
        if optional.is_file() and not optional.is_symlink():
            names.add(name)
    for entry in idx["shards"]:
        name = entry["file"]
        if not isinstance(name, str) or not SHARD.fullmatch(name):
            raise ValueError("invalid shard filename")
        names.add(name)
    manifest = {
        "schemaVersion": 1,
        "registryCommit": commit,
        "semanticDigest": (out / "semantic-digest.txt").read_text().strip(),
        "snapshotVersion": idx["snapshotVersion"],
        "files": {},
    }
    for name in sorted(names):
        raw = (out / name).read_bytes()
        manifest["files"][name] = {"sha256": hash_bytes(raw), "bytes": len(raw)}
    raw = (json.dumps(manifest, sort_keys=True, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    (out / "producer-manifest.json").write_bytes(raw)
    # Lightweight public pointer (not part of manifest.files to avoid self-reference).
    # Consumers pin producerManifestSha256, never a health commit or business HEAD guess.
    pointer = {
        "schemaVersion": 1,
        "snapshotVersion": idx["snapshotVersion"],
        "semanticDigest": manifest["semanticDigest"],
        "registryCommit": commit,
        "producerManifestSha256": hash_bytes(raw),
        "producerManifestBytes": len(raw),
    }
    (out / "public-release.json").write_bytes(
        (json.dumps(pointer, sort_keys=True, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    )
    return hash_bytes(raw)


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--registry", type=Path, required=True)
    p.add_argument("--commit", required=True)
    a = p.parse_args()
    print(build(a.out, a.registry, a.commit))
