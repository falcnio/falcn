"""Offline-only validation of synthetic Fragment purchase bundles."""

import argparse
import json
from pathlib import Path
import sys

from capture_telegram import bundle_digest, load_bundle

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
from lochin_tg_ingest.adapter import AdapterError, closed, integer
from lochin_tg_ingest.collectibles import CollectibleAdapter


def replay(bundle, adapter=None):
    adapter = adapter or CollectibleAdapter()
    closed(bundle, "schema_version dataset privacy_policy client_layer schema_selection_sha256 fiat_registry_sha256 records_sha256 records")
    if type(bundle["schema_version"]) is not int or bundle["schema_version"] != 1 or bundle["dataset"] != "synthetic-telegram-collectible-v1" or bundle["privacy_policy"] != "collectible-purchases-v1" or bundle["schema_selection_sha256"] != adapter.adapter.pin["selection_sha256"] or bundle["fiat_registry_sha256"] != adapter.values.registry_hash:
        raise AdapterError()
    integer(bundle["client_layer"], 1)
    records = bundle["records"]
    if not isinstance(records, list) or len(records) != 1 or bundle["records_sha256"] != bundle_digest(records):
        raise AdapterError()
    record = records[0]
    closed(record, "method observed_at elapsed_ms wire observation")
    if record["method"] != "fragment.getCollectibleInfo" or type(record["elapsed_ms"]) not in (int, float) or not 0 <= record["elapsed_ms"] <= 60000:
        raise AdapterError()
    value = adapter.normalize(record["wire"], record["observed_at"])
    # Canonical digests preserve JSON type distinctions (True != integer 1).
    if bundle_digest([value]) != bundle_digest([record["observation"]]):
        raise AdapterError()
    return value


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--replay", type=Path, required=True)
    args = parser.parse_args(argv)
    try:
        replay(load_bundle(args.replay))
        result = {"status": "replayed", "observation_count": 1, "source_requests": 0}
    except (AdapterError, OSError, ValueError, TypeError, KeyError, RecursionError):
        result = {"status": "unavailable", "error_code": "invalid_or_unsupported_replay", "raw_payload_retained": False}
    print(json.dumps(result, indent=2))
    return 0 if result["status"] == "replayed" else 2


if __name__ == "__main__":
    sys.exit(main())
