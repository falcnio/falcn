"""Bounded on-chain share probe for Telegram gift NFT collections.

Counts indexed NFT items in one collection through TonAPI's paged
collection-items endpoint, retaining only per-page counts (never item
addresses, owners or metadata). The issued-supply denominator is NOT
fetched here: it comes from a Telegram observation recorded separately
(availability_issued on a unique-gift response), and the share is
computed at analysis time because both numbers move. First source
error stops the capture; reaching the page cap records a lower-bound
count with exhausted=false instead of a fabricated total.

Multi-collection extension (2026-12-12): a second, complementary
numerator source is supported -- one block-bound Toncenter v2
``get_collection_data`` read (no credentials) returns the collection's
``next_item_index``. That value is a sequential minted count only when
it is >= 0; the observed Telegram gift and Fragment (telemint)
collections return the -1 non-sequential sentinel, in which case this
tool reports the count as unavailable instead of inventing one.
``share_report`` combines any numerator with an explicitly supplied
issued denominator and fails closed on non-exhaustive counts,
missing denominators, or a counted total exceeding issued supply.
"""

import argparse
import datetime as dt
import http.client
import json
import re
import ssl
import sys
import time
from pathlib import Path

try:
    from ops import compare_ton_providers as provider
except ModuleNotFoundError:
    import compare_ton_providers as provider

ROOT = Path(__file__).resolve().parents[1]
ShareError = provider.ComparisonError
MAX_PAGE_SIZE = 1000
_RAW_ADDRESS = re.compile(r"^(-?(?:0|[1-9][0-9]{0,2})):([0-9a-f]{64})$")


def decode_page(data):
    # TonAPI v2 collection items use the nft_items key and return no
    # total (observed live 2026-12-11); exhaustion is the count.
    # provider.parse_json caps at 1 MiB, below one 1000-item page, so
    # this tool bounds bytes itself (MAX_PAGE_BYTES) and decodes here;
    # only the count leaves this function.
    try:
        value = json.loads(data.decode("utf-8"))
    except (ValueError, UnicodeError, RecursionError):
        raise ShareError() from None
    items = value.get("nft_items") if isinstance(value, dict) else None
    if not isinstance(items, list):
        raise ShareError()
    total = value.get("total")
    return {
        "count": len(items),
        "total": total if type(total) is int and total >= 0 else None,
    }


# A 1000-item page with previews/metadata exceeds the shared 1 MiB
# projection cap in compare_ton_providers, so this tool reads its own
# bounded pages and immediately reduces them to counts.
MAX_PAGE_BYTES = 16 * 1024 * 1024


def request_page(key, path):
    headers = {
        "Accept": "application/json",
        "User-Agent": "Lochin-Onchain-Share/1",
        "Authorization": "Bearer " + key,
    }
    context = ssl.create_default_context()
    context.minimum_version = ssl.TLSVersion.TLSv1_3
    connection = http.client.HTTPSConnection("tonapi.io", timeout=30, context=context)
    call = {"observed_at": None, "elapsed_ms": None, "http_status": None, "error": None, "value": None}
    started = time.perf_counter()
    try:
        connection.request("GET", path, headers=headers)
        response = connection.getresponse()
        call["http_status"] = response.status
        if response.status != 200:
            call["error"] = "RATE_LIMITED" if response.status == 429 else "HTTP_UNAVAILABLE"
            response.read(1024)
        else:
            data = response.read(MAX_PAGE_BYTES + 1)
            if len(data) > MAX_PAGE_BYTES:
                call["error"] = "DECODE_UNAVAILABLE"
            else:
                call["value"] = decode_page(data)
    except (OSError, http.client.HTTPException):
        call["error"] = "TRANSPORT_UNAVAILABLE"
    except (ShareError, ValueError, RecursionError):
        call["error"] = "DECODE_UNAVAILABLE"
    finally:
        call["observed_at"] = dt.datetime.now(dt.UTC).isoformat(timespec="microseconds").replace("+00:00", "Z")
        call["elapsed_ms"] = round((time.perf_counter() - started) * 1000, 2)
        connection.close()
    return call


