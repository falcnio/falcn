"""Select public release-auction aggregates without touching bidder identities."""

import datetime as dt
import hashlib
import json

from .adapter import Adapter, AdapterError, ROOT, closed, decimal_id, field, identifier, integer, meta
from .values import date_string, minor, unix_date, wire_minor

PIN = ROOT / "api/upstream/telegram-auction-schema-pin.json"
MAX_LEVELS = 2000
MAX_ROUNDS = 1000


def vector(value, limit):
    if not isinstance(value, list) or len(value) > limit:
        raise AdapterError()
    return value


def stars(value):
    return {"currency": "STARS", "amount": wire_minor(value)}


class AuctionAdapter:
    def __init__(self):
        # A separate watched selection preserves all existing gift/value replay pins.
        self.adapter = Adapter(PIN)
        pin = self.adapter.pin
        encoded = json.dumps(pin["symbols"], sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()
        if pin["schema_version"] != 1 or pin["source_url"] != "https://core.telegram.org/schema/json" or hashlib.sha256(encoded).hexdigest() != pin["selection_sha256"]:
            raise AdapterError()

    def sanitize(self, obj, gift_id, requested_version=0):
        root_id = self.adapter.expect(obj, "payments.starGiftAuctionState")
        gift = field(obj, "gift")
        self.adapter.expect(gift, "starGift")
        if identifier(field(gift, "id")) != decimal_id(gift_id) or field(gift, "auction") is not True:
            raise AdapterError()
        state = field(obj, "state")
        name = type(state).__name__
        names = {"StarGiftAuctionState": "starGiftAuctionState",
                 "StarGiftAuctionStateFinished": "starGiftAuctionStateFinished",
                 "StarGiftAuctionStateNotModified": "starGiftAuctionStateNotModified"}
        if name not in names:
            raise AdapterError()
        selected = {"constructor_id": self.adapter.expect(state, names[name])}
        if name != "StarGiftAuctionStateNotModified":
            selected.update(start_date=unix_date(field(state, "start_date")), end_date=unix_date(field(state, "end_date")))
        if name == "StarGiftAuctionState":
            selected.update(version=field(state, "version"), min_bid_amount=minor(field(state, "min_bid_amount")),
                            next_round_at=integer(field(state, "next_round_at"), 1),
                            **{key: field(state, key) for key in ("last_gift_num", "gifts_left", "current_round", "total_rounds")})
            selected["bid_levels"] = [
                {"constructor_id": self.adapter.expect(level, "auctionBidLevel"),
                 "pos": field(level, "pos"), "amount": minor(field(level, "amount"))}
                for level in vector(field(state, "bid_levels"), MAX_LEVELS)]
            rounds = []
            for item in vector(field(state, "rounds"), MAX_ROUNDS):
                variant = type(item).__name__
                if variant not in ("StarGiftAuctionRound", "StarGiftAuctionRoundExtendable"):
                    raise AdapterError()
                entry = {"constructor_id": self.adapter.expect(item, variant[0].lower() + variant[1:]),
                         "num": field(item, "num"), "duration": field(item, "duration")}
                if variant == "StarGiftAuctionRoundExtendable":
                    entry.update(extend_top=field(item, "extend_top"), extend_window=field(item, "extend_window"))
                rounds.append(entry)
            selected["rounds"] = rounds
        elif name == "StarGiftAuctionStateFinished":
            selected.update(average_price=minor(field(state, "average_price")),
                            listed_count=field(state, "listed_count"), fragment_listed_count=field(state, "fragment_listed_count"))
        # Never read top_bidders, bid dates, user_state, users, chats, URLs or documents.
        wire = {"kind": "release_auction", "constructor_id": root_id, "gift_id": gift_id,
                "requested_version": integer(requested_version), "state": selected}
        self.normalize(wire, "2100-01-01T00:00:00Z")
        return wire

    def normalize(self, wire, observed_at):
        closed(wire, "kind constructor_id gift_id requested_version state")
        self.adapter.check_id(wire["constructor_id"], "payments.starGiftAuctionState")
        if wire["kind"] != "release_auction" or not isinstance(wire["state"], dict):
            raise AdapterError()
        requested = integer(wire["requested_version"])
        value = {**meta(observed_at), "gift_id": decimal_id(wire["gift_id"]), "requested_version": requested,
                 "state": None, "active": None, "finished": None}
        state = wire["state"]
        tag = state.get("constructor_id")
        if tag == self.adapter.expected_id("starGiftAuctionStateNotModified"):
            closed(state, "constructor_id")
            if requested == 0:
                raise AdapterError()
            # Control response only. It provides no new facts or freshness for a cached state.
            value["state"] = "not_modified"
            return value
        start, end = date_string(state.get("start_date")), date_string(state.get("end_date"))
        if start is None or end is None or state["start_date"] >= state["end_date"]:
            raise AdapterError()
        if tag == self.adapter.expected_id("starGiftAuctionStateFinished"):
            closed(state, "constructor_id start_date end_date average_price listed_count fragment_listed_count")
            if dt.datetime.fromisoformat(end.replace("Z", "+00:00")) > dt.datetime.fromisoformat(observed_at.replace("Z", "+00:00")):
                raise AdapterError()
            for key in ("listed_count", "fragment_listed_count"):
                if state[key] is not None:
                    integer(state[key])
            value.update(state="finished", finished={"start_at": start, "end_at": end, "average_price": stars(state["average_price"]),
                                                     "listed_count": state["listed_count"], "fragment_listed_count": state["fragment_listed_count"]})
            return value
        self.adapter.check_id(tag, "starGiftAuctionState")
        closed(state, "constructor_id version start_date end_date min_bid_amount bid_levels next_round_at last_gift_num gifts_left current_round total_rounds rounds")
        active = {"version": integer(state["version"], 1), "start_at": start, "end_at": end,
                  "min_bid": stars(state["min_bid_amount"]), "next_round_at": date_string(state["next_round_at"]),
                  "last_gift_num": integer(state["last_gift_num"]), "gifts_left": integer(state["gifts_left"]),
                  "current_round": integer(state["current_round"]), "total_rounds": integer(state["total_rounds"], 1),
                  "bid_levels": [], "rounds": []}
        if active["current_round"] > active["total_rounds"] or active["next_round_at"] is None:
            raise AdapterError()
        previous = 0
        for level in vector(state["bid_levels"], MAX_LEVELS):
            closed(level, "constructor_id pos amount")
            self.adapter.check_id(level["constructor_id"], "auctionBidLevel")
            pos = integer(level["pos"], previous + 1)
            active["bid_levels"].append({"position": pos, "amount": stars(level["amount"])})
            previous = pos
        previous = 0
        for item in vector(state["rounds"], MAX_ROUNDS):
            if not isinstance(item, dict):
                raise AdapterError()
            extendable = item.get("constructor_id") == self.adapter.expected_id("starGiftAuctionRoundExtendable")
            closed(item, "constructor_id num duration extend_top extend_window" if extendable else "constructor_id num duration")
            self.adapter.check_id(item["constructor_id"], "starGiftAuctionRoundExtendable" if extendable else "starGiftAuctionRound")
            num = integer(item["num"], previous + 1, active["total_rounds"])
            active["rounds"].append({"first_round": num, "duration_s": integer(item["duration"], 1),
                                     "extend_top": integer(item["extend_top"], 1) if extendable else None,
                                     "extend_window_s": integer(item["extend_window"], 1) if extendable else None})
            previous = num
        value.update(state="active_or_pending", active=active)
        return value
