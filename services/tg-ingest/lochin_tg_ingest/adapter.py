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
            rows.append({"constructor_id": constructor_id, "id": identifier(field(gift, "id")),
                         "title": text(field(gift, "title"), nullable=True),
                         "availability_total": None if total is None else integer(total),
                         "availability_remains": None if remaining is None else integer(remaining)})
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
        wire = {"kind": "gift", "constructor_id": constructor_id, "id": identifier(field(obj, "id")),
                "gift_id": identifier(field(obj, "gift_id")), "title": text(field(obj, "title")),
                "slug": field(obj, "slug"), "num": integer(field(obj, "num"), 1),
                "availability_issued": integer(field(obj, "availability_issued")),
                "availability_total": integer(field(obj, "availability_total")),
                "gift_address": field(obj, "gift_address"), "attributes": selected,
                "crafted": flag(field(obj, "crafted")), "burned": flag(field(obj, "burned"))}
        self.normalize_gift(wire, "2000-01-01T00:00:00Z")
        return wire

    def normalize_catalog(self, wire, observed_at):
        closed(wire, "kind constructor_id hash gifts")
        self.check_id(wire["constructor_id"], "payments.starGifts")
        if wire["kind"] != "catalog" or not isinstance(wire["hash"], str) or not re.fullmatch(r"-?(?:0|[1-9][0-9]{0,9})", wire["hash"]) or str(integer(int(wire["hash"]), -(1 << 31), MAX_INT)) != wire["hash"] or not isinstance(wire["gifts"], list) or len(wire["gifts"]) > 10000:
            raise AdapterError()
        rows, seen = [], set()
        for gift in wire["gifts"]:
            closed(gift, "constructor_id id title availability_total availability_remains")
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
            rows.append({"gift_id": gift_id, "title": text(gift["title"], nullable=True),
                         "issued": None, "total": total})
        return {**meta(observed_at), "hash": wire["hash"], "not_modified": False, "collections": rows}

    def normalize_gift(self, wire, observed_at):
        closed(wire, "kind constructor_id id gift_id title slug num availability_issued availability_total gift_address attributes crafted burned")
        self.check_id(wire["constructor_id"], "starGiftUnique")
        decimal_id(wire["id"])
        text(wire["title"])
        num = integer(wire["num"], 1)
        slug = wire["slug"]
        if wire["kind"] != "gift" or not isinstance(slug, str) or len(slug) > 256 or not re.fullmatch(r"[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*", slug) or slug.rsplit("-", 1)[1] != str(num) or integer(wire["availability_issued"]) > integer(wire["availability_total"]) or type(wire["crafted"]) is not bool or type(wire["burned"]) is not bool:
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
        return {**meta(observed_at), "gift_id": decimal_id(wire["gift_id"]), "slug": slug, "num": num,
                "nft_address": raw_address(wire["gift_address"]), "attributes": attributes,
                "crafted": wire["crafted"], "burned": wire["burned"]}

    def sanitize_listing(self, obj):
        """Extract resale price facts from a starGiftUnique object.

        Returns [] when the gift carries no resell_amount (None or an empty
        list: not listed), or a single-element wire list. Currency is
        determined by the amount constructor type: starsAmount -> STARS
        (whole stars only; fractional nanostars fail closed),
        starsTonAmount -> GRAM (nano-GRAM integer).

        Live resale gifts carry TWO resell_amount entries on every gift --
        one StarsAmount and one StarsTonAmount expressing the same offer
        in both currencies (dual representation, not two offers; observed
        server-side 2026-12-12 at a consistent ~51 STARS/TON ratio). When
        both types are present (one each), StarsAmount is preferred
        deterministically as the STARS wire; entry order is never used.

        Validation precedes preference: every entry is fully validated
        first (constructor id via expect(), integer amount range,
        amount >= 1, and nanos == 0 for StarsAmount), including the
        non-chosen entry, so a corrupt dual still fails closed rather
        than silently passing on the chosen entry alone. Duplicate entries
        of the same type (2x StarsAmount or 2x StarsTonAmount) are
        ambiguous and fail closed, as does any unknown entry type.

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
        if not isinstance(amounts, list):
            raise AdapterError()
        if len(amounts) == 0:
            return []

        def validated_stars(entry):
            amount_id = self.expect(entry, "starsAmount")
            amount = integer(field(entry, "amount"), -(1 << 62), (1 << 62))
            nanos = integer(field(entry, "nanos"), -999_999_999, 999_999_999)
            if nanos != 0 or amount < 1:
                raise AdapterError()
            return amount_id, amount

        def validated_ton(entry):
            amount_id = self.expect(entry, "starsTonAmount")
            amount = integer(field(entry, "amount"), -(1 << 62), (1 << 62))
            if amount < 1:
                raise AdapterError()
            return amount_id, amount

        stars_entries, ton_entries = [], []
        for entry in amounts:
            entry_name = type(entry).__name__
            if entry_name == "StarsAmount":
                stars_entries.append(entry)
            elif entry_name == "StarsTonAmount":
                ton_entries.append(entry)
            else:
                raise AdapterError()
        if len(stars_entries) > 1 or len(ton_entries) > 1:
            raise AdapterError()
        # Validation-before-preference: validate every entry (chosen and
        # non-chosen alike) before selecting the wire currency.
        stars_validated = [validated_stars(entry) for entry in stars_entries]
        ton_validated = [validated_ton(entry) for entry in ton_entries]
        if stars_validated:
            amount_id, amount = stars_validated[0]
            currency = "STARS"
        else:
            amount_id, amount = ton_validated[0]
            currency = "GRAM"
        wire = {"kind": "listing", "constructor_id": gift_wire["constructor_id"],
                "amount_constructor_id": amount_id, "gift_id": gift_wire["gift_id"],
                "slug": gift_wire["slug"], "num": gift_wire["num"], "market": "telegram",
                "currency": currency, "price_native": str(amount)}
        return [wire]

    def normalize_listing(self, wire, observed_at):
        closed(wire, "kind constructor_id amount_constructor_id gift_id slug num market currency price_native")
        if wire["kind"] != "listing" or wire["market"] != "telegram":
            raise AdapterError()
        self.check_id(wire["constructor_id"], "starGiftUnique")
        if wire["currency"] == "STARS":
            self.check_id(wire["amount_constructor_id"], "starsAmount")
        elif wire["currency"] == "GRAM":
            self.check_id(wire["amount_constructor_id"], "starsTonAmount")
        else:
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
                "listed_at": observed_at, "price_changed_at": observed_at}