def capture(key, collection, page_size=1000, max_pages=250, pace=0.25, sleep=time.sleep):
    if not _RAW_ADDRESS.fullmatch(collection) or not 1 <= page_size <= MAX_PAGE_SIZE or max_pages < 1:
        raise ShareError()
    pages = []
    counted = 0
    exhausted = False
    for index in range(max_pages):
        if index:
            sleep(pace)
        path = f"/v2/nfts/collections/{collection}/items?offset={index * page_size}&limit={page_size}"
        call = request_page(key, path)
        page = {
            "offset": index * page_size,
            "http_status": call["http_status"],
            "error": call["error"],
            "elapsed_ms": call["elapsed_ms"],
            "observed_at": call["observed_at"],
            "count": call["value"]["count"] if call["value"] else None,
            "total": call["value"]["total"] if call["value"] else None,
        }
        pages.append(page)
        if call["error"] is not None:
            break
        counted += page["count"]
        if page["count"] < page_size:
            exhausted = True
            break
    snapshot = {"collection": collection, "page_size": page_size, "max_pages": max_pages, "pages": pages}
    return validate_bundle({
        "schema_version": 1,
        "dataset": "recorded-tonapi-onchain-share-v1",
        "privacy": "collection-count-only-v1",
        "snapshot": snapshot,
        "snapshot_sha256": provider.canonical_digest(snapshot),
        "facts": facts_for(snapshot),
    })


def facts_for(snapshot):
    pages = snapshot["pages"]
    counted = sum(p["count"] or 0 for p in pages if p["error"] is None)
    exhausted = bool(pages) and pages[-1]["error"] is None and (pages[-1]["count"] or 0) < snapshot["page_size"]
    totals = sorted({p["total"] for p in pages if p["total"] is not None})
    errors = [p["error"] for p in pages if p["error"] is not None]
    return {
        "pages_attempted": len(pages),
        "items_counted": counted,
        "exhausted": exhausted,
        "provider_totals": totals,
        "first_error": errors[0] if errors else None,
        "rate_limited_count": sum(1 for e in errors if e == "RATE_LIMITED"),
    }


_FRIENDLY_ADDRESS = re.compile(r"^[A-Za-z0-9_-]{48}$")


def _parse_stack_num(value):
    # Toncenter v2 stack numbers arrive as strings, decimal or hex
    # (observed live 2026-12-12: "-0x1" for the -1 sentinel).
    if type(value) is int:
        return value
    if not isinstance(value, str):
        raise ShareError()
    text = value.strip()
    negative = text.startswith("-")
    digits = text[1:] if negative else text
    try:
        number = int(digits, 16) if digits.lower().startswith("0x") else int(digits, 10)
    except ValueError:
        raise ShareError() from None
    return -number if negative else number


def decode_collection_data(data):
    """Reduce one get_collection_data response to its count slot only.

    Only stack slot 0 (next_item_index) is read; the collection-content
    cell and owner slots are discarded unparsed. The -1 sentinel means
    the collection is non-sequential (all Telegram gift and telemint
    collections observed to date), so no count is claimed for it.
    """
    try:
        value = json.loads(data.decode("utf-8"))
    except (ValueError, UnicodeError, RecursionError):
        raise ShareError() from None
    result = value.get("result") if isinstance(value, dict) else None
    if not isinstance(result, dict) or result.get("exit_code") != 0:
        raise ShareError()
    stack = result.get("stack")
    if not isinstance(stack, list) or not stack:
        raise ShareError()
    first = stack[0]
    if isinstance(first, list) and len(first) == 2 and first[0] == "num":
        raw = first[1]
    elif isinstance(first, dict) and first.get("type") == "num":
        raw = first.get("value")
    else:
        raise ShareError()
    next_index = _parse_stack_num(raw)
    return {
        "exit_code": 0,
        "next_item_index": next_index,
        "sequential": next_index >= 0,
        "count": next_index if next_index >= 0 else None,
    }


