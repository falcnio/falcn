"""Offline integrity checks for the pinned official Getgems catalog reference.

Cross-checks every pinned code hash against the pinned info.toml from the
official TON catalog at an explicit revision. No source fetch, automatic pin
update, ABI-layout approval or deployment verification.
"""

import datetime as dt
import hashlib
import json
from pathlib import Path
import re
import sys
import tomllib

ROOT = Path(__file__).resolve().parents[1] / "api/upstream/ton-getgems"
FILES = {
    "info.toml": "data/getgems/info.toml",
    "LICENSE.txt": "LICENSE",
    "getgems_nft_fixprice_sale_v4r1.types.tolk": "data/getgems/getgems_nft_fixprice_sale_v4r1/types/getgems_nft_fixprice_sale_v4r1.types.tolk",
    "getgems_nft_auction_v3r3.types.tolk": "data/getgems/getgems_nft_auction_v3r3/types/getgems_nft_auction_v3r3.types.tolk",
    "getgems_nft_auction_v4r1.types.tolk": "data/getgems/getgems_nft_auction_v4r1/types/getgems_nft_auction_v4r1.types.tolk",
}
# name -> family. Types paths and hashes must match info.toml exactly.
CONTRACTS = {
    "GetgemsNftFixpriceSaleV1": "fixprice_sale",
    "GetgemsNftSaleLegacy": "fixprice_sale",
    "GetgemsNftFixpriceSaleV2": "fixprice_sale",
    "GetgemsNftFixpriceSaleV3": "fixprice_sale",
    "GetgemsNftFixpriceSaleV3R2": "fixprice_sale",
    "GetgemsNftFixpriceSaleV3R3": "fixprice_sale",
    "GetgemsNftFixpriceSaleV4R1": "fixprice_sale",
    "GetgemsNftAuctionV1": "auction",
    "GetgemsNftAuctionV2": "auction",
    "GetgemsNftAuctionV3R2": "auction",
    "GetgemsNftAuctionV3R3": "auction",
    "GetgemsNftAuctionV4R1": "auction",
}


class ReferenceError(ValueError):
    pass


def require(condition):
    if not condition:
        raise ReferenceError("Pinned Getgems reference unavailable or inconsistent")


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
        require(entry["family"] == CONTRACTS[name])
        contract = metadata["contracts"][name]
        require(entry["code_hashes"] == contract["hashes"] and 0 < len(entry["code_hashes"]) <= 4)
        require(entry["types_path"] == contract["types"])
        for code_hash in entry["code_hashes"]:
            require(isinstance(code_hash, str) and re.fullmatch(r"[0-9a-f]{64}", code_hash) and code_hash not in hashes)
            hashes.add(code_hash)
    require(seen == set(CONTRACTS))
    # V4R1 sale getter layout (the only layout-pinned family so far).
    types_text = bodies["getgems_nft_fixprice_sale_v4r1.types.tolk"].decode()
    match = re.search(r"^struct GetgemsNftFixpriceSaleV4R1FixPriceDataReply \{\r?\n(.*?)^\}", types_text, re.M | re.S)
    require(match is not None)
    fields = [line.strip() for line in match.group(1).splitlines() if line.strip() and not line.strip().startswith("//")]
    require(fields == [
        "isComplete: bool", "createdAt: uint32", "marketplaceAddress: address",
        "nftAddress: address", "nftOwnerAddress: any_address", "fullPrice: coins",
        "feeAddress: any_address", "feePercent: uint32", "royaltyAddress: any_address",
        "royaltyPercent: uint32", "soldAt: uint32", "soldQueryId: uint64",
        "jettonPriceDict: map<uint256, GetgemsNftFixpriceSaleV4R1JettonPrice>",
    ])
    require(re.search(r"^get fun get_fix_price_data_v4\(\): GetgemsNftFixpriceSaleV4R1FixPriceDataReply \{", types_text, re.M))
    # Auction getter layouts (V3R3 get_auction_data 22 slots, V4R1
    # get_auction_data_v4 26 slots). Field order here is the TVM stack
    # order the Go decoder selects numeric slots from; any upstream
    # drift fails this verifier closed.
    auction_layouts = {
        "getgems_nft_auction_v3r3.types.tolk": (
            "GetgemsNftAuctionV3R3AuctionDataReply",
            "get_auction_data(): GetgemsNftAuctionV3R3AuctionDataReply",
            [
                "isActivated: bool", "isEnded: bool", "endTime: uint32",
                "marketplaceAddress: address", "nftAddress: address",
                "nftOwnerAddress: any_address", "lastBid: coins",
                "lastMemberAddress: any_address", "minStep: uint7",
                "marketplaceFeeAddress: any_address",
                "marketplaceFeeFactor: uint32", "marketplaceFeeBase: uint32",
                "royaltyAddress: any_address", "royaltyFeeFactor: uint32",
                "royaltyFeeBase: uint32", "maxBid: coins", "minBid: coins",
                "createdAt: uint32", "lastBidAt: uint32", "isCanceled: bool",
                "stepTime: uint17", "lastQueryId: uint64",
            ],
        ),
        "getgems_nft_auction_v4r1.types.tolk": (
            "GetgemsNftAuctionV4R1AuctionDataReply",
            "get_auction_data_v4(): GetgemsNftAuctionV4R1AuctionDataReply",
            [
                "activated: bool", "end: bool", "endTime: uint32",
                "marketplace: address", "nft: address", "owner: any_address",
                "lastBid: int", "lastMember: any_address", "minStep: uint32",
                "marketFeeAddress: address", "mpFeeFactor: uint32",
                "mpFeeBase: uint32", "royaltyAddress: address",
                "royaltyFeeFactor: uint32", "royaltyFeeBase: uint32",
                "maxBid: int", "minBid: int", "createdAt: uint32",
                "lastBidAt: uint32", "isCanceled: bool", "stepTime: uint32",
                "lastQueryId: uint64", "jettonWallet: any_address",
                "jettonMaster: any_address", "isBrokenState: bool",
                "publicKey: int",
            ],
        ),
    }
    for name, (reply, getter, expected_fields) in auction_layouts.items():
        text = bodies[name].decode()
        match = re.search(r"^struct " + reply + r" \{\r?\n(.*?)^\}", text, re.M | re.S)
        require(match is not None, )
        fields = [line.strip() for line in match.group(1).splitlines() if line.strip() and not line.strip().startswith("//")]
        require(fields == expected_fields)
        require(re.search(r"^get fun " + re.escape(getter) + r" \{", text, re.M))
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
