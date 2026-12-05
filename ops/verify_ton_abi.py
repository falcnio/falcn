"""Offline integrity/selected-layout checks for the pinned official TON catalog.

No source fetch, automatic pin update, deployment approval or account data.
"""

import datetime as dt
import hashlib
import json
from pathlib import Path
import re
import sys
import tomllib

ROOT = Path(__file__).resolve().parents[1] / "api/upstream/ton-telemint"
FILES = {
    "info.toml": "data/telemint/info.toml",
    "telemint_nft_item.types.tolk": "data/telemint/types/telemint_nft_item.types.tolk",
    "telegram_gift_nft_item.types.tolk": "data/telemint/telegram_gift_nft_item/types/telegram_gift_nft_item.types.tolk",
    "LICENSE.txt": "LICENSE",
}
CONTRACTS = {
    "TelemintNftItem": ("telemint_nft_item.types.tolk", "TelemintAuctionStateReply"),
    "TelegramGiftNftItem": ("telegram_gift_nft_item.types.tolk", "TelegramGiftAuctionStateReply"),
}


class ReferenceError(ValueError):
    pass


def require(condition):
    if not condition:
        raise ReferenceError("Pinned reference unavailable or inconsistent")


def unique(pairs):
    value = {}
    for key, item in pairs:
        require(key not in value)
        value[key] = item
    return value


def closed(value, keys):
    require(isinstance(value, dict) and set(value) == set(keys.split()))


def read(root, name):
    path = root / name
    require(not path.is_symlink() and path.resolve().is_relative_to(root.resolve()))
    with path.open("rb") as stream:
        data = stream.read(262145)
    require(len(data) <= 262144)
    return data


def verify(root=ROOT):
    pin = json.loads(read(root, "pin.json"), object_pairs_hook=unique)
    closed(pin, "schema_version repository revision retrieved_at files contracts scope deployment_verified")
    require(type(pin["schema_version"]) is int and pin["schema_version"] == 1)
    require(pin["repository"] == "https://github.com/ton-blockchain/abis")
    require(isinstance(pin["revision"], str) and re.fullmatch(r"[0-9a-f]{40}", pin["revision"]))
    require(pin["scope"] == "catalog-reference-only" and pin["deployment_verified"] is False)
    require(isinstance(pin["retrieved_at"], str) and pin["retrieved_at"].endswith("Z"))
    require(dt.datetime.fromisoformat(pin["retrieved_at"]).utcoffset() == dt.timedelta(0))
    require(isinstance(pin["files"], list) and len(pin["files"]) == 4)
    bodies = {}
    for entry in pin["files"]:
        closed(entry, "path upstream_path sha256")
        name = entry["path"]
        require(isinstance(name, str) and name in FILES and name not in bodies)
        require(entry["upstream_path"] == FILES[name])
        body = read(root, name)
        require(hashlib.sha256(body).hexdigest() == entry["sha256"])
        bodies[name] = body
    require(b"MIT License" in bodies["LICENSE.txt"] and b"Permission is hereby granted" in bodies["LICENSE.txt"])
    metadata = tomllib.loads(bodies["info.toml"].decode())
    require(isinstance(pin["contracts"], list) and len(pin["contracts"]) == 2)
    seen, hashes = set(), set()
    for entry in pin["contracts"]:
        closed(entry, "name code_hashes types_path state_reply method no_auction_exit_code")
        name = entry["name"]
        require(isinstance(name, str) and name in CONTRACTS and name not in seen)
        seen.add(name)
        types, reply = CONTRACTS[name]
        require(entry["types_path"] == types and entry["state_reply"] == reply)
        require(entry["method"] == "get_telemint_auction_state")
        require(type(entry["no_auction_exit_code"]) is int and entry["no_auction_exit_code"] == 219)
        contract = metadata["contracts"][name]
        require(entry["code_hashes"] == contract["hashes"] and 0 < len(entry["code_hashes"]) <= 4)
        require(FILES[types] == "data/telemint/" + contract["types"])
        for code_hash in entry["code_hashes"]:
            require(isinstance(code_hash, str) and re.fullmatch(r"[0-9a-f]{64}", code_hash) and code_hash not in hashes)
            hashes.add(code_hash)
        text = bodies[types].decode()
        match = re.search(r"^struct " + re.escape(reply) + r" \{\r?\n(.*?)^\}", text, re.M | re.S)
        require(match is not None)
        fields = [line.strip() for line in match.group(1).splitlines() if line.strip() and not line.strip().startswith("//")]
        require(fields == ["bidderAddress: any_address", "bid: coins", "bidTs: uint32", "minBid: coins", "endTime: uint32"])
        require(re.search(r"^get fun get_telemint_auction_state\(\): " + re.escape(reply) + r" \{", text, re.M))
        require(re.search(r"^\s*NoAuction\s*=\s*219\s*,?\s*$", text, re.M))
    return {"status": "verified", "revision": pin["revision"], "file_count": 4,
            "contract_count": len(seen), "code_hash_count": len(hashes), "deployment_verified": False}


def main():
    try:
        require(len(sys.argv) == 1)
        result = verify()
    except (ReferenceError, OSError, ValueError, TypeError, KeyError, UnicodeError, RecursionError):
        print(json.dumps({"status": "unavailable", "deployment_verified": False}))
        return 2
    print(json.dumps(result, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
