import importlib.util
import json
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest

REPO = Path(__file__).parents[1]


def load_module(name, rel):
    spec = importlib.util.spec_from_file_location(name, REPO / rel)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


bpc = load_module("build_public_contract", "scripts/build_public_contract.py")
pm = load_module("publish_manifest", "scripts/publish_manifest.py")

COMMIT = "d" * 40
BLOB_A = "a" * 40
BLOB_B = "b" * 40


def make_row(sid, mid, raw_url=None, blob=BLOB_A, prov_status=None):
    url = raw_url or f"https://raw.githubusercontent.com/example/{sid}/main/{mid.split(':')[1]}.sgmodule"
    vals = {
        "id": mid,
        "sourceId": sid,
        "sourceModuleId": mid.split(":", 1)[1],
        "sourceType": "third_party",
        "sourceName": sid,
        "name": mid,
        "description": "",
        "author": "author",
        "maintainer": "author",
        "categoryId": "adblock",
        "rawCategory": "adblock",
        "tags": [],
        "sourceUrl": f"https://github.com/example/{sid}",
        "canonicalUrl": url,
        "rawUrl": url,
        "avatarOwner": "example",
        "version": "1.0.0",
        "updatedAt": "2026-12-01",
        "sourceCommittedAt": "2026-12-01T00:00:00Z",
        "blobSha": blob,
        "fetchedAt": "2026-12-01T00:00:00Z",
        "platforms": [],
        "requirements": [],
        "capabilities": [],
        "riskFlags": [],
        "status": "active",
        "reviewStatus": "approved",
    }
    return [vals[f] for f in bpc.SHARD_FIELDS]


def write_json(path, doc):
    Path(path).write_bytes(bpc.canonical_bytes(doc))


