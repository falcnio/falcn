"""Allow-list public gift facts before any serialization. Never serialize TL objects."""

import base64
import binascii
import datetime as dt
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[3]
PIN = ROOT / "api/upstream/telegram-schema-pin.json"
MAX_INT = 2147483647


class AdapterError(ValueError):
    def __init__(self):
        super().__init__("Unsupported or invalid Telegram observation; no raw payload retained")


def integer(value, minimum=0, maximum=MAX_INT):
    if type(value) is not int or not minimum <= value <= maximum:
        raise AdapterError()
    return value


def identifier(value):
    return str(integer(value, 1, (1 << 63) - 1))


def decimal_id(value):
    if not isinstance(value, str) or not re.fullmatch(r"[1-9][0-9]{0,18}", value):
        raise AdapterError()
    identifier(int(value))
    return value


def text(value, nullable=False):
    if nullable and value is None:
        return None
    if not isinstance(value, str) or not value.strip() or len(value.encode("utf-8")) > 256 or any(ord(c) < 32 or ord(c) == 127 for c in value):
        raise AdapterError()
    return value


def field(obj, name):
    try:
        return getattr(obj, name)
    except AttributeError:
        raise AdapterError() from None


def flag(value):
    if value is not None and type(value) is not bool:
        raise AdapterError()
    return value is True


def closed(value, keys):
    if not isinstance(value, dict) or set(value) != set(keys.split()):
        raise AdapterError()


def raw_address(value):
    if value is None:
        return None
    if not isinstance(value, str):
        raise AdapterError()
    match = re.fullmatch(r"(-?(?:0|[1-9][0-9]{0,2})):([0-9a-fA-F]{64})", value)
    if match:
        workchain = int(match[1])
        if not -128 <= workchain <= 127 or str(workchain) != match[1]:
            raise AdapterError()
        return f"{workchain}:{match[2].lower()}"
    if len(value) != 48:
        raise AdapterError()
    try:
        decoded = base64.b64decode(value, altchars=b"-_", validate=True)
    except (ValueError, binascii.Error):
        raise AdapterError() from None
    # Mainnet, bounceable/non-bounceable, CRC16-XMODEM. Test-only addresses fail.
    if len(decoded) != 36 or decoded[0] not in (0x11, 0x51) or binascii.crc_hqx(decoded[:34], 0).to_bytes(2, "big") != decoded[34:]:
        raise AdapterError()
    workchain = int.from_bytes(decoded[1:2], signed=True)
    return f"{workchain}:{decoded[2:34].hex()}"


def meta(observed_at):
    try:
        when = dt.datetime.fromisoformat(observed_at.replace("Z", "+00:00"))
    except (ValueError, AttributeError):
        raise AdapterError() from None
    if when.utcoffset() != dt.timedelta():
        raise AdapterError()
    return {"schema_version": 1, "source": "telegram", "provider": "telegram", "observed_at": observed_at}


