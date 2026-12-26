import json
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import build_provenance_ledger as bpl  # noqa: E402


class TestProvenanceLedger(unittest.TestCase):
    def _write_json(self, path: Path, payload: object) -> None:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(payload, ensure_ascii=False), encoding="utf-8")

    def test_synthetic_ledger_duplicates_overrides_and_stale(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            tmp = Path(td)
            sources = {
                "schemaVersion": 1,
                "sources": [
                    {"sourceId": "alpha", "license": "MIT"},
                    {"sourceId": "beta", "license": "NONE"},
                ],
            }
            provenance = {
                "schemaVersion": 1,
                "sources": {
                    "alpha": {
                        "provenanceStatus": "verified-author",
                        "formatOrigin": "native-surge",
                        "license": {"spdx": "MIT", "source": "https://example.com/a", "note": "mit"},
                        "riskTags": ["mitm"],
                        "decisionBasis": "official",
                    },
                    "beta": {
                        "provenanceStatus": "converted-hold",
                        "formatOrigin": "unknown",
                        "license": {"spdx": "NONE", "source": "", "note": "none"},
                        "riskTags": [],
                        "decisionBasis": "hold",
                    },
                },
                "moduleOverrides": {
                    "alpha:mod2": {
                        "provenanceStatus": "aggregate",
                        "formatOrigin": "converted",
                        "license": {"spdx": "MIT", "source": "", "note": "override"},
                        "riskTags": ["cookie", "script"],
                        "decisionBasis": "manual override",
                    }
                },
            }
            fields = ["id", "sourceId", "rawUrl", "blobSha", "sourceCommittedAt", "updatedAt"]
            self._write_json(tmp / "sources.json", sources)
            self._write_json(tmp / "provenance.json", provenance)
            self._write_json(
                tmp / "dist" / "catalog-index.json",
                {
                    "schemaVersion": 1,
                    "generatedAt": "2026-12-26T00:00:00Z",
                    "shards": [
                        {"file": "catalog-alpha.json", "sourceId": "alpha"},
                        {"file": "catalog-beta.json", "sourceId": "beta"},
                    ],
                },
            )
            self._write_json(
                tmp / "dist" / "catalog-alpha.json",
                {
                    "fields": fields,
                    "rows": [
                        ["alpha:mod1", "alpha", "https://raw.githubusercontent.com/o/r/main/a1.sgmodule", "sha1", "2026-12-01", ""],
                        ["alpha:mod2", "alpha", "https://raw.githubusercontent.com/o/r/main/a2.sgmodule", "", "2026-12-10", ""],
                    ],
                },
            )
            self._write_json(
                tmp / "dist" / "catalog-beta.json",
                {
                    "fields": fields,
                    "rows": [
                        ["beta:mod1", "beta", "https://raw.githubusercontent.com/o/r/main/b1.sgmodule", "sha1", "2025-01-01", ""],
                    ],
                },
            )

            ledger = bpl.build_ledger(
                tmp / "sources.json",
                tmp / "provenance.json",
                tmp / "dist",
                "abc123",
            )

            self.assertEqual(ledger["schemaVersion"], 1)
            self.assertEqual(ledger["baselineCommit"], "abc123")
            self.assertEqual(ledger["totalSources"], 2)
            self.assertEqual(ledger["totalModules"], 3)
            self.assertEqual(ledger["uniqueBlobs"], 1)
            self.assertEqual(ledger["duplicateDisplayCount"], 1)
            self.assertEqual(ledger["exactDuplicateGroupCount"], 1)
            self.assertEqual(
                ledger["exactDuplicateGroups"],
                [{"blobSha": "sha1", "count": 2, "moduleIds": ["alpha:mod1", "beta:mod1"]}],
            )
            self.assertEqual(ledger["convertedHoldCount"], 1)
            self.assertEqual(ledger["staleSourcesCount"], 1)
            by_id = {m["moduleId"]: m for m in ledger["modules"]}
            self.assertEqual(by_id["alpha:mod1"]["path"], "o/r/main/a1.sgmodule")
            self.assertEqual(by_id["alpha:mod2"]["provenanceStatus"], "aggregate")
            self.assertEqual(by_id["alpha:mod2"]["formatOrigin"], "converted")
            self.assertEqual(by_id["alpha:mod2"]["riskTags"], ["cookie", "script"])

    def test_real_catalog_ledger_matches_generated_file(self) -> None:
        ledger_path = ROOT / "catalog" / "provenance-ledger.json"
        self.assertTrue(ledger_path.exists(), "catalog/provenance-ledger.json must exist")
        on_disk = json.loads(ledger_path.read_text(encoding="utf-8"))
        rebuilt = bpl.build_ledger(
            ROOT / "catalog" / "sources.json",
            ROOT / "catalog" / "provenance.json",
            ROOT / "catalog" / "dist",
            on_disk["baselineCommit"],
        )
        self.assertEqual(on_disk, rebuilt)
        self.assertEqual(on_disk["totalSources"], 79)
        self.assertEqual(on_disk["totalModules"], 1779)
        self.assertEqual(len(on_disk["modules"]), 1779)
        self.assertEqual(
            set(on_disk["provenanceCounts"].keys()),
            {"verified-author", "unknown", "converted-hold", "aggregate"},
        )
        self.assertEqual(
            sum(v["modules"] for v in on_disk["provenanceCounts"].values()),
            on_disk["totalModules"],
        )
        self.assertEqual(
            sum(v["sources"] for v in on_disk["provenanceCounts"].values()),
            on_disk["totalSources"],
        )


if __name__ == "__main__":
    unittest.main()
