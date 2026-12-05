"""Opt-in, one-auction public aggregate capture; replay is entirely offline."""

import argparse
import asyncio
import json
from pathlib import Path
import sys
import time

import probe_sources as probe
from capture_telegram import MAX_BUNDLE_BYTES, bundle_digest, encoded, load_bundle, utc_now

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
from lochin_tg_ingest.adapter import Adapter, AdapterError, closed, decimal_id, integer
from lochin_tg_ingest.auctions import AuctionAdapter


def replay(bundle, adapter=None):
    adapter = adapter or AuctionAdapter()
    closed(bundle, "schema_version dataset privacy_policy client_layer schema_selection_sha256 records_sha256 records")
    if type(bundle["schema_version"]) is not int or bundle["schema_version"] != 1 or bundle["dataset"] not in ("synthetic-telegram-auction-v1", "recorded-sanitized-telegram-auction-v1") or bundle["privacy_policy"] != "auction-aggregates-v1" or bundle["schema_selection_sha256"] != adapter.adapter.pin["selection_sha256"]:
        raise AdapterError()
    integer(bundle["client_layer"], 1)
    records = bundle["records"]
    if not isinstance(records, list) or len(records) != 1 or bundle["records_sha256"] != bundle_digest(records):
        raise AdapterError()
    record = records[0]
    closed(record, "method observed_at elapsed_ms wire observation")
    if record["method"] != "payments.getStarGiftAuctionState" or type(record["elapsed_ms"]) not in (int, float) or not 0 <= record["elapsed_ms"] <= 60000:
        raise AdapterError()
    value = adapter.normalize(record["wire"], record["observed_at"])
    if bundle_digest([record["observation"]]) != bundle_digest([value]):
        raise AdapterError()
    return value


class Capture:
    def __init__(self, gift_id=None, version=0):
        self.adapter = AuctionAdapter()
        self.gift_id = None if gift_id is None else decimal_id(gift_id)
        self.version = integer(version)
        self.bundle = None

    async def __call__(self, client, catalog):
        from telethon import functions, types
        from telethon.tl.alltlobjects import LAYER

        self.bundle = None
        # Validate the complete existing public catalog boundary before selecting a candidate.
        Adapter().sanitize_catalog(catalog)
        candidate = next((gift for gift in catalog.gifts if gift.auction is True and (self.gift_id is None or str(gift.id) == self.gift_id)), None)
        if candidate is None:
            return {"status": "unavailable", "error_code": "no_observed_auction", "auction_request_count": 0}
        gift_id = decimal_id(str(candidate.id))
        started = time.perf_counter()
        request = functions.payments.GetStarGiftAuctionStateRequest(
            auction=types.InputStarGiftAuction(gift_id=candidate.id), version=self.version)
        self.adapter.adapter.expect(request.auction, "inputStarGiftAuction")
        method = self.adapter.adapter.pin["symbols"]["method:payments.getStarGiftAuctionState"]
        if f"{integer(request.CONSTRUCTOR_ID, 0, (1 << 32) - 1):08x}" != method["id"]:
            raise AdapterError()
        response = await asyncio.wait_for(client(request), 30)
        elapsed = round((time.perf_counter() - started) * 1000, 2)
        wire = self.adapter.sanitize(response, gift_id, self.version)
        record = {"method": "payments.getStarGiftAuctionState", "observed_at": utc_now(), "elapsed_ms": elapsed, "wire": wire}
        record["observation"] = self.adapter.normalize(wire, record["observed_at"])
        bundle = {"schema_version": 1, "dataset": "recorded-sanitized-telegram-auction-v1", "privacy_policy": "auction-aggregates-v1",
                  "client_layer": LAYER, "schema_selection_sha256": self.adapter.adapter.pin["selection_sha256"],
                  "records_sha256": bundle_digest([record]), "records": [record]}
        replay(bundle, self.adapter)
        self.bundle = bundle
        return {"status": "connected", "auction_request_count": 1, "captured_auctions": 1}


async def collect(config, capture):
    async def filtered(client, catalog):
        try:
            return await capture(client, catalog)
        except (AdapterError, ValueError, TypeError, KeyError, AttributeError):
            return {"status": "unavailable", "error_code": "unsupported_or_invalid_observation", "raw_payload_retained": False}
    return await probe.probe_telegram(config, after_catalog=filtered), capture.bundle


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--credentials", type=Path, default=probe.default_credentials())
    parser.add_argument("--output", type=Path)
    parser.add_argument("--gift-id", help="Must occur in the current catalog with the auction flag")
    parser.add_argument("--version", type=int, default=0, help="0 for full state; a known version for a conditional read")
    parser.add_argument("--replay", type=Path)
    args = parser.parse_args(argv)
    try:
        if args.replay:
            value = replay(load_bundle(args.replay))
            result = {"status": "replayed", "observation_count": 1, "state": value["state"]}
        else:
            if args.output is None or args.output.exists() or args.output.resolve() == args.credentials.resolve():
                parser.error("Choose a new --output file for the sanitized bundle")
            if args.version and args.gift_id is None:
                parser.error("A conditional --version requires an explicit --gift-id")
            capture = Capture(args.gift_id, args.version)
            result, bundle = asyncio.run(collect(probe.load_credentials(args.credentials), capture))
            if bundle is not None and result["status"] == "connected":
                data = encoded(bundle)
                if len(data) > MAX_BUNDLE_BYTES:
                    raise AdapterError()
                args.output.parent.mkdir(parents=True, exist_ok=True)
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