class Adapter:
    def __init__(self, pin_path=PIN):
        self.pin = json.loads(Path(pin_path).read_text(encoding="utf-8"))
        self.symbols = self.pin["symbols"]

    def expected_id(self, name):
        try:
            return self.symbols["constructor:" + name]["id"]
        except KeyError:
            raise AdapterError() from None

    def check_id(self, value, name):
        if not isinstance(value, str) or value != self.expected_id(name):
            raise AdapterError()

    def expect(self, obj, name):
        expected_name = name.rsplit(".", 1)[-1]
        expected_name = expected_name[0].upper() + expected_name[1:]
        if type(obj).__name__ != expected_name:
            raise AdapterError()
        actual = field(obj, "CONSTRUCTOR_ID")
        integer(actual, 0, (1 << 32) - 1)
        value = f"{actual:08x}"
        self.check_id(value, name)
        return value

    def rarity(self, obj):
        names = {"StarGiftAttributeRarity": "starGiftAttributeRarity",
                 **{f"StarGiftAttributeRarity{tier.title()}": f"starGiftAttributeRarity{tier.title()}"
                    for tier in ("uncommon", "rare", "epic", "legendary")}}
        name = names.get(type(obj).__name__)
        if name is None:
            raise AdapterError()
        constructor_id = self.expect(obj, name)
        if name == "starGiftAttributeRarity":
            return {"constructor_id": constructor_id, "permille": integer(field(obj, "permille"), 0, 1000)}
        return {"constructor_id": constructor_id, "tier": name.removeprefix("starGiftAttributeRarity").lower()}

    def sanitize_catalog(self, obj):
        root_id = self.expect(obj, "payments.starGifts")
        gifts = field(obj, "gifts")
        if not isinstance(gifts, list) or len(gifts) > 10000:
            raise AdapterError()
        rows = []
        for gift in gifts:
            constructor_id = self.expect(gift, "starGift")
            total, remaining = field(gift, "availability_total"), field(gift, "availability_remains")
            # Resale stock facts (flags.4?long, absent = None): used only
            # to order/skip the listing-only backfill queue. None stays
            # unavailable, never rewritten to zero here.
            resale = getattr(gift, "availability_resale", None)
            resale_min = getattr(gift, "resell_min_stars", None)
            sticker = field(gift, "sticker")
            self.expect(sticker, "document")
            original = {"document_id": identifier(field(sticker, "id")),
                        "mime_type": text(field(sticker, "mime_type")),
                        "stars": identifier(field(gift, "stars"))}
            rows.append({"constructor_id": constructor_id, "id": identifier(field(gift, "id")),
                         "original": original,
                         "title": text(field(gift, "title"), nullable=True),
                         "availability_total": None if total is None else integer(total),
                         "availability_remains": None if remaining is None else integer(remaining),
                         "availability_resale": None if resale is None else integer(resale, 0, (1 << 63) - 1),
                         "resell_min_stars": None if resale_min is None else integer(resale_min, 0, (1 << 63) - 1)})
        wire = {"kind": "catalog", "constructor_id": root_id,
                "hash": str(integer(field(obj, "hash"), -(1 << 31), MAX_INT)), "gifts": rows}
        self.normalize_catalog(wire, "2000-01-01T00:00:00Z")
        return wire

    def sanitize_gift(self, obj):
        constructor_id = self.expect(obj, "starGiftUnique")
        attributes = field(obj, "attributes")
        if not isinstance(attributes, list) or len(attributes) > 16:
            raise AdapterError()
        selected = []
        for attribute in attributes:
            name = type(attribute).__name__
            # Do not inspect sender, recipient, message, date or any other value.
            if name == "StarGiftAttributeOriginalDetails":
                continue
            predicates = {"StarGiftAttributeModel": "starGiftAttributeModel", "StarGiftAttributePattern": "starGiftAttributePattern", "StarGiftAttributeBackdrop": "starGiftAttributeBackdrop"}
            if name not in predicates:
                raise AdapterError()
            item = {"constructor_id": self.expect(attribute, predicates[name]),
                    "name": text(field(attribute, "name")), "rarity": self.rarity(field(attribute, "rarity"))}
            if name == "StarGiftAttributeBackdrop":
                item["backdrop_id"] = integer(field(attribute, "backdrop_id"))
                item["colors"] = {color: integer(field(attribute, color + "_color"), 0, 0xffffff)
                                  for color in ("center", "edge", "pattern", "text")}
            else:
                document = field(attribute, "document")
                self.expect(document, "document")
                item["document_id"] = identifier(field(document, "id"))
            selected.append(item)
        # Custody is derived from field *presence* only (plan 3.2): the
        # burned flag, gift_address (exported NFT) and host_id (wallet-owned
        # gift shown on a profile). Identity values themselves (owner_id,
        # owner_name, owner_address, host_id, released_by) are never read
        # into the wire, so no peer/wallet identity can leak through it.
        gift_address = field(obj, "gift_address")
        burned = flag(field(obj, "burned"))
        if burned:
            custody = "burned"
        elif gift_address is not None:
            custody = "hosted" if getattr(obj, "host_id", None) is not None else "on_chain"
        else:
            custody = "in_telegram"
        wire = {"kind": "gift", "constructor_id": constructor_id, "id": identifier(field(obj, "id")),
                "gift_id": identifier(field(obj, "gift_id")), "title": text(field(obj, "title")),
                "slug": field(obj, "slug"), "num": integer(field(obj, "num"), 1),
                "availability_issued": integer(field(obj, "availability_issued")),
                "availability_total": integer(field(obj, "availability_total")),
                "gift_address": gift_address, "attributes": selected,
                "crafted": flag(field(obj, "crafted")), "burned": burned,
                "custody": custody}
        self.normalize_gift(wire, "2000-01-01T00:00:00Z")
        return wire

    def normalize_catalog(self, wire, observed_at):
        closed(wire, "kind constructor_id hash gifts")
        self.check_id(wire["constructor_id"], "payments.starGifts")
        if wire["kind"] != "catalog" or not isinstance(wire["hash"], str) or not re.fullmatch(r"-?(?:0|[1-9][0-9]{0,9})", wire["hash"]) or str(integer(int(wire["hash"]), -(1 << 31), MAX_INT)) != wire["hash"] or not isinstance(wire["gifts"], list) or len(wire["gifts"]) > 10000:
            raise AdapterError()
        rows, seen = [], set()
        for gift in wire["gifts"]:
            original = None
            if isinstance(gift, dict) and "original" in gift:
                gift = gift.copy()
                original = gift.pop("original")
                closed(original, "document_id mime_type stars")
                decimal_id(original["document_id"])
                decimal_id(original["stars"])
                if text(original["mime_type"]) not in ("application/x-tgsticker", "image/webp", "video/webm"):
                    raise AdapterError()
            # Legacy recorded wires predate resale facts: accept the
            # closed set without them (values stay None/unavailable).
            if isinstance(gift, dict) and "availability_resale" not in gift and "resell_min_stars" not in gift:
                closed(gift, "constructor_id id title availability_total availability_remains")
                gift = {**gift, "availability_resale": None, "resell_min_stars": None}
            else:
                closed(gift, "constructor_id id title availability_total availability_remains availability_resale resell_min_stars")
            self.check_id(gift["constructor_id"], "starGift")
            gift_id = decimal_id(gift["id"])
            if gift_id in seen:
                raise AdapterError()
            seen.add(gift_id)
            total, remaining = gift["availability_total"], gift["availability_remains"]
            if total is not None:
                integer(total)
            if remaining is not None:
                integer(remaining)
            if total is not None and remaining is not None and remaining > total:
                raise AdapterError()
            resale, resale_min = gift["availability_resale"], gift["resell_min_stars"]
            if resale is not None:
                integer(resale, 0, (1 << 63) - 1)
            if resale_min is not None:
                integer(resale_min, 0, (1 << 63) - 1)
            rows.append({"gift_id": gift_id, "title": text(gift["title"], nullable=True),
                         "issued": None, "total": total,
                         "availability_resale": resale, "resell_min_stars": resale_min})
            if original is not None:
                rows[-1]["original"] = original
        return {**meta(observed_at), "hash": wire["hash"], "not_modified": False, "collections": rows}

    def normalize_gift(self, wire, observed_at):
        # Legacy recorded wires predate custody: accept the closed set
        # without it and derive below from burned/gift_address presence
        # (hosted is indistinguishable there and degrades to on_chain).
        if isinstance(wire, dict) and "custody" not in wire:
            closed(wire, "kind constructor_id id gift_id title slug num availability_issued availability_total gift_address attributes crafted burned")
            wire = {**wire, "custody": "burned" if wire.get("burned") is True else (
                "on_chain" if wire.get("gift_address") is not None else "in_telegram")}
        else:
            closed(wire, "kind constructor_id id gift_id title slug num availability_issued availability_total gift_address attributes crafted burned custody")
        self.check_id(wire["constructor_id"], "starGiftUnique")
        decimal_id(wire["id"])
        text(wire["title"])
        num = integer(wire["num"], 1)
        slug = wire["slug"]
        if wire["kind"] != "gift" or not isinstance(slug, str) or len(slug) > 256 or not re.fullmatch(r"[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*", slug) or slug.rsplit("-", 1)[1] != str(num) or integer(wire["availability_issued"]) > integer(wire["availability_total"]) or type(wire["crafted"]) is not bool or type(wire["burned"]) is not bool:
            raise AdapterError()
        # Custody must agree with the burned flag and gift_address presence
        # it was derived from; an inconsistent wire fails closed here too.
        custody = wire["custody"]
        if custody not in ("in_telegram", "hosted", "on_chain", "burned"):
            raise AdapterError()
        if wire["burned"] != (custody == "burned"):
            raise AdapterError()
        if custody in ("hosted", "on_chain") and wire["gift_address"] is None:
            raise AdapterError()
        if custody == "in_telegram" and wire["gift_address"] is not None:
            raise AdapterError()
        if not isinstance(wire["attributes"], list) or len(wire["attributes"]) != 3:
            raise AdapterError()
        attributes = {}
        for item in wire["attributes"]:
            if not isinstance(item, dict):
                raise AdapterError()
            kinds = {self.expected_id("starGiftAttribute" + kind.title()): kind for kind in ("model", "pattern", "backdrop")}
            type_id = item.get("constructor_id")
            if not isinstance(type_id, str):
                raise AdapterError()
            kind = kinds.get(type_id)
            if kind is None or kind in attributes:
                raise AdapterError()
            closed(item, "constructor_id name rarity backdrop_id colors" if kind == "backdrop" else "constructor_id name rarity document_id")
            rarity = item["rarity"]
            if not isinstance(rarity, dict):
                raise AdapterError()
            if rarity.get("constructor_id") == self.expected_id("starGiftAttributeRarity"):
                closed(rarity, "constructor_id permille")
                normalized_rarity = {"permille": integer(rarity["permille"], 0, 1000)}
            else:
                closed(rarity, "constructor_id tier")
                tier = rarity["tier"]
                if tier not in ("uncommon", "rare", "epic", "legendary"):
                    raise AdapterError()
                self.check_id(rarity["constructor_id"], "starGiftAttributeRarity" + tier.title())
                normalized_rarity = {"tier": tier}
            result = {"name": text(item["name"]), "rarity": normalized_rarity}
            if kind == "backdrop":
                closed(item["colors"], "center edge pattern text")
                result.update(backdrop_id=integer(item["backdrop_id"]),
                              colors={color: f"#{integer(value, 0, 0xffffff):06x}" for color, value in item["colors"].items()})
            else:
                result["document_id"] = decimal_id(item["document_id"])
            attributes[kind] = result
        # issued/total are the collection supply denominator carried by every
        # unique-gift object (plan 6.9): previously dropped here, which left
        # /v1/coverage denominators null forever. They stay explicit ints.
        return {**meta(observed_at), "gift_id": decimal_id(wire["gift_id"]), "slug": slug, "num": num,
                "nft_address": raw_address(wire["gift_address"]), "attributes": attributes,
                "crafted": wire["crafted"], "burned": wire["burned"], "custody": custody,
                "issued": integer(wire["availability_issued"]),
                "total": integer(wire["availability_total"])}

    def sanitize_listing(self, obj):
        """Extract resale price facts from a starGiftUnique object.

        Returns [] when the gift carries no resell_amount (not listed), or a
        single-element wire list describing ONE listing. A two-entry
        resell_amount (Stars + TON) is still one listing priced in both
        currencies: the primary price is TON when resale_ton_only,
        otherwise STARS when present (else the only entry); the other
        observed price rides along as currency_2/price_native_2.
        Amounts stay exact integers (Stars whole units — fractional
        nanostars fail closed; TON in nanotons). Duplicate-currency
        entries, >2 entries, unknown amount constructors and a
        resale_ton_only gift without a TON entry fail closed.
        Listed/changed times are not observable on the object; the
        normalize stage stamps them with observation time (first-seen
        semantics), never an invented listing creation time.
        """
        gift_wire = self.sanitize_gift(obj)
        if gift_wire["burned"]:
            raise AdapterError()
        amounts = field(obj, "resell_amount")
        if amounts is None:
            return []
        if not isinstance(amounts, list) or not 1 <= len(amounts) <= 2:
            raise AdapterError()
        parsed = {}
        constructor_ids = {}
        for entry in amounts:
            entry_name = type(entry).__name__
            if entry_name == "StarsAmount":
                constructor_ids["STARS"] = self.expect(entry, "starsAmount")
                amount = integer(field(entry, "amount"), -(1 << 62), (1 << 62))
                nanos = integer(field(entry, "nanos"), -999_999_999, 999_999_999)
                if nanos != 0 or amount < 1:
                    raise AdapterError()
                currency, price = "STARS", str(amount)
            elif entry_name == "StarsTonAmount":
                constructor_ids["GRAM"] = self.expect(entry, "starsTonAmount")
                amount = integer(field(entry, "amount"), -(1 << 62), (1 << 62))
                if amount < 1:
                    raise AdapterError()
                currency, price = "GRAM", str(amount)
            else:
                raise AdapterError()
            if currency in parsed:
                raise AdapterError()
            parsed[currency] = price
        ton_only = flag(getattr(obj, "resale_ton_only", None))
        if ton_only:
            if "GRAM" not in parsed:
                raise AdapterError()
            primary, secondary = "GRAM", "STARS"
        elif "STARS" in parsed:
            primary, secondary = "STARS", "GRAM"
        else:
            primary, secondary = "GRAM", "STARS"
        wire = {"kind": "listing", "constructor_id": gift_wire["constructor_id"],
                "amount_constructor_id": constructor_ids[primary],
                "gift_id": gift_wire["gift_id"],
                "slug": gift_wire["slug"], "num": gift_wire["num"], "market": "telegram",
                "currency": primary, "price_native": parsed[primary],
                "currency_2": secondary if secondary in parsed else None,
                "price_native_2": parsed.get(secondary),
                "amount_constructor_id_2": constructor_ids.get(secondary)}
        return [wire]

    def normalize_listing(self, wire, observed_at):
        # Legacy wires predate the secondary price: accept the closed set
        # without currency_2/price_native_2/amount_constructor_id_2.
        if isinstance(wire, dict) and "currency_2" not in wire:
            closed(wire, "kind constructor_id amount_constructor_id gift_id slug num market currency price_native")
            wire = {**wire, "currency_2": None, "price_native_2": None,
                    "amount_constructor_id_2": None}
        else:
            closed(wire, "kind constructor_id amount_constructor_id gift_id slug num market currency price_native currency_2 price_native_2 amount_constructor_id_2")
        if wire["kind"] != "listing" or wire["market"] != "telegram":
            raise AdapterError()
        self.check_id(wire["constructor_id"], "starGiftUnique")
        if wire["currency"] == "STARS":
            self.check_id(wire["amount_constructor_id"], "starsAmount")
        elif wire["currency"] == "GRAM":
            self.check_id(wire["amount_constructor_id"], "starsTonAmount")
        else:
            raise AdapterError()
        currency_2, price_2 = wire["currency_2"], wire["price_native_2"]
        if (currency_2 is None) != (price_2 is None):
            raise AdapterError()
        if currency_2 is not None:
            if currency_2 == wire["currency"]:
                raise AdapterError()
            if currency_2 == "STARS":
                self.check_id(wire["amount_constructor_id_2"], "starsAmount")
            elif currency_2 == "GRAM":
                self.check_id(wire["amount_constructor_id_2"], "starsTonAmount")
            else:
                raise AdapterError()
            if not isinstance(price_2, str) or not re.fullmatch(r"[1-9][0-9]{0,37}", price_2):
                raise AdapterError()
        num = integer(wire["num"], 1)
        slug = wire["slug"]
        if not isinstance(slug, str) or not re.fullmatch(r"[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*", slug) or slug.rsplit("-", 1)[1] != str(num):
            raise AdapterError()
        price = wire["price_native"]
        if not isinstance(price, str) or not re.fullmatch(r"[1-9][0-9]{0,37}", price):
            raise AdapterError()
        observation = meta(observed_at)
        return {**observation, "gift_id": decimal_id(wire["gift_id"]), "slug": slug, "num": num,
                "market": "telegram", "currency": wire["currency"], "price_native": price,
                "currency_2": currency_2, "price_native_2": price_2,
                "listed_at": observed_at, "price_changed_at": observed_at}
