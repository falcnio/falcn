"""Verify deployed synthetic source containers. Run after the fixtures profile.

python ops/check-source-fixtures.py
Requires the repository's requirements-dev.txt. No live source access is used.
"""

import json
from pathlib import Path
import urllib.error
import urllib.parse
import urllib.request

from jsonschema import Draft202012Validator, FormatChecker

ROOT = Path(__file__).resolve().parents[1]
SCHEMA = json.loads((ROOT / "api/schemas/source-observation.schema.json").read_text(encoding="utf-8"))
DATASET = "lochin-synthetic-v1"
MAX_BYTES = 1 << 20


def validate(name, value):
    Draft202012Validator(
        {"$defs": SCHEMA["$defs"], "$ref": f"#/$defs/{name}"},
        format_checker=FormatChecker(),
    ).validate(value)


def fetch(port, path, fault=None, expected=200):
    request = urllib.request.Request(
        f"http://127.0.0.1:{port}{path}",
        headers={"Lochin-Fixture-Fault": fault} if fault else {},
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(request, timeout=3)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        assert response.status == expected, "Unexpected fixture HTTP status"
        assert response.headers.get("Lochin-Fixture-Dataset") == DATASET, "Missing synthetic-source marker"
        data = response.read(MAX_BYTES + 1)
        assert len(data) <= MAX_BYTES, "Fixture response exceeds its byte budget"
        value = json.loads(data)
    assert value.get("fixture") == DATASET, "Unexpected dataset"
    assert set(value) == {"fixture", "data" if expected == 200 else "error"}, "Unexpected envelope fields"
    return value["data" if expected == 200 else "error"]


def main():
    catalog = fetch(18090, "/__fixtures/v1/catalog")
    validate("Catalog", catalog)
    assert not catalog["not_modified"]
    unchanged = fetch(18090, "/__fixtures/v1/catalog?" + urllib.parse.urlencode({"hash": catalog["hash"]}))
    validate("Catalog", unchanged)
    assert unchanged["not_modified"] and unchanged["collections"] == []
    for num in [1, 2, 3]:
        gift = fetch(18090, f"/__fixtures/v1/gifts/FixtureBloom-{num}")
        validate("Gift", gift)
        assert gift["num"] == num
        if num == 3:
            assert gift["burned"], "Synthetic tombstone disappeared"
    transfers = []
    cursor = ""
    for _ in range(4):
        page = fetch(18091, "/__fixtures/v1/transfers?" + urllib.parse.urlencode({"cursor": cursor, "limit": 1}))
        validate("TransferPage", page)
        transfers.extend(page["transfers"])
        if page["next_cursor"] is None:
            break
        assert page["next_cursor"] != cursor, "Cursor made no progress"
        cursor = page["next_cursor"]
    assert len(transfers) == 3
    assert [t["finality"] for t in transfers] == ["pending", "final", "final"]
    assert transfers[-1]["lt"] == "18446744073709551615", "Logical-time precision lost"
    for fault, code, status in [
        ("flood_wait", "FLOOD_WAIT", 429),
        ("session_revoked", "SESSION_REVOKED", 401),
        ("provider_outage", "SOURCE_UNAVAILABLE", 503),
    ]:
        error = fetch(18090, "/__fixtures/v1/catalog", fault=fault, expected=status)
        validate("SourceError", error)
        assert error["code"] == code
    print("Deployed synthetic catalog, gift, chain pagination/finality and fault contracts passed.")


if __name__ == "__main__":
    main()
