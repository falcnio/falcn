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
from lochin_tg_ingest.values import ValueAdapter

MAX_BUNDLE_BYTES = 1024 * 1024


def utc_now():
    return dt.datetime.now(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


def encoded(value):
    return (json.dumps(value, indent=2, ensure_ascii=False) + "\n").encode("utf-8")


def bundle_digest(records):
    return hashlib.sha256(json.dumps(records, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()).hexdigest()


def load_bundle_bytes(data):
    def unique(pairs):
        value = {}
        for key, item in pairs:
            if key in value:
                raise AdapterError()
            value[key] = item
        return value
    if not isinstance(data, bytes) or len(data) > MAX_BUNDLE_BYTES:
        raise AdapterError()
    try:
        return json.loads(data, object_pairs_hook=unique)
    except (ValueError, UnicodeError, RecursionError):
        raise AdapterError() from None


def load_bundle(path):
    with Path(path).open("rb") as stream:
        data = stream.read(MAX_BUNDLE_BYTES + 1)
    return load_bundle_bytes(data)


def replay(bundle, adapter):
    if not isinstance(bundle, dict) or type(bundle.get("schema_version")) is not int or bundle["schema_version"] not in (1, 2):
        raise AdapterError()
    version = bundle["schema_version"]
    keys = {"schema_version", "dataset", "privacy_policy", "client_layer", "schema_selection_sha256", "records_sha256", "records"}
    values = ValueAdapter(adapter) if version == 2 else None
    if version == 2:
        keys.add("fiat_registry_sha256")
        if bundle.get("fiat_registry_sha256") != values.registry_hash:
            raise AdapterError()
    if set(bundle) != keys or bundle["dataset"] not in (f"recorded-sanitized-telegram-v{version}", f"synthetic-telegram-wire-v{version}") or bundle["privacy_policy"] != "gift-public-facts-v1" or bundle["schema_selection_sha256"] != adapter.pin["selection_sha256"]:
        raise AdapterError()
    integer(bundle["client_layer"], 1)
    records = bundle["records"]
    if not isinstance(records, list) or len(records) != (4 if version == 2 else 3) or bundle["records_sha256"] != bundle_digest(records):
        raise AdapterError()
    observations = []
    expected_methods = ["payments.getStarGifts", "payments.getResaleStarGifts", "payments.getUniqueStarGift"]
    if version == 2:
        expected_methods.append("payments.getUniqueStarGiftValueInfo")
    catalog_ids, resale_identity = None, None
    for index, record in enumerate(records):
        if not isinstance(record, dict) or set(record) != {"method", "observed_at", "elapsed_ms", "wire", "observation"} or record["method"] != expected_methods[index] or type(record["elapsed_ms"]) not in (int, float) or not 0 <= record["elapsed_ms"] <= 60000:
            raise AdapterError()
        wire = record["wire"]
        if index == 0:
            value = adapter.normalize_catalog(wire, record["observed_at"])
            catalog_ids = {row["gift_id"] for row in value["collections"]}
        elif index < 3:
            value = adapter.normalize_gift(wire, record["observed_at"])
            if value["gift_id"] not in catalog_ids:
                raise AdapterError()
            if index == 1:
                resale_identity = (wire["id"], value["gift_id"], value["slug"], value["num"])
            elif (wire["id"], value["gift_id"], value["slug"], value["num"]) != resale_identity:
                raise AdapterError()
        else:
            value = values.normalize(wire, record["observed_at"])
            if (value["gift_id"], value["slug"]) != (resale_identity[1], resale_identity[2]):
                raise AdapterError()
        stored = record["observation"]
        if stored != value:
            # Legacy recorded observations predate later fields
            # (custody/issued/total, availability_resale/resell_min_stars):
            # compare on the stored key set instead of rewriting evidence.
            def _strip_to_stored(s, v):
                if isinstance(s, dict) and isinstance(v, dict):
                    return {k: _strip_to_stored(s[k], item) for k, item in v.items() if k in s}
                if isinstance(s, list) and isinstance(v, list) and len(s) == len(v):
                    return [_strip_to_stored(a, b) for a, b in zip(s, v)]
                return v
            value = _strip_to_stored(stored, value)
        if stored != value:
            raise AdapterError()
        observations.append(value)
    return observations


class Capture:
    def __init__(self, adapter, include_value=False):
        self.adapter = adapter
        self.values = ValueAdapter(adapter) if include_value else None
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
        if self.values is not None:
            started = time.perf_counter()
            info = await asyncio.wait_for(client(functions.payments.GetUniqueStarGiftValueInfoRequest(slug=gift["slug"])), 30)
            elapsed = round((time.perf_counter() - started) * 1000, 2)
            records.append({"method": "payments.getUniqueStarGiftValueInfo", "observed_at": utc_now(), "elapsed_ms": elapsed,
                            "wire": self.values.sanitize(info, gift["gift_id"], gift["slug"])})
        for record in records:
            kind = record["wire"]["kind"]
            normalize = self.values.normalize if kind == "value_info" else self.adapter.normalize_catalog if kind == "catalog" else self.adapter.normalize_gift
            record["observation"] = normalize(record["wire"], record["observed_at"])
        version = 2 if self.values is not None else 1
        bundle = {"schema_version": version, "dataset": f"recorded-sanitized-telegram-v{version}", "privacy_policy": "gift-public-facts-v1",
                  "client_layer": LAYER, "schema_selection_sha256": self.adapter.pin["selection_sha256"],
                  "records_sha256": bundle_digest(records), "records": records}
        if self.values is not None:
            bundle["fiat_registry_sha256"] = self.values.registry_hash
        replay(bundle, self.adapter)
        self.bundle = bundle
        return {"status": "connected", "captured_methods": len(records), "sampled_gifts": 1}


async def collect(config, adapter, include_value=False):
    capture = Capture(adapter, include_value=include_value)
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
    parser.add_argument("--include-value", action="store_true", help="Add one value-info request with verified source fiat units")
    args = parser.parse_args()
    try:
        adapter = Adapter()
        if args.replay:
            values = replay(load_bundle(args.replay), adapter)
            result = {"status": "replayed", "observation_count": len(values)}
        else:
            if args.output is None or args.output.exists() or args.output.resolve() == args.credentials.resolve():
                parser.error("Choose a new --output file for the sanitized bundle")
            result, bundle = asyncio.run(collect(probe.load_credentials(args.credentials), adapter, include_value=args.include_value))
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
