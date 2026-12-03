"""Capture an allow-listed catalog and one resale/detail sample for offline replay."""

import argparse
import asyncio
import datetime as dt
import hashlib
import json
from pathlib import Path
import sys
import time

import probe_sources as probe

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
from lochin_tg_ingest.adapter import Adapter, AdapterError, decimal_id, integer

MAX_BUNDLE_BYTES = 1024 * 1024


def utc_now():
    return dt.datetime.now(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


def encoded(value):
    return (json.dumps(value, indent=2, ensure_ascii=False) + "\n").encode("utf-8")


def bundle_digest(records):
    return hashlib.sha256(json.dumps(records, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()).hexdigest()


def load_bundle(path):
    def unique(pairs):
        value = {}
        for key, item in pairs:
            if key in value:
                raise AdapterError()
            value[key] = item
        return value
    with Path(path).open("rb") as stream:
        data = stream.read(MAX_BUNDLE_BYTES + 1)
    if len(data) > MAX_BUNDLE_BYTES:
        raise AdapterError()
    try:
        return json.loads(data, object_pairs_hook=unique)
    except (ValueError, UnicodeError, RecursionError):
        raise AdapterError() from None


def replay(bundle, adapter):
    if not isinstance(bundle, dict) or set(bundle) != {"schema_version", "dataset", "privacy_policy", "client_layer", "schema_selection_sha256", "records_sha256", "records"} or type(bundle["schema_version"]) is not int or bundle["schema_version"] != 1 or not isinstance(bundle["dataset"], str) or bundle["dataset"] not in {"recorded-sanitized-telegram-v1", "synthetic-telegram-wire-v1"} or bundle["privacy_policy"] != "gift-public-facts-v1" or bundle["schema_selection_sha256"] != adapter.pin["selection_sha256"]:
        raise AdapterError()
    integer(bundle["client_layer"], 1)
    records = bundle["records"]
    if not isinstance(records, list) or len(records) != 3 or bundle["records_sha256"] != bundle_digest(records):
        raise AdapterError()
    observations = []
    expected_methods = ["payments.getStarGifts", "payments.getResaleStarGifts", "payments.getUniqueStarGift"]
    catalog_ids, resale_identity = None, None
    for index, record in enumerate(records):
        if not isinstance(record, dict) or set(record) != {"method", "observed_at", "elapsed_ms", "wire", "observation"} or record["method"] != expected_methods[index] or type(record["elapsed_ms"]) not in (int, float) or not 0 <= record["elapsed_ms"] <= 60000:
            raise AdapterError()
        wire = record["wire"]
        if index == 0:
            value = adapter.normalize_catalog(wire, record["observed_at"])
            catalog_ids = {row["gift_id"] for row in value["collections"]}
        else:
            value = adapter.normalize_gift(wire, record["observed_at"])
            if value["gift_id"] not in catalog_ids:
                raise AdapterError()
            if index == 1:
                resale_identity = (wire["id"], value["gift_id"], value["slug"], value["num"])
            elif (wire["id"], value["gift_id"], value["slug"], value["num"]) != resale_identity:
                raise AdapterError()
        if record["observation"] != value:
            raise AdapterError()
        observations.append(value)
    return observations


class Capture:
    def __init__(self, adapter):
        self.adapter = adapter
        self.bundle = None

    async def __call__(self, client, catalog):
        from telethon import functions
        from telethon.tl.alltlobjects import LAYER

        records = [{"method": "payments.getStarGifts", "observed_at": utc_now(), "elapsed_ms": 0,
                    "wire": self.adapter.sanitize_catalog(catalog)}]
        # One observed collection with resale stock; no slug guessing or enumeration.
        candidate = next((gift for gift in catalog.gifts if type(getattr(gift, "availability_resale", None)) is int and gift.availability_resale > 0), None)
        if candidate is None:
            raise AdapterError()
        started = time.perf_counter()
        resale = await asyncio.wait_for(client(functions.payments.GetResaleStarGiftsRequest(
            gift_id=candidate.id, offset="", limit=1, attributes_hash=0)), 30)
        elapsed = round((time.perf_counter() - started) * 1000, 2)
        self.adapter.expect(resale, "payments.resaleStarGifts")
        if not isinstance(resale.gifts, list) or len(resale.gifts) != 1:
            raise AdapterError()
        gift = self.adapter.sanitize_gift(resale.gifts[0])
        if gift["gift_id"] != decimal_id(str(candidate.id)):
            raise AdapterError()
        records.append({"method": "payments.getResaleStarGifts", "observed_at": utc_now(), "elapsed_ms": elapsed, "wire": gift})
        started = time.perf_counter()
        detail = await asyncio.wait_for(client(functions.payments.GetUniqueStarGiftRequest(slug=gift["slug"])), 30)
        elapsed = round((time.perf_counter() - started) * 1000, 2)
        self.adapter.expect(detail, "payments.uniqueStarGift")
        records.append({"method": "payments.getUniqueStarGift", "observed_at": utc_now(), "elapsed_ms": elapsed,
                        "wire": self.adapter.sanitize_gift(detail.gift)})
        for record in records:
            normalize = self.adapter.normalize_catalog if record["wire"]["kind"] == "catalog" else self.adapter.normalize_gift
            record["observation"] = normalize(record["wire"], record["observed_at"])
        bundle = {"schema_version": 1, "dataset": "recorded-sanitized-telegram-v1", "privacy_policy": "gift-public-facts-v1",
                  "client_layer": LAYER, "schema_selection_sha256": self.adapter.pin["selection_sha256"],
                  "records_sha256": bundle_digest(records), "records": records}
        replay(bundle, self.adapter)
        self.bundle = bundle
        return {"status": "connected", "captured_methods": 3, "sampled_gifts": 1}


async def collect(config, adapter):
    capture = Capture(adapter)
    async def filtered_capture(client, catalog):
        try:
            return await capture(client, catalog)
        except (AdapterError, ValueError, TypeError, KeyError, AttributeError):
            return {"status": "unavailable", "error_code": "unsupported_or_invalid_observation", "raw_payload_retained": False}
    result = await probe.probe_telegram(config, after_catalog=filtered_capture)
    # The first method's actual timing is measured by the shared login/probe helper.
    if capture.bundle is not None:
        capture.bundle["records"][0]["elapsed_ms"] = result["elapsed_ms"]
        capture.bundle["records_sha256"] = bundle_digest(capture.bundle["records"])
    return result, capture.bundle


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--credentials", type=Path, default=probe.default_credentials())
    parser.add_argument("--output", type=Path, help="New sanitized bundle; never a raw TL dump")
    parser.add_argument("--replay", type=Path, help="Offline replay instead of login")
    args = parser.parse_args()
    try:
        adapter = Adapter()
        if args.replay:
            values = replay(load_bundle(args.replay), adapter)
            result = {"status": "replayed", "observation_count": len(values)}
        else:
            if args.output is None or args.output.exists() or args.output.resolve() == args.credentials.resolve():
                parser.error("Choose a new --output file for the sanitized bundle")
            result, bundle = asyncio.run(collect(probe.load_credentials(args.credentials), adapter))
            if bundle is not None and result["status"] == "connected":
                data = encoded(bundle)
                if len(data) > MAX_BUNDLE_BYTES:
                    raise AdapterError()
                args.output.parent.mkdir(parents=True, exist_ok=True)
                # Exclusive creation prevents overwriting credentials or prior evidence.
                with args.output.open("xb") as stream:
                    stream.write(data)
                result["bundle_written"] = True
    except (AdapterError, probe.ProbeError, OSError, ValueError, TypeError, KeyError, ImportError):
        result = {"status": "unavailable", "error_code": "invalid_or_unsupported_capture", "raw_payload_retained": False}
    except (KeyboardInterrupt, EOFError):
        result = {"status": "cancelled", "raw_payload_retained": False}
    print(json.dumps(result, indent=2))
    return 0 if result["status"] in ("connected", "replayed") else 2


if __name__ == "__main__":
    sys.exit(main())
