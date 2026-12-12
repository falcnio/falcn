#!/usr/bin/env python3
"""Offline verification of the gateway hotlink URL rules (ADR 0035).

Pure standard library, no network access of any kind. This script:

1. Reads ``services/api-gateway/items.go`` and checks that ``hotlinkMedia``
   lowercases the slug and builds poster/Lottie URLs as
   ``https://nft.fragment.com/gift/<lower-slug>.webp`` and
   ``https://nft.fragment.com/gift/<lower-slug>.lottie.json``.
2. Reads the recorded facts in
   ``docs/verification/2026-12-11-spike-c-media.md`` for the sampled gift
   ``ChillFlame-337`` (poster/Lottie byte sizes and SHA-256 prefixes) and
   checks the recorded filenames are exactly those lowercase-slug URLs.
3. Reconstructs both URLs for ``ChillFlame-337`` and ``CHILLFLAME-337``
   in Python and compares them to the expected recorded values.

It never fetches the artwork files; sizes/hashes come solely from the
recorded evidence document. Exits nonzero on any mismatch.
"""

from __future__ import annotations

import ast
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
ITEMS_GO = REPO_ROOT / "services" / "api-gateway" / "items.go"
EVIDENCE = REPO_ROOT / "docs" / "verification" / "2026-12-11-spike-c-media.md"
BASE = "https://nft.fragment.com/gift/"

# Recorded facts from the Spike C evidence table (ChillFlame-337 sample).
RECORDED = {
    "slug_as_sampled": "ChillFlame-337",
    "poster_filename": "chillflame-337.webp",
    "poster_bytes": "70,778",
    "poster_sha256_prefix": "47011fbb4f09cd21",
    "lottie_filename": "chillflame-337.lottie.json",
    "lottie_bytes": "317,416",
    "lottie_sha256_prefix": "79398d334d7dde5b",
}

EXPECTED_POSTER_URL = BASE + "chillflame-337.webp"
EXPECTED_LOTTIE_URL = BASE + "chillflame-337.lottie.json"

GO_EXPECTED_SNIPPETS = [
    "strings.ToLower(slug)",
    '"https://nft.fragment.com/gift/" + lower + ".webp"',
    '"https://nft.fragment.com/gift/" + lower + ".lottie.json"',
    'Status:    "hotlink"',
]


def hotlink_media(slug: str) -> tuple[str, str]:
    """Mirror of items.go hotlinkMedia URL construction."""
    lower = slug.lower()
    return BASE + lower + ".webp", BASE + lower + ".lottie.json"


def main() -> int:
    failures: list[str] = []

    def check(label: str, ok: bool, detail: str = "") -> None:
        print(f"{'PASS' if ok else 'FAIL'}  {label}" + (f"  ({detail})" if detail else ""))
        if not ok:
            failures.append(label)

    # Offline guarantee: this file must not import any networking module.
    # Checked via the AST so the forbidden names can be listed in code
    # without the check matching itself.
    tree = ast.parse(Path(__file__).read_text(encoding="utf-8"))
    imported: set[str] = set()
    attribute_names: set[str] = set()
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            imported.update(alias.name.split(".")[0] for alias in node.names)
        elif isinstance(node, ast.ImportFrom) and node.module:
            imported.add(node.module.split(".")[0])
        elif isinstance(node, ast.Attribute):
            attribute_names.add(node.attr)
    networking = {"socket", "urllib", "http", "requests", "ftplib", "smtplib"}
    check(
        "offline-only: verifier imports no networking module",
        not (imported & networking) and "urlopen" not in attribute_names,
        f"imports={sorted(imported)}",
    )

    # 1. Gateway construction rules in items.go.
    if not ITEMS_GO.exists():
        check(f"items.go exists at {ITEMS_GO}", False)
        go_text = ""
    else:
        go_text = ITEMS_GO.read_text(encoding="utf-8")
        for snippet in GO_EXPECTED_SNIPPETS:
            check(f"items.go hotlinkMedia contains {snippet!r}", snippet in go_text)
        check(
            "items.go has no mirrored/transformed media mode flag in hotlinkMedia",
            "mirror" not in go_text.split("func hotlinkMedia", 1)[-1].split("}", 1)[0].lower()
            if "func hotlinkMedia" in go_text
            else False,
        )

    # 2. Recorded evidence facts for ChillFlame-337.
    if not EVIDENCE.exists():
        check(f"evidence doc exists at {EVIDENCE}", False)
        lines: list[str] = []
    else:
        text = EVIDENCE.read_text(encoding="utf-8")
        lines = text.splitlines()
        check("evidence records sampled slug 'ChillFlame-337'", RECORDED["slug_as_sampled"] in text)
        for filename, size, prefix in (
            (RECORDED["poster_filename"], RECORDED["poster_bytes"], RECORDED["poster_sha256_prefix"]),
            (RECORDED["lottie_filename"], RECORDED["lottie_bytes"], RECORDED["lottie_sha256_prefix"]),
        ):
            row = next((ln for ln in lines if filename in ln), "")
            check(f"evidence table row for {filename} exists", bool(row))
            check(f"evidence row {filename} records {size} bytes", size in row, row.strip())
            check(f"evidence row {filename} records sha256 prefix {prefix}", prefix in row)
            check(
                f"recorded filename {filename} is the lowercase-slug form",
                filename == RECORDED["slug_as_sampled"].lower() + filename[len("chillflame-337"):],
            )

    # 3. URL reconstruction must match the recorded lowercase filenames.
    for slug in (RECORDED["slug_as_sampled"], RECORDED["slug_as_sampled"].upper()):
        poster, lottie = hotlink_media(slug)
        check(f"hotlink poster URL for {slug!r}", poster == EXPECTED_POSTER_URL, poster)
        check(f"hotlink lottie URL for {slug!r}", lottie == EXPECTED_LOTTIE_URL, lottie)
        check(
            f"poster URL host/path prefix for {slug!r}",
            poster.startswith(BASE) and poster.endswith(".webp") and poster == poster.lower(),
        )
        check(
            f"lottie URL suffix for {slug!r}",
            lottie.startswith(BASE) and lottie.endswith(".lottie.json") and lottie == lottie.lower(),
        )

    if failures:
        print(f"RESULT: FAIL ({len(failures)} mismatch(es))")
        return 1
    print("RESULT: PASS (gateway hotlink rules match ADR 0035 recorded evidence; no files fetched)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