def make_fixture(root: Path):
    registry = root / "catalog"
    dist = registry / "dist"
    registry.mkdir(parents=True)
    dist.mkdir()
    shutil.copyfile(REPO / "catalog" / "taxonomy.json", registry / "taxonomy.json")
    shutil.copyfile(REPO / "catalog" / "authors.json", registry / "authors.json")
    shutil.copyfile(REPO / "catalog" / "taxonomy.json", dist / "taxonomy.json")
    shutil.copyfile(REPO / "catalog" / "authors.json", dist / "authors.json")
    write_json(registry / "sources.json", {
        "schemaVersion": 1,
        "sources": [
            {
                "sourceId": "alpha", "sourceType": "third_party", "adapter": "github-repo",
                "name": "Alpha", "enabled": True, "repo": "example/alpha", "branch": "main", "license": "MIT",
            },
            {
                "sourceId": "beta", "sourceType": "third_party", "adapter": "github-repo",
                "name": "Beta", "enabled": True, "repo": "example/beta", "branch": "main", "license": "NONE",
            },
        ],
    })
    rows_alpha = [make_row("alpha", "alpha:m1", blob=BLOB_A), make_row("alpha", "alpha:mirror", blob=BLOB_A)]
    rows_beta = [make_row("beta", "beta:m2", blob=BLOB_B)]
    shards = []
    for sid, rows in (("alpha", rows_alpha), ("beta", rows_beta)):
        raw = bpc.canonical_bytes({"v": 1, "sourceId": sid, "fields": bpc.SHARD_FIELDS, "rows": rows})
        fname = f"catalog-{sid}.json"
        (dist / fname).write_bytes(raw)
        shards.append({
            "file": fname, "sourceId": sid, "sourceType": "third_party", "count": len(rows),
            "bytes": len(raw), "sha256": bpc.digest(raw), "part": None, "name": sid,
        })
    write_json(dist / "catalog-index.json", {
        "schemaVersion": 1, "snapshotVersion": "snap-fixture", "generatedAt": "2026-12-01T00:00:00Z",
        "taxonomyVersion": "1", "taxonomySha256": "c" * 64, "inputs": {"alpha": "t1", "beta": "t2"},
        "categories": [{"id": "adblock", "label": "去广告"}], "sourceTypes": {"third_party": 3},
        "shards": shards,
        "summary": {"totalModules": 3, "totalSources": 2, "unmappedCount": 0, "excludedByReview": 0, "fallbackSources": []},
    })
    write_json(dist / "module-blobs.json", {
        "alpha": {"alpha:m1": BLOB_A, "alpha:mirror": BLOB_A},
        "beta": {"beta:m2": BLOB_B},
    })
    write_json(dist / "catalog-audit.json", {"sourceHealth": {"alpha": {"status": "ok"}, "beta": {"status": "ok"}}})
    write_json(dist / "changelog.json", {"schemaVersion": 1, "events": []})
    write_json(dist / "module-notes.json", {"notes": {}})
    write_json(dist / "dead-links.json", {"schemaVersion": 1, "count": 0, "deadUrls": []})
    write_json(dist / "status.json", {
        "schemaVersion": 1,
        "catalog": {
            "snapshotVersion": "snap-fixture", "totalModules": 3, "totalSources": 2,
            "lastCheckedAt": "2026-12-01T00:00:00Z", "lastSuccessAt": "2026-12-01T00:00:00Z",
        },
        "linkCheck": {"lastSuccessAt": "2026-12-01T01:00:00Z", "dead": 0},
    })
    (dist / "semantic-digest.txt").write_text("e" * 64 + "\n", encoding="utf-8")
    write_json(registry / "aliases.json", {
        "schemaVersion": 1,
        "aliases": [
            {"oldId": "alpha:mirror", "canonicalId": "alpha:m1", "status": "active"},
            {"oldId": "alpha:cycle-a", "canonicalId": "alpha:cycle-b", "status": "active"},
            {"oldId": "alpha:cycle-b", "canonicalId": "alpha:cycle-a", "status": "active"},
            {"oldId": "alpha:to-dead", "canonicalId": "beta:revoked", "status": "active"},
            {"oldId": "alpha:inactive", "canonicalId": "alpha:m1", "status": "superseded"},
        ],
        "tombstones": [{"moduleId": "beta:revoked", "noResurrect": True}],
    })
    write_json(registry / "provenance.json", {
        "schemaVersion": 1,
        "sources": {"beta": {"provenanceStatus": "aggregate"}},
        "moduleOverrides": {"alpha:mirror": {"label": "x"}, "beta:revoked": {"provenanceStatus": "verified"}},
    })
    # Add converted-hold module alpha:held.
    idx = json.loads((dist / "catalog-index.json").read_text())
    for s in idx["shards"]:
        if s["sourceId"] == "alpha":
            doc = json.loads((dist / s["file"]).read_text())
            doc["rows"].append(make_row("alpha", "alpha:held", blob=BLOB_B))
            s["count"] = len(doc["rows"])
            raw = bpc.canonical_bytes(doc)
            (dist / s["file"]).write_bytes(raw)
            s["bytes"] = len(raw)
            s["sha256"] = bpc.digest(raw)
    idx["summary"]["totalModules"] = 4
    write_json(dist / "catalog-index.json", idx)
    write_json(dist / "status.json", {
        "schemaVersion": 1,
        "catalog": {
            "snapshotVersion": "snap-fixture", "totalModules": 4, "totalSources": 2,
            "lastCheckedAt": "2026-12-01T00:00:00Z", "lastSuccessAt": "2026-12-01T00:00:00Z",
        },
    })
    st_doc = json.loads((dist / "status.json").read_text())
    # provenance override for alpha:held
    write_json(registry / "provenance.json", {
        "schemaVersion": 1,
        "sources": {"beta": {"provenanceStatus": "aggregate"}},
        "moduleOverrides": {
            "alpha:held": {"provenanceStatus": "converted-hold"},
            "beta:revoked": {"provenanceStatus": "verified"},
        },
    })
    write_json(registry / "legacy-id-aliases.json", {
        "schemaVersion": 1,
        "aliases": {
            "zhiaon:old-m1": "alpha:m1",
            "zhiaon:old-mirror": "alpha:mirror",
            "zhiaon:old-dead": "beta:revoked",
            "zhiaon:old-held": "alpha:held",
            "zhiaon:old-missing": "alpha:does-not-exist",
        },
    })
    build_dist(dist, registry)
    return registry, dist


def build_dist(dist, registry, commit=COMMIT):
    import contextlib
    import io
    with contextlib.redirect_stdout(io.StringIO()):
        bpc.main(["--out", str(dist), "--registry", str(registry)])
    pm.build(dist, registry, commit)


def run_bpc(*args):
    import contextlib
    import io
    with contextlib.redirect_stdout(io.StringIO()):
        return bpc.main(list(args))


