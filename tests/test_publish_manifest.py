import hashlib
import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location(
    "publish_manifest", Path(__file__).parents[1] / "scripts" / "publish_manifest.py"
)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

COMMIT = "b" * 40


def make_snapshot(root, shard_files=("catalog-a.json",), extra_files=()):
    root = Path(root)
    out = root / "dist"
    out.mkdir(parents=True, exist_ok=True)
    (root / "sources.json").write_text('{"sources":[{"sourceId":"a"}]}\n', encoding="utf-8")
    (root / "authors.json").write_text('{"authors":{"a":{"name":"Kolacc"}}}\n', encoding="utf-8")
    (root / "taxonomy.json").write_text('{"version":"1.0.0","categories":[]}\n', encoding="utf-8")
    for name in module.AUX - {"registry.json", "authors.json", "taxonomy.json"}:
        if name == "semantic-digest.txt":
            continue
        doc = {"name": name}
        if name == "catalog-audit.json":
            doc = {"sourceHealth": {"a": {"status": "ok"}}}
        elif name == "dead-links.json":
            doc = {"schemaVersion": 1, "count": 0, "deadUrls": []}
        (out / name).write_text(json.dumps(doc), encoding="utf-8")
    (out / "semantic-digest.txt").write_text("a" * 64 + "\n", encoding="utf-8")
    (out / "catalog-index.json").write_text(
        json.dumps({"snapshotVersion": "snap-test", "shards": [{"file": s} for s in shard_files]}),
        encoding="utf-8",
    )
    for shard in shard_files:
        (out / shard).write_text("{}", encoding="utf-8")
    for extra in extra_files:
        (out / extra).write_text("{}", encoding="utf-8")
    return out


