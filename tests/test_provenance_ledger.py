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
                        "formatOrigin": "converted",
                        "license": {"spdx": "NONE", "source": "", "note": "none"},
                        "riskTags": [],
                        "decisionBasis": "hold",
                        "evidenceUrls": ["https://example.com/beta.plugin"],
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
            self.assertNotIn("evidenceUrls", by_id["alpha:mod1"])
            self.assertEqual(by_id["alpha:mod2"]["provenanceStatus"], "aggregate")
            self.assertEqual(by_id["alpha:mod2"]["formatOrigin"], "converted")
            self.assertEqual(by_id["alpha:mod2"]["riskTags"], ["cookie", "script"])
            self.assertEqual(by_id["beta:mod1"]["evidenceUrls"], ["https://example.com/beta.plugin"])

            exported = bpl.export_converted_hold(ledger)
            self.assertEqual(exported["convertedHoldCount"], 1)
            self.assertEqual(exported["bySource"], {"beta": 1})
            self.assertEqual(len(exported["items"]), 1)
            self.assertEqual(exported["items"][0]["moduleId"], "beta:mod1")
            self.assertEqual(exported["items"][0]["evidenceUrls"], ["https://example.com/beta.plugin"])

    def test_validate_entry_rejects_invalid_converted_hold_and_evidence_urls(self) -> None:
        base = {
            "provenanceStatus": "converted-hold",
            "formatOrigin": "converted",
            "license": {"spdx": "NONE", "source": "", "note": "n"},
            "riskTags": ["mitm"],
            "decisionBasis": "port",
            "evidenceUrls": ["https://example.com/a.plugin"],
        }
        bpl._validate_entry("ok", base)
        bpl._validate_entry("max port", {**base, "evidenceUrls": ["https://[::1]:65535/a"]})

        cases = [
            ("missing evidenceUrls", {k: v for k, v in base.items() if k != "evidenceUrls"}, "evidenceUrls"),
            ("empty evidenceUrls", {**base, "evidenceUrls": []}, "evidenceUrls"),
            ("non-converted formatOrigin", {**base, "formatOrigin": "unknown"}, "formatOrigin"),
            ("non-https url", {**base, "evidenceUrls": ["http://example.com/a.plugin"]}, "https://"),
            ("duplicate url", {**base, "evidenceUrls": ["https://example.com/a.plugin", "https://example.com/a.plugin"]}, "duplicate"),
            ("whitespace url", {**base, "evidenceUrls": ["https://example.com/a plugin"]}, "whitespace"),
            ("control char url", {**base, "evidenceUrls": ["https://example.com/a\x00plugin"]}, "control"),
            ("empty hostname url", {**base, "evidenceUrls": ["https://:443/a.plugin"]}, "valid https:// URL"),
            ("port overflow", {**base, "evidenceUrls": ["https://example.com:65536/a"]}, "valid https:// URL"),
            ("invalid port url", {**base, "evidenceUrls": ["https://example.com:abc/a.plugin"]}, "valid https:// URL"),
        ]
        for label, payload, want in cases:
            with self.subTest(label=label):
                with self.assertRaisesRegex(ValueError, want):
                    bpl._validate_entry("bad", payload)

    def test_real_catalog_ledger_matches_generated_file(self) -> None:
        ledger_path = ROOT / "catalog" / "provenance-ledger.json"
        sources_path = ROOT / "catalog" / "sources.json"
        provenance_path = ROOT / "catalog" / "provenance.json"
        dist_dir = ROOT / "catalog" / "dist"
        self.assertTrue(ledger_path.exists(), "catalog/provenance-ledger.json must exist")
        on_disk = json.loads(ledger_path.read_text(encoding="utf-8"))
        sources_doc = json.loads(sources_path.read_text(encoding="utf-8"))
        expected_statuses = {"verified-author", "unknown", "converted-hold", "aggregate"}

        # Verify internal invariants on the pinned baseline ledger.
        self.assertEqual(on_disk["schemaVersion"], 1)
        self.assertTrue(isinstance(on_disk["baselineCommit"], str) and on_disk["baselineCommit"].strip())
        self.assertEqual(len(on_disk["modules"]), on_disk["totalModules"])
        self.assertEqual(set(on_disk["provenanceCounts"].keys()), expected_statuses)
        self.assertEqual(
            sum(v["modules"] for v in on_disk["provenanceCounts"].values()),
            on_disk["totalModules"],
        )
        self.assertEqual(
            sum(v["sources"] for v in on_disk["provenanceCounts"].values()),
            on_disk["totalSources"],
        )

        # Verify converted-hold floor on provenance.json overrides (resilient if upstream drops a module).
        prov_doc = json.loads(provenance_path.read_text(encoding="utf-8"))
        held_overrides = [
            (mid, entry)
            for mid, entry in prov_doc["moduleOverrides"].items()
            if entry["provenanceStatus"] == "converted-hold"
        ]
        self.assertGreaterEqual(len(held_overrides), 33)
        for mid, entry in held_overrides:
            self.assertEqual(entry["formatOrigin"], "converted", mid)
            self.assertTrue(entry.get("evidenceUrls"), f"{mid} missing evidenceUrls")

        # Always rebuild against live sources/provenance/dist to verify schema & internal invariants.
        rebuilt = bpl.build_ledger(
            sources_path,
            provenance_path,
            dist_dir,
            on_disk["baselineCommit"],
        )
        self.assertEqual(rebuilt["totalSources"], len(sources_doc["sources"]))
        self.assertEqual(len(rebuilt["modules"]), rebuilt["totalModules"])
        self.assertEqual(set(rebuilt["provenanceCounts"].keys()), expected_statuses)
        self.assertEqual(
            sum(v["sources"] for v in rebuilt["provenanceCounts"].values()),
            rebuilt["totalSources"],
        )
        self.assertEqual(
            sum(v["modules"] for v in rebuilt["provenanceCounts"].values()),
            rebuilt["totalModules"],
        )
        exported = bpl.export_converted_hold(rebuilt)
        self.assertEqual(rebuilt["convertedHoldCount"], exported["convertedHoldCount"])
        for item in exported["items"]:
            self.assertTrue(item["evidenceUrls"], f"{item['moduleId']} missing evidenceUrls")

        # provenance-ledger.json is a pinned baseline snapshot (baselineCommit), while
        # sources.json + provenance.json advance when new sources are added before catalog-sync.yml.
        if len(sources_doc["sources"]) == on_disk["totalSources"]:
            self.assertEqual(on_disk, rebuilt)


if __name__ == "__main__":
    unittest.main()
