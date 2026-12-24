#!/usr/bin/env python3
"""Bind a validated producer snapshot to its registry checkout, without a self-reference."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil

SHA = re.compile(r"^(?:[a-f0-9]{40}|[a-f0-9]{64})$")
def hash_bytes(raw):
    return hashlib.sha256(raw).hexdigest()

def build(out, registry, commit):
    if not SHA.fullmatch(commit):
        raise ValueError("invalid registry commit")
    for dst, src in {"registry.json":"sources.json", "authors.json":"authors.json", "taxonomy.json":"taxonomy.json"}.items():
        shutil.copyfile(registry / src, out / dst)
    idx = json.loads((out / "catalog-index.json").read_bytes())
    names = {"catalog-index.json","catalog-audit.json","registry.json","authors.json","taxonomy.json",
             "changelog.json","module-notes.json","module-blobs.json","semantic-digest.txt","status.json","dead-links.json"}
    for entry in idx["shards"]:
        name = entry["file"]
        if not re.fullmatch(r"catalog-[a-z0-9-]+\.json", name):
            raise ValueError("invalid shard filename")
        names.add(name)
    manifest = {"schemaVersion":1,"registryCommit":commit,"semanticDigest":(out/"semantic-digest.txt").read_text().strip(),
                "snapshotVersion":idx["snapshotVersion"],"files":{}}
    for name in sorted(names):
        raw = (out / name).read_bytes()
        manifest["files"][name] = {"sha256":hash_bytes(raw),"bytes":len(raw)}
    raw = (json.dumps(manifest,sort_keys=True,ensure_ascii=False,separators=(",",":"))+"\n").encode()
    (out/"producer-manifest.json").write_bytes(raw)
    return hash_bytes(raw)

if __name__ == "__main__":
    p=argparse.ArgumentParser()
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("--registry",type=Path,required=True)
    p.add_argument("--commit",required=True)
    a=p.parse_args()
    print(build(a.out,a.registry,a.commit))
