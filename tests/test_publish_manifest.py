import hashlib
import importlib.util
import json
import tempfile
import unittest
from pathlib import Path
spec=importlib.util.spec_from_file_location("publish_manifest",Path(__file__).parents[1]/"scripts/publish_manifest.py")
module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
class ManifestTests(unittest.TestCase):
    def test_byte_binding_and_boundary(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp);out=root/"dist";out.mkdir()
            for f in ("sources.json","authors.json","taxonomy.json"): (root/f).write_text("{}")
            for f in ("catalog-audit.json","changelog.json","module-notes.json","module-blobs.json","status.json","dead-links.json","script-urls.json","catalog-a.json"): (out/f).write_text("{}")
            (out/"semantic-digest.txt").write_text("a"*64)
            (out/"catalog-index.json").write_text(json.dumps({"snapshotVersion":"snap","shards":[{"file":"catalog-a.json"}]}))
            digest=module.build(out,root,"b"*40)
            doc=json.loads((out/"producer-manifest.json").read_bytes())
            self.assertEqual(digest,hashlib.sha256((out/"producer-manifest.json").read_bytes()).hexdigest())
            self.assertNotIn("script-urls.json",doc["files"])
            for name,info in doc["files"].items():
                self.assertEqual(info["sha256"],hashlib.sha256((out/name).read_bytes()).hexdigest())
