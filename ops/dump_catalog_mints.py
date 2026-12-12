#!/usr/bin/env python3
"""Dump live catalog + gift-detail observations as a replay bundle.

Fetches the gift catalog once, then getUniqueStarGift details for the
first N slugs of a dumped resale-pages file, through the sealed
broker session (1 rps spacing, fail-closed sanitization, no raw TL
retained). Writes a recorded-sanitized-telegram-v1 bundle consumable
by `projector-runner -replay` (catalog -> collection_added events,
details -> item.minted events). Ingest mints BEFORE resale listings
so projected listings apply instead of skipping as unknown-item.

Prints counts only. Refuses to overwrite the output file.
"""
import argparse
import asyncio
import datetime as dt
import hashlib
import json
import os
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services" / "tg-ingest"))

from telethon.sync import TelegramClient
from telethon.sessions import StringSession

from lochin_tg_ingest.adapter import Adapter, AdapterError
from lochin_tg_ingest.session_store import EncryptedSessionFile, SessionStore


def utc_now():
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def bundle_digest(records):
    return hashlib.sha256(json.dumps(
        records, sort_keys=True, separators=(",", ":"), ensure_ascii=False
    ).encode()).hexdigest()


async def main_async(args):
    token = os.environ.get("LOCHIN_CUSTODY_TOKEN", "")
    api_id = os.environ.get("LOCHIN_TELEGRAM_API_ID", "")
    api_hash = os.environ.get("LOCHIN_TELEGRAM_API_HASH", "")
    if len(token) < 32 or not api_id.isdigit() or not api_hash:
        print("ERROR: custody token / Telegram API credentials not set")
        return 2
    pages = json.loads(Path(args.pages_file).read_text(encoding="utf-8"))
    slugs = []
    seen = set()
    for row in pages:
        slug = row["slug"]
        if slug not in seen:
            seen.add(slug)
            slugs.append(slug)
    slugs = slugs[args.offset : args.offset + args.max_items]
    if not slugs:
        print("ERROR: no slugs in pages file")
        return 2

    store = SessionStore(args.broker_url, args.subject_id, token=token)
    session_string = EncryptedSessionFile(store, args.envelope_path).load()
    client = TelegramClient(StringSession(session_string), int(api_id), api_hash,
                            request_retries=0, flood_sleep_threshold=0,
                            receive_updates=False)
    adapter = Adapter()
    from telethon import functions

    await client.connect()
    records = []
    errors = {}
    try:
        started = time.perf_counter()
        catalog = await asyncio.wait_for(
            client(functions.payments.GetStarGiftsRequest(hash=0)), 30)
        elapsed = round((time.perf_counter() - started) * 1000, 2)
        wire = adapter.sanitize_catalog(catalog)
        observed = utc_now()
        records.append({
            "method": "payments.getStarGifts",
            "observed_at": observed,
            "elapsed_ms": elapsed,
            "wire": wire,
            "observation": adapter.normalize_catalog(wire, observed),
        })
        collections = len(records[0]["observation"]["collections"])
        minted = 0
        for slug in slugs:
            await asyncio.sleep(1.0)
            try:
                started = time.perf_counter()
                detail = await asyncio.wait_for(
                    client(functions.payments.GetUniqueStarGiftRequest(slug=slug)), 30)
                elapsed = round((time.perf_counter() - started) * 1000, 2)
                adapter.expect(detail, "payments.uniqueStarGift")
                wire = adapter.sanitize_gift(detail.gift)
            except AdapterError:
                errors["sanitization"] = errors.get("sanitization", 0) + 1
                continue
            except Exception as exc:  # flood waits surface by type name only
                kind = type(exc).__name__
                if "Flood" in kind:
                    errors["flood_wait"] = errors.get("flood_wait", 0) + 1
                    break
                errors[kind] = errors.get(kind, 0) + 1
                continue
            observed = utc_now()
            records.append({
                "method": "payments.getUniqueStarGift",
                "observed_at": observed,
                "elapsed_ms": elapsed,
                "wire": wire,
                "observation": adapter.normalize_gift(wire, observed),
            })
            minted += 1
    finally:
        await client.disconnect()

    from telethon.tl.alltlobjects import LAYER
    bundle = {
        "schema_version": 1,
        "dataset": "recorded-sanitized-telegram-v1",
        "privacy_policy": "gift-public-facts-v1",
        "client_layer": LAYER,
        "schema_selection_sha256": adapter.pin["selection_sha256"],
        "records_sha256": bundle_digest(records),
        "records": records,
    }
    out = Path(args.output)
    if out.exists():
        print("ERROR: output exists (refusing to overwrite)")
        return 2
    out.write_text(json.dumps(bundle, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(json.dumps({
        "collections": collections,
        "mint_details": minted,
        "errors_by_kind": errors,
        "output": str(out),
    }))
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--gift-id", default=None, help="accepted for symmetry; catalog is global")
    parser.add_argument("--subject-id", required=True)
    parser.add_argument("--envelope-path", default="/home/ubuntu/lochin-secrets/session-envelope.json")
    parser.add_argument("--broker-url", default="http://127.0.0.1:8091")
    parser.add_argument("--pages-file", required=True)
    parser.add_argument("--max-items", type=int, default=20)
    parser.add_argument("--offset", type=int, default=0)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    if args.max_items < 1 or args.max_items > 500:
        parser.error("--max-items must be between 1 and 500")
    if args.offset < 0:
        parser.error("--offset must be >= 0")
    return asyncio.run(main_async(args))


if __name__ == "__main__":
    raise SystemExit(main())
