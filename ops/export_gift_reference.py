"""Export one observed gift/NFT reference from a validated public Telegram capture offline."""

import argparse
import hashlib
import json
from pathlib import Path
import sys

from capture_telegram import Adapter, AdapterError, MAX_BUNDLE_BYTES, load_bundle, replay

MAX_REFERENCE_BYTES = 65536


def read_source(path):
    with Path(path).open("rb") as stream:
        data = stream.read(MAX_BUNDLE_BYTES + 1)
    if len(data) > MAX_BUNDLE_BYTES:
        raise AdapterError()
    return data


def export_reference(source, slug):
    data = read_source(source)
    bundle = load_bundle(source)
    # Refuse a source changed during validation rather than hashing different bytes.
    if read_source(source) != data:
        raise AdapterError()
    observations = replay(bundle, Adapter())
    resale, detail = observations[1:3]
    resale_wire, detail_wire = (record["wire"] for record in bundle["records"][1:3])
    identity = ("gift_id", "slug", "num", "nft_address")
    if (not isinstance(slug, str) or slug != detail["slug"]
            or resale_wire["id"] != detail_wire["id"]
            or tuple(resale[key] for key in identity) != tuple(detail[key] for key in identity)):
        raise AdapterError()
    dataset = "recorded" if bundle["dataset"].startswith("recorded-") else "synthetic"
    return {"schema_version": 1, "dataset": dataset + "-telegram-gift-reference-v1",
            "source_bundle_sha256": hashlib.sha256(data).hexdigest(),
            "source_records_sha256": bundle["records_sha256"],
            "schema_selection_sha256": bundle["schema_selection_sha256"],
            "client_layer": bundle["client_layer"], "observed_at": bundle["records"][2]["observed_at"],
            "gift_id": detail["gift_id"], "title": detail_wire["title"], "slug": detail["slug"],
            "num": detail["num"], "nft_address": detail["nft_address"]}


def write_reference(source, slug, output):
    output = Path(output)
    if output.exists() or output.resolve() == Path(source).resolve():
        raise AdapterError()
    reference = export_reference(source, slug)
    data = (json.dumps(reference, indent=2, ensure_ascii=False, allow_nan=False) + "\n").encode("utf-8")
    if len(data) > MAX_REFERENCE_BYTES:
        raise AdapterError()
    output.parent.mkdir(parents=True, exist_ok=True)
    with output.open("xb") as stream:
        stream.write(data)
    return reference


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True, help="Existing sanitized Telegram capture")
    parser.add_argument("--slug", required=True, help="Exact case-sensitive slug already observed in the capture")
    parser.add_argument("--output", type=Path, required=True, help="New public reference file; existing files are refused")
    args = parser.parse_args(argv)
    try:
        reference = write_reference(args.source, args.slug, args.output)
        result = {"status": "exported", "scope": "offline_observed_gift_reference", "source_calls": 0,
                  "nft_address_available": reference["nft_address"] is not None, "reference_written": True}
    except Exception:
        # File, parser and adapter errors may include private input. Emit fixed text only.
        result = {"status": "unavailable", "error_code": "invalid_or_unavailable_gift_reference",
                  "source_calls": 0, "reference_written": False}
    print(json.dumps(result, indent=2))
    return 0 if result["status"] == "exported" else 2


if __name__ == "__main__":
    sys.exit(main())
