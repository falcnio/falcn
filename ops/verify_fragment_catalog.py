"""Offline integrity checks for the pinned official Fragment catalog reference.

Cross-checks pinned code hashes, types paths and the mainnet collection
addresses against the pinned info.toml from the official TON catalog at an
explicit revision. No fetch, deployment approval or account data.
"""

import datetime as dt
import hashlib
import json
from pathlib import Path
import re
import sys
import tomllib

ROOT = Path(__file__).resolve().parents[1] / "api/upstream/ton-fragment"
FILES = {
    "info.toml": "data/fragment/info.toml",
    "LICENSE.txt": "LICENSE",
}
# name -> (family, expected known mainnet address or None)
CONTRACTS = {
    "FragmentUsernameCollection": ("username_collection", "EQCA14o1-VWhS2efqoh_9M1b_A9DtKTuoqfmkn83AbJzwnPi"),
    "FragmentNumbersCollection": ("number_collection", "EQAOQdwdw8kGftJCSFgOErM1mBjYPe4DBPq8-AhF6vr9si5N"),
    "FragmentUsernameItem": ("username_item", "EQBqs8pl1dJOZeXC3lspnYneBHag7VbQ9zKkv4IpQT3nnn5g"),
    "FragmentNumbersItem": ("number_item", "EQCkQlDs452x_vspIKq_PTlUl8B0S427RELr_62Dbro7g3om"),
}


class ReferenceError(ValueError):
    pass


def require(condition):
    if not condition:
        raise ReferenceError("Pinned Fragment reference unavailable or inconsistent")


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
    require(isinstance(pin["files"], list) and len(pin["files"]) == len(FILES))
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
    require(isinstance(pin["contracts"], list) and len(pin["contracts"]) == len(CONTRACTS))
    seen, hashes = set(), set()
    for entry in pin["contracts"]:
        closed(entry, "name family code_hashes types_path")
        name = entry["name"]
        require(isinstance(name, str) and name in CONTRACTS and name not in seen)
        seen.add(name)
        family, address = CONTRACTS[name]
        require(entry["family"] == family)
        contract = metadata["contracts"][name]
        require(entry["code_hashes"] == contract["hashes"] and 0 < len(entry["code_hashes"]) <= 4)
        require(entry["types_path"] == contract["types"])
        require(address is None or address in contract.get("known_addresses", []))
        for code_hash in entry["code_hashes"]:
            require(isinstance(code_hash, str) and re.fullmatch(r"[0-9a-f]{64}", code_hash) and code_hash not in hashes)
            hashes.add(code_hash)
    require(seen == set(CONTRACTS))
    return {"status": "verified", "revision": pin["revision"], "file_count": len(bodies),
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