def crc16_xmodem(data):
    crc = 0
    for byte in data:
        crc ^= byte << 8
        for _ in range(8):
            crc = ((crc << 1) ^ 0x1021) & 0xFFFF if crc & 0x8000 else (crc << 1) & 0xFFFF
    return crc


def raw_to_friendly(raw):
    """Canonical raw workchain:hex to bounceable friendly form (tag 0x11)."""
    match = re.fullmatch(r"(-?(?:0|[1-9][0-9]{0,2})):([0-9a-f]{64})", raw or "")
    if not match or match.group(1) not in ("0", "-1"):
        raise ShareError()
    import base64
    body = bytes([0x11, int(match.group(1)) & 0xFF]) + bytes.fromhex(match.group(2))
    crc = crc16_xmodem(body)
    return base64.urlsafe_b64encode(body + crc.to_bytes(2, "big")).decode().rstrip("=")


def capture_collection_data(address, seqno):
    """One bounded, credential-free, block-bound Toncenter v2 getter read."""
    if not _FRIENDLY_ADDRESS.fullmatch(address or "") or type(seqno) is not int or seqno < 1:
        raise ShareError()
    payload = json.dumps({"address": address, "method": "get_collection_data", "stack": [], "seqno": seqno}).encode()
    context = ssl.create_default_context()
    context.minimum_version = ssl.TLSVersion.TLSv1_3
    connection = http.client.HTTPSConnection("toncenter.com", timeout=30, context=context)
    call = {"observed_at": None, "elapsed_ms": None, "http_status": None, "error": None, "value": None}
    started = time.perf_counter()
    try:
        connection.request("POST", "/api/v2/runGetMethod", payload, {
            "Accept": "application/json",
            "Content-Type": "application/json",
            "User-Agent": "Lochin-Onchain-Share/1",
        })
        response = connection.getresponse()
        call["http_status"] = response.status
        if response.status != 200:
            call["error"] = "RATE_LIMITED" if response.status == 429 else "HTTP_UNAVAILABLE"
            response.read(1024)
        else:
            data = response.read(1024 * 1024 + 1)
            if len(data) > 1024 * 1024:
                call["error"] = "DECODE_UNAVAILABLE"
            else:
                call["value"] = decode_collection_data(data)
    except (OSError, http.client.HTTPException):
        call["error"] = "TRANSPORT_UNAVAILABLE"
    except (ShareError, ValueError, RecursionError):
        call["error"] = "DECODE_UNAVAILABLE"
    finally:
        call["observed_at"] = dt.datetime.now(dt.UTC).isoformat(timespec="microseconds").replace("+00:00", "Z")
        call["elapsed_ms"] = round((time.perf_counter() - started) * 1000, 2)
        connection.close()
    facts = {
        "address": address,
        "seqno": seqno,
        "observed_at": call["observed_at"],
        "elapsed_ms": call["elapsed_ms"],
        "http_status": call["http_status"],
        "error": call["error"],
        "exit_code": call["value"]["exit_code"] if call["value"] else None,
        "next_item_index": call["value"]["next_item_index"] if call["value"] else None,
        "sequential": call["value"]["sequential"] if call["value"] else None,
        "count": call["value"]["count"] if call["value"] else None,
        "basis": "toncenter-v2-get_collection_data-next_item_index",
    }
    return facts


def share_report(counted, exhausted, issued, issued_observed_at=None, numerator_observed_at=None):
    """Combine a numerator with an explicit issued denominator, fail closed.

    A share is measured only from an exhaustive count (or a sequential
    collection getter) and a positive issued denominator recorded from
    a Telegram observation. counted > issued contradicts both sources
    and is reported unavailable, never as a share above 100%.
    """
    report = {
        "status": "unavailable",
        "items_counted": counted if type(counted) is int and counted >= 0 else None,
        "exhausted": bool(exhausted),
        "issued": issued if type(issued) is int and issued > 0 else None,
        "share_percent": None,
        "issued_observed_at": issued_observed_at,
        "numerator_observed_at": numerator_observed_at,
        "denominator_age_days": None,
        "reason": None,
    }
    if type(issued) is not int or issued <= 0:
        report["reason"] = "issued_denominator_unavailable"
        return report
    if not exhausted or type(counted) is not int or counted < 0:
        report["reason"] = "numerator_not_exhaustive"
        return report
    if counted > issued:
        report["reason"] = "counted_exceeds_issued"
        return report
    report["status"] = "measured"
    report["share_percent"] = round(counted * 100 / issued, 4)
    report["reason"] = "exhaustive_count_over_recorded_issued"
    if issued_observed_at and numerator_observed_at:
        try:
            issued_at = dt.datetime.fromisoformat(issued_observed_at.replace("Z", "+00:00"))
            numerator_at = dt.datetime.fromisoformat(numerator_observed_at.replace("Z", "+00:00"))
            report["denominator_age_days"] = round((numerator_at - issued_at).total_seconds() / 86400, 4)
        except ValueError:
            report["denominator_age_days"] = None
    return report


