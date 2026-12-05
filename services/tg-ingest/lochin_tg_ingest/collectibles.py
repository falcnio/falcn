"""Selected Fragment purchase facts, without profile links, owners or URLs."""

import datetime as dt
import re

from .adapter import Adapter, AdapterError, closed, field, integer, meta
from .values import ValueAdapter, date_string, minor, unix_date, wire_minor


def collectible_value(kind, value):
    if not isinstance(value, str):
        raise AdapterError()
    if kind == "username":
        value = value.removeprefix("@")
        if not re.fullmatch(r"[A-Za-z0-9_]{1,32}", value):
            raise AdapterError()
        return value.lower()
    if kind == "number":
        value = value.removeprefix("+")
        if len(value) > 32 or not re.fullmatch(r"888[0-9]+", value):
            raise AdapterError()
        return value
    raise AdapterError()


class CollectibleAdapter:
    def __init__(self, adapter=None):
        self.adapter = adapter or Adapter()
        self.values = ValueAdapter(self.adapter)

    def sanitize(self, request, response):
        # The response does not echo an identifier. Keep the exact request's
        # collectible as local context, never infer identity from its URL.
        method = self.adapter.pin["symbols"]["method:fragment.getCollectibleInfo"]
        if type(request).__name__ != "GetCollectibleInfoRequest" or f"{integer(field(request, 'CONSTRUCTOR_ID'), 0, (1 << 32) - 1):08x}" != method["id"]:
            raise AdapterError()
        target = field(request, "collectible")
        if type(target).__name__ == "InputCollectibleUsername":
            kind, name, symbol = "username", "username", "inputCollectibleUsername"
        elif type(target).__name__ == "InputCollectiblePhone":
            kind, name, symbol = "number", "phone", "inputCollectiblePhone"
        else:
            raise AdapterError()
        context = {"asset_type": kind, "value": collectible_value(kind, field(target, name)),
                   "constructor_id": self.adapter.expect(target, symbol)}
        wire = {"kind": "collectible_info", "constructor_id": self.adapter.expect(response, "fragment.collectibleInfo"),
                "collectible": context, "purchase_date": unix_date(field(response, "purchase_date")),
                "currency": field(response, "currency"), "amount": minor(field(response, "amount")),
                "crypto_currency": field(response, "crypto_currency"), "crypto_amount": minor(field(response, "crypto_amount"))}
        # Deliberately never read response.url or any SDK/profile serialization.
        self.normalize(wire, "2100-01-01T00:00:00Z")
        return wire

    def normalize(self, wire, observed_at):
        closed(wire, "kind constructor_id collectible purchase_date currency amount crypto_currency crypto_amount")
        self.adapter.check_id(wire["constructor_id"], "fragment.collectibleInfo")
        target = wire["collectible"]
        closed(target, "asset_type value constructor_id")
        kind = target["asset_type"]
        value = collectible_value(kind, target["value"])
        symbol = "inputCollectibleUsername" if kind == "username" else "inputCollectiblePhone"
        self.adapter.check_id(target["constructor_id"], symbol)
        currency, crypto_currency = wire["currency"], wire["crypto_currency"]
        if wire["kind"] != "collectible_info" or target["value"] != value or not isinstance(currency, str) or not re.fullmatch(r"[A-Z]{3}", currency) or not isinstance(crypto_currency, str) or not re.fullmatch(r"[A-Z][A-Z0-9]{0,15}", crypto_currency):
            raise AdapterError()
        observed = meta(observed_at)
        purchased_at = date_string(integer(wire["purchase_date"], 1))
        if dt.datetime.fromisoformat(purchased_at.replace("Z", "+00:00")) > dt.datetime.fromisoformat(observed_at.replace("Z", "+00:00")):
            raise AdapterError()
        return {**observed, "asset_type": kind, "value": value, "purchased_at": purchased_at,
                "fiat_price": self.values.fiat(currency, wire_minor(wire["amount"])),
                # This method supplies smallest units but no crypto exponent.
                # Preserve even TON verbatim until a separate unit gate passes.
                "crypto_price": {"currency": crypto_currency, "minor_units": wire_minor(wire["crypto_amount"]),
                                 "exponent": None, "decimal": None}}
