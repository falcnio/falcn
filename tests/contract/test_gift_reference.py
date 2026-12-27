"""Gift reference export binds observed addresses and preserves public provenance offline."""

import copy
import hashlib
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "ops"))
from capture_telegram import Adapter, AdapterError, MAX_BUNDLE_BYTES, bundle_digest, load_bundle_bytes
import export_gift_reference as exporter
from test_telegram_adapter import synthetic_bundle


class GiftReferenceTests(unittest.TestCase):
    def write_bundle(self, path, bundle):
        path.write_text(json.dumps(bundle, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

    def refresh(self, bundle):
        adapter = Adapter()
        for record in bundle["records"][1:3]:
            record["observation"] = adapter.normalize_gift(record["wire"], record["observed_at"])
        bundle["records_sha256"] = bundle_digest(bundle["records"])

    def test_exact_observed_reference_has_whole_file_and_validated_record_provenance(self):
        bundle = synthetic_bundle()
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source.json"
            self.write_bundle(source, bundle)
            reference = exporter.export_reference(source, "FixtureBloom-1")
            self.assertEqual(reference["source_bundle_sha256"], hashlib.sha256(source.read_bytes()).hexdigest())
            self.assertEqual(reference["source_records_sha256"], bundle["records_sha256"])
            self.assertEqual(reference["schema_selection_sha256"], bundle["schema_selection_sha256"])
            self.assertEqual(reference["dataset"], "synthetic-telegram-gift-reference-v1")
            self.assertEqual(reference["observed_at"], bundle["records"][2]["observed_at"])
            self.assertEqual(reference["title"], bundle["records"][2]["wire"]["title"])
            self.assertEqual(reference["nft_address"], "0:" + "a" * 64)
            self.assertEqual(reference["slug"], "FixtureBloom-1")
            self.assertEqual(reference["num"], 1)
            self.assertEqual(reference["gift_id"], "5000000000000000001")
            self.assertIsInstance(reference["gift_id"], str)

    def test_missing_nft_stays_null_and_slug_case_is_not_guessed(self):
        bundle = synthetic_bundle()
        for record in bundle["records"][1:3]:
            record["wire"]["gift_address"] = None
            record["wire"]["custody"] = "in_telegram"
        self.refresh(bundle)
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source.json"
            self.write_bundle(source, bundle)
            self.assertIsNone(exporter.export_reference(source, "FixtureBloom-1")["nft_address"])
            for slug in ("fixturebloom-1", "Fixturebloom-1", "FixtureBloom-2", "FixtureBloom-01", "FixtureBloom"):
                with self.subTest(slug=slug), self.assertRaises(AdapterError):
                    exporter.export_reference(source, slug)

    def test_source_is_read_once_so_aba_changes_cannot_split_provenance_from_facts(self):
        original = synthetic_bundle()
        alternate = copy.deepcopy(original)
        for record in alternate["records"][1:3]:
            record["wire"]["title"] = "Different public title"
            record["wire"]["gift_address"] = "0:" + "b" * 64
        self.refresh(alternate)
        original_data = json.dumps(original).encode("utf-8")
        alternate_data = json.dumps(alternate).encode("utf-8")
        # Reopening the source would see A, then B, then A, defeating a reread
        # equality check while allowing B facts to acquire A's provenance hash.
        source = Path("mock-aba-source.json")
        alternating = iter((original_data, alternate_data, original_data))
        source_reads = []
        real_open = Path.open

        def changing_source(path, *args, **kwargs):
            if path == source:
                source_reads.append(path)
                return io.BytesIO(next(alternating))
            return real_open(path, *args, **kwargs)

        with patch.object(Path, "open", new=changing_source), \
                patch.object(exporter, "load_bundle_bytes", wraps=load_bundle_bytes) as parse:
            reference = exporter.export_reference(source, "FixtureBloom-1")
        self.assertEqual(source_reads, [source])
        parse.assert_called_once()
        self.assertIs(parse.call_args.args[0], original_data)
        self.assertEqual(reference["source_bundle_sha256"], hashlib.sha256(original_data).hexdigest())
        self.assertEqual(reference["source_records_sha256"], original["records_sha256"])
        self.assertEqual(reference["title"], original["records"][2]["wire"]["title"])
        self.assertEqual(reference["nft_address"], "0:" + "a" * 64)

    def test_shared_byte_parser_retains_duplicate_and_byte_budget_checks(self):
        for invalid in (b'{"records":[],"records":[]}', b" " * (MAX_BUNDLE_BYTES + 1), b"\xff"):
            with self.subTest(prefix=invalid[:30]), self.assertRaises(AdapterError):
                load_bundle_bytes(invalid)

    def test_resale_detail_address_mismatch_is_rejected_even_with_valid_replay_digest(self):
        for new_address in (None, "0:" + "b" * 64):
            bundle = synthetic_bundle()
            bundle["records"][2]["wire"]["gift_address"] = new_address
            if new_address is None:
                bundle["records"][2]["wire"]["custody"] = "in_telegram"
            self.refresh(bundle)
            with tempfile.TemporaryDirectory() as directory:
                source = Path(directory) / "source.json"
                self.write_bundle(source, bundle)
                with self.subTest(address=new_address), self.assertRaises(AdapterError):
                    exporter.export_reference(source, "FixtureBloom-1")

    def test_tampered_identity_private_fields_and_record_digests_are_rejected(self):
        original = synthetic_bundle()
        for mutation in ("id", "slug", "private", "digest"):
            bundle = copy.deepcopy(original)
            if mutation == "id":
                bundle["records"][2]["wire"]["id"] = "7000000000000000002"
            elif mutation == "slug":
                bundle["records"][2]["wire"].update(slug="FixtureBloom-2", num=2)
            elif mutation == "private":
                bundle["records"][2]["wire"]["owner_id"] = "PRIVATE_SECRET_OWNER"
            else:
                bundle["records_sha256"] = "0" * 64
            if mutation in ("id", "slug"):
                self.refresh(bundle)
            with tempfile.TemporaryDirectory() as directory:
                source = Path(directory) / "source.json"
                self.write_bundle(source, bundle)
                with self.subTest(mutation=mutation), self.assertRaises(AdapterError):
                    exporter.export_reference(source, "FixtureBloom-1")

    def test_export_has_only_public_reference_fields_and_refuses_existing_output(self):
        with tempfile.TemporaryDirectory() as directory:
            source, output = Path(directory) / "source.json", Path(directory) / "reference.json"
            self.write_bundle(source, synthetic_bundle())
            reference = exporter.write_reference(source, "FixtureBloom-1", output)
            self.assertEqual(json.loads(output.read_text(encoding="utf-8")), reference)
            self.assertEqual(set(reference), {"schema_version", "dataset", "source_bundle_sha256", "source_records_sha256",
                                             "schema_selection_sha256", "client_layer", "observed_at", "gift_id", "title",
                                             "slug", "num", "nft_address"})
            for private in ("PRIVATE_SECRET", "owner", "recipient", "sender", "message", "880000", "file_reference"):
                self.assertNotIn(private, output.read_text(encoding="utf-8"))
            first = output.read_bytes()
            with self.assertRaises(AdapterError):
                exporter.write_reference(source, "FixtureBloom-1", output)
            self.assertEqual(output.read_bytes(), first)
            with self.assertRaises(AdapterError):
                exporter.write_reference(source, "FixtureBloom-1", source)

    def test_invalid_input_summary_never_exposes_paths_or_parser_details(self):
        with tempfile.TemporaryDirectory() as directory:
            source, output = Path(directory) / "PRIVATE_SECRET_source.json", Path(directory) / "reference.json"
            source.write_text('{"PRIVATE_SECRET_DUPLICATE":1,"PRIVATE_SECRET_DUPLICATE":2}', encoding="utf-8")
            terminal = io.StringIO()
            with patch("sys.stdout", terminal):
                code = exporter.main(["--source", str(source), "--slug", "FixtureBloom-1", "--output", str(output)])
            self.assertEqual(code, 2)
            result = json.loads(terminal.getvalue())
            self.assertEqual(result["status"], "unavailable")
            self.assertEqual(result["source_calls"], 0)
            self.assertFalse(output.exists())
            self.assertNotIn("PRIVATE_SECRET", terminal.getvalue())
            source.write_bytes(b" " * (MAX_BUNDLE_BYTES + 1))
            with self.assertRaises(AdapterError):
                exporter.export_reference(source, "FixtureBloom-1")

    def test_recorded_references_preserve_observed_address_or_unavailability(self):
        for path in sorted((ROOT / "tests/recorded/telegram").glob("*.json")):
            bundle = json.loads(path.read_text(encoding="utf-8"))
            detail = bundle["records"][2]["observation"]
            with self.subTest(path=path.name):
                reference = exporter.export_reference(path, detail["slug"])
                self.assertEqual(reference["dataset"], "recorded-telegram-gift-reference-v1")
                self.assertEqual(reference["nft_address"], detail["nft_address"])
                self.assertEqual(reference["slug"], detail["slug"])


if __name__ == "__main__":
    unittest.main()
