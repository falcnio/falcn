#!/usr/bin/env python3
"""Dump live Telegram resale pages as Go scheduler replay JSON.

Fetches bounded resale pages for one collection through the sealed
broker session (ResalePageSource: sanitize-first, 1 rps pacing,
fail-closed) and writes a bare JSON array of normalized listings in
the exact shape services/scheduler/telegram_replay.go strict-decodes.
Feed it to the Go scheduler with -mode replay -fixture <file>
-db-sink for ingestion into the durable event log.

The output file must not already exist (refuses to overwrite).
Prints counts only; listings are written to the output file, never
to stdout. Session material transits process memory only.
"""
import argparse
import asyncio
import json
import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services" / "tg-ingest"))


async def collect_pages(source, gift_id, max_pages, page_size):
    """Collect listings page-by-page; first-seen wins on duplicates."""
    listings = []
    seen = set()
    duplicates = 0
    offset = ""
    pages = 0
    while pages < max_pages:
        page = await source.resale_page(gift_id, offset, limit=page_size)
        pages += 1
        for listing in page["listings"]:
            key = listing["slug"] + "\x00" + listing["market"]
            if key in seen:
                duplicates += 1
                continue
            seen.add(key)
            listings.append(listing)
        if not page["has_more"]:
            break
        offset = page["next_offset"]
    return listings, {"pages": pages, "duplicates_skipped": duplicates}


async def run(args):
    from lochin_tg_ingest.resale_adapter import BrokerSessionProvider, ResalePageSource

    api_id = os.environ.get("LOCHIN_TELEGRAM_API_ID", "")
    api_hash = os.environ.get("LOCHIN_TELEGRAM_API_HASH", "")
    if not api_id.isdigit() or not api_hash:
        print("ERROR: LOCHIN_TELEGRAM_API_ID / LOCHIN_TELEGRAM_API_HASH not set")
        return 2
    provider = BrokerSessionProvider(
        base_url=args.broker_url,
        subject_id=args.subject_id,
        envelope_path=Path(args.envelope_path),
        api_id=int(api_id),
        api_hash=api_hash,
    )
    source = ResalePageSource(session_provider=provider)
    await source.connect()
    try:
        listings, stats = await collect_pages(
            source, args.gift_id, args.max_pages, args.page_size)
    finally:
        await source.aclose()
    out = Path(args.output)
    text = json.dumps(listings) + "\n"
    out.write_text(text, encoding="utf-8")
    print(json.dumps({
        "gift_id": args.gift_id,
        "pages_fetched": stats["pages"],
        "listings": len(listings),
        "duplicates_skipped": stats["duplicates_skipped"],
        "output": str(out),
    }))
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--gift-id", required=True)
    parser.add_argument("--subject-id", required=True)
    parser.add_argument("--envelope-path", required=True)
    parser.add_argument("--broker-url", default="http://127.0.0.1:8091")
    parser.add_argument("--output", required=True)
    parser.add_argument("--max-pages", type=int, default=10)
    parser.add_argument("--page-size", type=int, default=100)
    args = parser.parse_args()
    if args.max_pages < 1 or args.max_pages > 100:
        parser.error("--max-pages must be between 1 and 100")
    if args.page_size < 1 or args.page_size > 200:
        parser.error("--page-size must be between 1 and 200")
    if Path(args.output).exists():
        print("ERROR: output file already exists (refusing to overwrite)")
        return 2
    return asyncio.run(run(args))


if __name__ == "__main__":
    raise SystemExit(main())