def validate_bundle(bundle):
    if not isinstance(bundle, dict) or set(bundle) != {
        "schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "facts",
    }:
        raise ShareError()
    if bundle["schema_version"] != 1 or bundle["dataset"] != "recorded-tonapi-onchain-share-v1" \
            or bundle["privacy"] != "collection-count-only-v1":
        raise ShareError()
    snapshot = bundle["snapshot"]
    if provider.canonical_digest(snapshot) != bundle["snapshot_sha256"] \
            or bundle["facts"] != facts_for(snapshot):
        raise ShareError()
    return bundle


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group(required=True)
    modes.add_argument("--capture", action="store_true")
    modes.add_argument("--replay", type=Path)
    modes.add_argument("--toncenter-collection-data", type=str,
                       help="Friendly collection address; one block-bound get_collection_data read (no credentials)")
    parser.add_argument("--collection", help="Canonical raw collection address 0:... (capture mode)")
    parser.add_argument("--seqno", type=int, help="Masterchain seqno pinning the Toncenter getter read")
    parser.add_argument("--issued", type=int, help="Recorded availability_issued denominator for --share")
    parser.add_argument("--issued-observed-at", help="UTC timestamp of the issued observation")
    parser.add_argument("--share", action="store_true", help="Append a share_report block (requires --issued)")
    parser.add_argument("--page-size", type=int, default=1000)
    parser.add_argument("--max-pages", type=int, default=250)
    parser.add_argument("--pace", type=float, default=0.25)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--tonapi-credentials", type=Path,
                        default=provider.default_key_path("tonapi-credentials.json"))
    args = parser.parse_args(argv)
    try:
        if args.share and (args.issued is None or (not args.replay and not args.toncenter_collection_data)):
            raise ShareError()
        if args.replay:
            bundle = validate_bundle(provider.parse_json(args.replay.read_bytes()))
            out = {"status": "replayed", **bundle["facts"]}
            if args.share:
                pages = bundle["snapshot"]["pages"]
                out["share"] = share_report(
                    bundle["facts"]["items_counted"], bundle["facts"]["exhausted"], args.issued,
                    args.issued_observed_at, pages[-1]["observed_at"] if pages else None)
            print(json.dumps(out, indent=2))
            return 0
        if args.toncenter_collection_data:
            facts = capture_collection_data(args.toncenter_collection_data, args.seqno)
            out = {"status": "captured" if facts["error"] is None else "unavailable", **facts}
            if args.share:
                out["share"] = share_report(
                    facts["count"], bool(facts["sequential"]), args.issued,
                    args.issued_observed_at, facts["observed_at"])
            print(json.dumps(out, indent=2))
            return 0 if facts["error"] is None else 2
        if not args.collection or args.output is None or args.output.exists():
            raise ShareError()
        key = provider.load_key(args.tonapi_credentials, "tonapi")
        bundle = capture(key, args.collection, args.page_size, args.max_pages, args.pace)
        args.output.write_text(json.dumps(bundle, indent=2) + "\n")
        print(json.dumps({"status": "captured", **bundle["facts"]}, indent=2))
        return 0
    except (ShareError, OSError, ValueError):
        print(json.dumps({"status": "unavailable", "error_code": "onchain_share_unavailable"}))
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
