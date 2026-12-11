"""Pinned Fragment catalog integrity contracts (offline)."""

import importlib.util
import json
from pathlib import Path
import shutil
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("verify_fragment_catalog", ROOT / "ops/verify_fragment_catalog.py")
catalog = importlib.util.module_from_spec(spec)
spec.loader.exec_module(catalog)


class FragmentCatalogContracts(unittest.TestCase):
    def test_pinned_files_hashes_and_collection_addresses_verify_offline(self):
        result = catalog.verify()
        self.assertEqual((result["file_count"], result["contract_count"], result["code_hash_count"]), (2, 4, 4))
        self.assertIs(result["deployment_verified"], False)

    def test_tampered_or_missing_reference_files_are_rejected(self):
        for name in ["pin.json", *catalog.FILES]:
            with tempfile.TemporaryDirectory() as folder:
                target = Path(folder)
                for source in ["pin.json", *catalog.FILES]:
                    shutil.copyfile(catalog.ROOT / source, target / source)
                (target / name).write_bytes((target / name).read_bytes() + b"\nPRIVATE_SECRET")
                with self.subTest(name=name), self.assertRaises((catalog.ReferenceError, ValueError)):
                    catalog.verify(target)
                (target / name).unlink()
                with self.assertRaises(OSError):
                    catalog.verify(target)

    def test_pin_rejects_claims_and_wrong_hashes(self):
        with tempfile.TemporaryDirectory() as folder:
            target = Path(folder)
            for name in ["pin.json", *catalog.FILES]:
                shutil.copyfile(catalog.ROOT / name, target / name)
            original = (target / "pin.json").read_text()
            pin = json.loads(original)
            pin["deployment_verified"] = True
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(catalog.ReferenceError):
                catalog.verify(target)
            pin = json.loads(original)
            pin["contracts"][1]["code_hashes"] = ["0" * 64]
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(catalog.ReferenceError):
                catalog.verify(target)


if __name__ == "__main__":
    unittest.main()