class PublicContractTests(unittest.TestCase):
    def test_happy_path_and_check_mode(self):
        with tempfile.TemporaryDirectory() as tmp:
            registry, dist = make_fixture(Path(tmp))
            summary = run_bpc("--out", str(dist), "--registry", str(registry), "--check")
            self.assertEqual(summary, 0)
            policy = json.loads((dist / "authorization.json").read_text())
            self.assertEqual(policy["ids"], {"alpha:m1": make_row("alpha", "alpha:m1")[14], "beta:m2": make_row("beta", "beta:m2")[14]})
            self.assertEqual(policy["heldModuleIds"], ["alpha:held"])
            self.assertEqual(policy["revokedModuleIds"], ["beta:revoked"])
            aliases = json.loads((dist / "aliases.json").read_text())
            # Mirror folds to alpha:m1 because git blobs agree; cycle & tombstone targets skipped.
            self.assertEqual(aliases["aliases"], {"alpha:mirror": "alpha:m1"})
            legacy = json.loads((dist / "legacy-id-aliases.json").read_text())["aliases"]
            self.assertEqual(legacy, {
                "zhiaon:old-m1": "alpha:m1",
                "zhiaon:old-mirror": "alpha:m1",
            })
            contract = json.loads((dist / "source-contract.json").read_text())
            self.assertEqual({s["sourceId"] for s in contract["sources"]}, {"alpha", "beta"})
            self.assertNotIn("kolaflow", {s["sourceId"] for s in contract["sources"]})
            beta_entry = next(s for s in contract["sources"] if s["sourceId"] == "beta")
            self.assertIn(bpc.NONE_LICENSE_POLICY_NOTE, beta_entry["notes"])
            bundle = json.loads((dist / "catalog-bundle.json").read_text())
            self.assertEqual(bundle["v"], 1)
            self.assertEqual(len(bundle["shards"]), 2)
            meta = json.loads((dist / "catalog-meta-bundle.json").read_text())
            self.assertEqual(meta["v"], 1)
            self.assertEqual(meta["files"]["provenance.json"], json.loads((dist / "provenance.json").read_text()))

            manifest = json.loads((dist / "producer-manifest.json").read_bytes())
            for name in bpc.CONTRACT_FILES:
                self.assertIn(name, manifest["files"])
                raw = (dist / name).read_bytes()
                self.assertEqual(manifest["files"][name]["sha256"], bpc.digest(raw))
            self.assertNotIn("public-release.json", manifest["files"])
            pointer = json.loads((dist / "public-release.json").read_text())
            raw_m = (dist / "producer-manifest.json").read_bytes()
            self.assertEqual(pointer["producerManifestSha256"], bpc.digest(raw_m))
            self.assertEqual(pointer["producerManifestBytes"], len(raw_m))

            # Stale / tampered contract file detected by --check.
            (dist / "authorization.json").write_bytes(b'{"ids":{}}\n')
            with self.assertRaises(ValueError):
                run_bpc("--out", str(dist), "--registry", str(registry), "--check")
            # Tampered manifest detected via pointer binding.
            build_dist(dist, registry)
            (dist / "public-release.json").write_text(json.dumps({"schemaVersion": 1, "producerManifestSha256": "0" * 64}))
            with self.assertRaises(ValueError):
                run_bpc("--out", str(dist), "--registry", str(registry), "--check")

    def test_mirror_blob_mismatch_not_folded(self):
        with tempfile.TemporaryDirectory() as tmp:
            registry, dist = make_fixture(Path(tmp))
            # Diverge mirror blob from target blob -> keep separate module, no fold.
            write_json(dist / "module-blobs.json", {
                "alpha": {"alpha:m1": BLOB_A, "alpha:mirror": "f" * 40},
                "beta": {"beta:m2": BLOB_B},
            })
            # Recompute semantic digest is producer's job; contract re-reads blobs directly.
            run_bpc("--out", str(dist), "--registry", str(registry))
            pm.build(dist, registry, COMMIT)
            policy = json.loads((dist / "authorization.json").read_text())
            self.assertIn("alpha:mirror", policy["ids"])
            self.assertEqual(json.loads((dist / "aliases.json").read_text())["aliases"], {})

    def test_reserved_private_inputs_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            registry, dist = make_fixture(Path(tmp))
            # Private source prefix in provenance override -> reject.
            write_json(registry / "provenance.json", {
                "schemaVersion": 1, "sources": {}, "moduleOverrides": {"kolaflow:secret": {"provenanceStatus": "verified"}},
            })
            with self.assertRaises(ValueError):
                bpc.compute_contract(dist, registry)
            # Private tombstone -> reject.
            write_json(registry / "provenance.json", {"schemaVersion": 1, "sources": {}, "moduleOverrides": {}})
            write_json(registry / "aliases.json", {
                "schemaVersion": 1, "aliases": {}, "tombstones": [{"moduleId": "community:x"}],
            })
            with self.assertRaises(ValueError):
                bpc.compute_contract(dist, registry)
            # Official shard in public dist -> reject.
            write_json(registry / "aliases.json", {"schemaVersion": 1, "aliases": {}, "tombstones": []})
            idx = json.loads((dist / "catalog-index.json").read_text())
            idx["shards"][0]["sourceType"] = "official"
            write_json(dist / "catalog-index.json", idx)
            with self.assertRaises(ValueError):
                bpc.compute_contract(dist, registry)

    def test_legacy_aliases_reject_non_zhiaon_and_self_reference(self):
        with tempfile.TemporaryDirectory() as tmp:
            registry, _ = make_fixture(Path(tmp))
            write_json(registry / "legacy-id-aliases.json", {
                "schemaVersion": 1, "aliases": {"kolaflow:x": "alpha:m1"},
            })
            with self.assertRaises(ValueError):
                bpc.compute_contract(Path(registry) / "dist", registry)
            write_json(registry / "legacy-id-aliases.json", {
                "schemaVersion": 1, "aliases": {"zhiaon:a": "zhiaon:a"},
            })
            with self.assertRaises(ValueError):
                bpc.compute_contract(Path(registry) / "dist", registry)

    def test_unsafe_urls_and_origins_rejected(self):
        bad_urls = [
            "http://raw.githubusercontent.com/example/alpha/main/x.sgmodule",
            "https://raw.githubusercontent.com/other/alpha/main/x.sgmodule",
            "https://raw.githubusercontent.com/example/alpha/main/../secret.sgmodule",
            "https://raw.githubusercontent.com/example/alpha/main/x.sgmodule?token=1",
            "https://user:pw@raw.githubusercontent.com/example/alpha/main/x.sgmodule",
            "https://raw.githubusercontent.com:8443/example/alpha/main/x.sgmodule",
        ]
        for bad in bad_urls:
            with self.subTest(url=bad), tempfile.TemporaryDirectory() as tmp:
                registry, dist = make_fixture(Path(tmp))
                for s in json.loads((dist / "catalog-index.json").read_text())["shards"]:
                    if s["sourceId"] == "alpha":
                        doc = json.loads((dist / s["file"]).read_text())
                        r_idx = bpc.SHARD_FIELDS.index("rawUrl")
                        doc["rows"][0][r_idx] = bad
                        raw = bpc.canonical_bytes(doc)
                        (dist / s["file"]).write_bytes(raw)
                        s["bytes"] = len(raw)
                        s["sha256"] = bpc.digest(raw)
                        idx_path = dist / "catalog-index.json"
                        idx_doc = json.loads(idx_path.read_text())
                        idx_doc["shards"] = [s if e["file"] == s["file"] else e for e in idx_doc["shards"]]
                        write_json(idx_path, idx_doc)
                with self.assertRaises(ValueError):
                    bpc.compute_contract(dist, registry)

    def test_strict_json_and_shard_tamper_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            registry, dist = make_fixture(Path(tmp))
            # Duplicate JSON key rejected.
            (dist / "dead-links.json").write_bytes(b'{"schemaVersion":1,"schemaVersion":1,"deadUrls":[]}')
            with self.assertRaises(ValueError):
                bpc.compute_contract(dist, registry)
        with tempfile.TemporaryDirectory() as tmp:
            registry, dist = make_fixture(Path(tmp))
            p = dist / "catalog-alpha.json"
            p.write_bytes(p.read_bytes() + b" ")
            with self.assertRaises(ValueError):
                bpc.compute_contract(dist, registry)

    def test_status_version_must_match_index(self):
        with tempfile.TemporaryDirectory() as tmp:
            registry, dist = make_fixture(Path(tmp))
            st = json.loads((dist / "status.json").read_text())
            st["catalog"]["snapshotVersion"] = "snap-other"
            write_json(dist / "status.json", st)
            with self.assertRaises(ValueError):
                bpc.compute_contract(dist, registry)

    def test_shard_fields_match_go_producer(self):
        src = (REPO / "internal" / "catalogsync" / "sync.go").read_text(encoding="utf-8")
        m = re.search(r"ShardFields\s*=\s*\[\]string\{(.*?)\}", src, re.S)
        self.assertIsNotNone(m)
        go_fields = re.findall(r'"([^"]+)"', m.group(1))
        self.assertEqual(bpc.SHARD_FIELDS, go_fields)

    def test_optional_aux_covers_public_contract_files(self):
        self.assertTrue(set(bpc.CONTRACT_FILES) <= pm.OPTIONAL_AUX)

    def test_workflow_orders_contract_build_before_manifest_and_keeps_dispatch(self):
        text = (REPO / ".github" / "workflows" / "catalog-sync.yml").read_text(encoding="utf-8")
        changed_block = text.split('if [ "$changed" = true ]; then', 1)[1].split("\n          fi", 1)[0]
        pos_build = changed_block.index("scripts/build_public_contract.py --out \"$OUT\"")
        pos_manifest = changed_block.index("scripts/publish_manifest.py --out \"$OUT\"")
        self.assertLess(pos_build, pos_manifest)
        self.assertIn('catalog/legacy-id-aliases.json', text.split("paths: [", 1)[1].split("]", 1)[0])
        self.assertIn("steps.publish.outputs.changed == 'true'", text)
        self.assertIn('通知 miniapp-server 拉取最新索引', text)


if __name__ == "__main__":
    unittest.main()
