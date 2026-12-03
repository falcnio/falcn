"""Exact, localized Telegram value-info facts; no FX assumptions or private fields."""

import datetime as dt
import hashlib
import json
import re

from .adapter import Adapter, AdapterError, ROOT, closed, decimal_id, field, flag, integer, meta

MAX_LONG = (1 << 63) - 1


def minor(value, nullable=False):
    if nullable and value is None:
        return None
    return str(integer(value, 0, MAX_LONG))


def wire_minor(value, nullable=False):
    if nullable and value is None:
        return None
    if not isinstance(value, str) or not re.fullmatch(r"0|[1-9][0-9]{0,18}", value):
        raise AdapterError()
    integer(int(value), 0, MAX_LONG)
    return value


def unix_date(value):
    if value is None:
        return None
    if not isinstance(value, dt.datetime) or value.tzinfo is None:
        raise AdapterError()
    stamp = int(value.timestamp())
    if value.microsecond != 0:
        raise AdapterError()
    return integer(stamp, 1, 2147483647)


def date_string(value):
    if value is None:
        return None
    return dt.datetime.fromtimestamp(integer(value, 1, 2147483647), dt.UTC).isoformat().replace("+00:00", "Z")


class ValueAdapter:
    def __init__(self, adapter=None):
        self.adapter = adapter or Adapter()
        pin = json.loads((ROOT / "libs/money/telegram-fiat-currencies.json").read_text(encoding="utf-8"))
        exponents = pin["exponents"]
        encoded = json.dumps(exponents, sort_keys=True, separators=(",", ":")).encode()
        if pin["schema_version"] != 1 or pin["source_url"] != "https://core.telegram.org/bots/payments/currencies.json" or hashlib.sha256(encoded).hexdigest() != pin["exponents_sha256"] or any(not re.fullmatch(r"[A-Z]{3}", code) or type(scale) is not int or not 0 <= scale <= 9 for code, scale in exponents.items()):
            raise AdapterError()
        self.exponents = exponents
        self.registry_hash = pin["exponents_sha256"]

    def fiat(self, currency, value):
        if value is None:
            return None
        wire_minor(value)
        scale = self.exponents.get(currency)
        decimal = None
        if scale is not None:
            digits = value.rjust(scale + 1, "0")
            decimal = digits[:-scale] + "." + digits[-scale:] if scale else digits
        return {"currency": currency, "minor_units": value, "exponent": scale, "decimal": decimal}

    def sanitize(self, obj, gift_id, slug):
        wire = {"kind": "value_info", "constructor_id": self.adapter.expect(obj, "payments.uniqueStarGiftValueInfo"),
                "gift_id": decimal_id(gift_id), "slug": slug, "currency": field(obj, "currency"),
                "value": minor(field(obj, "value")), "initial_sale_stars": minor(field(obj, "initial_sale_stars")),
                "initial_sale_price": minor(field(obj, "initial_sale_price")),
                "initial_sale_date": unix_date(field(obj, "initial_sale_date")),
                "last_sale_price": minor(field(obj, "last_sale_price"), nullable=True),
                "last_sale_date": unix_date(field(obj, "last_sale_date")),
                "floor_price": minor(field(obj, "floor_price"), nullable=True),
                "average_price": minor(field(obj, "average_price"), nullable=True),
                "listed_count": field(obj, "listed_count"), "fragment_listed_count": field(obj, "fragment_listed_count"),
                "last_sale_on_fragment": flag(field(obj, "last_sale_on_fragment")),
                "value_is_average": flag(field(obj, "value_is_average"))}
        self.normalize(wire, "2100-01-01T00:00:00Z")
        return wire

    def normalize(self, wire, observed_at):
        closed(wire, "kind constructor_id gift_id slug currency value initial_sale_stars initial_sale_price initial_sale_date last_sale_price last_sale_date floor_price average_price listed_count fragment_listed_count last_sale_on_fragment value_is_average")
        self.adapter.check_id(wire["constructor_id"], "payments.uniqueStarGiftValueInfo")
        currency, slug = wire["currency"], wire["slug"]
        if wire["kind"] != "value_info" or not isinstance(currency, str) or not re.fullmatch(r"[A-Z]{3}", currency) or not isinstance(slug, str) or len(slug) > 256 or not re.fullmatch(r"[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*", slug):
            raise AdapterError()
        integer(int(slug.rsplit("-", 1)[1]), 1)
        for key in ["listed_count", "fragment_listed_count"]:
            if wire[key] is not None:
                integer(wire[key])
        if type(wire["last_sale_on_fragment"]) is not bool or type(wire["value_is_average"]) is not bool:
            raise AdapterError()
        observed = meta(observed_at)
        initial_at, last_at = date_string(wire["initial_sale_date"]), date_string(wire["last_sale_date"])
        for value in [initial_at, last_at]:
            if value is not None and dt.datetime.fromisoformat(value.replace("Z", "+00:00")) > dt.datetime.fromisoformat(observed_at.replace("Z", "+00:00")):
                raise AdapterError()
        return {**observed, "gift_id": decimal_id(wire["gift_id"]), "slug": slug,
                "estimate": self.fiat(currency, wire_minor(wire["value"])),
                "initial_stars": {"currency": "STARS", "amount": wire_minor(wire["initial_sale_stars"])},
                "initial_price": self.fiat(currency, wire_minor(wire["initial_sale_price"])), "initial_sale_at": initial_at,
                "last_price": self.fiat(currency, wire_minor(wire["last_sale_price"], nullable=True)), "last_sale_at": last_at,
                "floor": self.fiat(currency, wire_minor(wire["floor_price"], nullable=True)),
                "average": self.fiat(currency, wire_minor(wire["average_price"], nullable=True)),
                "listed_count": wire["listed_count"], "fragment_listed_count": wire["fragment_listed_count"],
                "last_sale_on_fragment": wire["last_sale_on_fragment"], "value_is_average": wire["value_is_average"]}