class ManifestTests(unittest.TestCase):
    def test_byte_binding_and_boundary(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            shards = ("catalog-a.json", "catalog-a-p2.json")
            out = make_snapshot(
                root, shards, extra_files=("script-urls.json", "unrelated.txt", "catalog-extra.json")
            )
            # Stale placeholder registry files in out must be replaced byte-for-byte from registry.
            for stale in ("registry.json", "authors.json", "taxonomy.json"):
                (out / stale).write_text('{"stale":true}', encoding="utf-8")

            digest = module.build(out, root, COMMIT)
            raw = (out / "producer-manifest.json").read_bytes()
            doc = json.loads(raw)

            self.assertEqual(digest, hashlib.sha256(raw).hexdigest())
            self.assertTrue(raw.endswith(b"\n"))
            expected_keys = set(module.AUX) | set(shards)
            self.assertEqual(set(doc["files"]), expected_keys)
            self.assertEqual(len(module.AUX), 11)
            self.assertNotIn("script-urls.json", doc["files"])
            self.assertNotIn("unrelated.txt", doc["files"])
            self.assertNotIn("catalog-extra.json", doc["files"])
            self.assertNotIn("producer-manifest.json", doc["files"])
            self.assertEqual(doc["schemaVersion"], 1)
            self.assertEqual(doc["registryCommit"], COMMIT)
            self.assertEqual(doc["semanticDigest"], "a" * 64)
            self.assertEqual(doc["snapshotVersion"], "snap-test")

            for dst, src in module.REGISTRY_FILES.items():
                self.assertEqual((out / dst).read_bytes(), (root / src).read_bytes())
            for name, info in doc["files"].items():
                data = (out / name).read_bytes()
                self.assertEqual(info["sha256"], hashlib.sha256(data).hexdigest())
                self.assertEqual(info["bytes"], len(data))

    def test_optional_module_icons_hashed_only_when_present(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            out = make_snapshot(root)
            module.build(out, root, COMMIT)
            doc = json.loads((out / "producer-manifest.json").read_bytes())
            self.assertNotIn("module-icons.json", doc["files"])

            (out / "module-icons.json").write_text(
                '{"schemaVersion":1,"count":0,"icons":{}}', encoding="utf-8"
            )
            module.build(out, root, COMMIT)
            doc = json.loads((out / "producer-manifest.json").read_bytes())
            self.assertIn("module-icons.json", doc["files"])
            raw = (out / "module-icons.json").read_bytes()
            self.assertEqual(doc["files"]["module-icons.json"]["bytes"], len(raw))
            self.assertEqual(doc["files"]["module-icons.json"]["sha256"], hashlib.sha256(raw).hexdigest())

    def test_public_release_pointer_binds_manifest_without_self_reference(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            out = make_snapshot(root, extra_files=("authorization.json", "legacy-id-aliases.json"))
            digest = module.build(out, root, COMMIT)
            raw = (out / "producer-manifest.json").read_bytes()
            doc = json.loads(raw)
            self.assertIn("authorization.json", doc["files"])
            self.assertIn("legacy-id-aliases.json", doc["files"])
            self.assertNotIn("public-release.json", doc["files"])
            self.assertNotIn("public-release.json", module.OPTIONAL_AUX)
            self.assertEqual(digest, hashlib.sha256(raw).hexdigest())
            ptr = json.loads((out / "public-release.json").read_bytes())
            self.assertEqual(set(ptr), {
                "schemaVersion", "snapshotVersion", "semanticDigest", "registryCommit",
                "producerManifestSha256", "producerManifestBytes",
            })
            self.assertEqual(ptr["schemaVersion"], 1)
            self.assertEqual(ptr["producerManifestSha256"], digest)
            self.assertEqual(ptr["producerManifestBytes"], len(raw))
            self.assertEqual(ptr["snapshotVersion"], "snap-test")

    def test_missing_required_aux_raises(self):
        for missing in ("dead-links.json", "status.json", "module-blobs.json", "catalog-audit.json"):
            with self.subTest(missing=missing), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                out = make_snapshot(root)
                (out / missing).unlink()
                with self.assertRaises(FileNotFoundError):
                    module.build(out, root, COMMIT)

    def test_missing_shard_file_raises(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            out = make_snapshot(root, shard_files=("catalog-missing.json",))
            (out / "catalog-missing.json").unlink()
            (out / "catalog-index.json").write_text(
                json.dumps({"snapshotVersion": "s", "shards": [{"file": "catalog-missing.json"}]}),
                encoding="utf-8",
            )
            with self.assertRaises(FileNotFoundError):
                module.build(out, root, COMMIT)

    def test_invalid_shard_filenames_rejected(self):
        bad_names = (
            "../escape.json",
            "catalog-../x.json",
            "sub/catalog-a.json",
            "catalog-A.json",
            "catalog_a.json",
            "catalog-a.json.bak",
            "foo.json",
            "",
            "catalog-a.json ",
        )
        for bad in bad_names:
            with self.subTest(shard=bad), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                out = make_snapshot(root)
                (out / "catalog-index.json").write_text(
                    json.dumps({"snapshotVersion": "s", "shards": [{"file": bad}]}), encoding="utf-8"
                )
                with self.assertRaises(ValueError):
                    module.build(out, root, COMMIT)
        for non_str in (123, None, True):
            with self.subTest(shard=non_str), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                out = make_snapshot(root)
                (out / "catalog-index.json").write_text(
                    json.dumps({"snapshotVersion": "s", "shards": [{"file": non_str}]}), encoding="utf-8"
                )
                with self.assertRaises(ValueError):
                    module.build(out, root, COMMIT)

    def test_invalid_registry_commit_rejected(self):
        for bad in ("short", "g" * 40, "A" * 40, "a" * 39, "a" * 41, ""):
            with self.subTest(commit=bad), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                out = make_snapshot(root)
                with self.assertRaises(ValueError):
                    module.build(out, root, bad)

    def test_64_hex_registry_commit_accepted(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            out = make_snapshot(root)
            module.build(out, root, "c" * 64)
            doc = json.loads((out / "producer-manifest.json").read_bytes())
            self.assertEqual(doc["registryCommit"], "c" * 64)


if __name__ == "__main__":
    unittest.main()
