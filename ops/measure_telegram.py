"""Opt-in, bounded Spike A experiment; retain aggregate timings, never TL payloads."""

import argparse
import asyncio
import datetime as dt
import json
import math
import os
from pathlib import Path
import platform
import sys
import time

import probe_sources as probe

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
from lochin_tg_ingest.adapter import Adapter, AdapterError
from lochin_tg_ingest.values import ValueAdapter

METHODS = ("payments.getStarGifts", "payments.getResaleStarGifts",
           "payments.getUniqueStarGift", "payments.getUniqueStarGiftValueInfo")
SCHEMA = ROOT / "api/schemas/telegram-measurement.schema.json"
MAX_REPORT_BYTES = 65536
AUTH_ERRORS = {"session_not_authorized", "session_revoked", "session_expired", "account_unavailable", "phone_number_banned"}


def utc_now():
    return dt.datetime.now(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


class Stop(Exception):
    def __init__(self, outcome, code, wait=None):
        self.outcome, self.code, self.wait = outcome, code, wait


def failure(error):
    from telethon import errors
    seconds = probe.telegram_wait_seconds(error, errors)
    if seconds is not None:
        return Stop("flood_wait", "flood_wait", seconds)
    if isinstance(error, errors.RPCError):
        code = probe.RPC_FAILURES.get(type(error).__name__, "telegram_rpc_error")
        return Stop("auth_quarantined" if code in AUTH_ERRORS else "unavailable", code)
    if isinstance(error, asyncio.TimeoutError):
        return Stop("unavailable", "timeout")
    if isinstance(error, OSError):
        return Stop("unavailable", "connection_failed")
    if isinstance(error, AdapterError):
        return Stop("unavailable", "unsupported_or_invalid_observation")
    return Stop("unavailable", "unsupported_client_response")


def config(rates=(1, 3), samples=20, duration=180):
    rates = list(rates)
    if (not 1 <= len(rates) <= 3 or any(type(rate) is not int or not 1 <= rate <= 3 for rate in rates)
            or rates != sorted(set(rates)) or type(samples) is not int or not 2 <= samples <= 20
            or type(duration) is not int or not 10 <= duration <= 300):
        raise ValueError("Invalid bounded measurement configuration")
    return {"rates_rps": rates, "samples_per_method": samples, "max_measurement_seconds": duration,
            "request_timeout_seconds": 15, "max_source_calls": 2 + 4 * len(rates) * samples}


def percentiles(values):
    ordered = sorted(values)
    return {key: round(ordered[math.ceil(q * len(ordered)) - 1], 3) if ordered else None
            for key, q in (("p50", .5), ("p95", .95), ("p99", .99), ("max", 1))}


class Measurement:
    def __init__(self, settings, clock=time.perf_counter, sleep=asyncio.sleep):
        self.settings, self.clock, self.sleep = settings, clock, sleep
        self.adapter = Adapter()
        self.values = ValueAdapter(self.adapter)
        self.deadline = None
        self.last_start = None
        self.source_calls = 0
        self.active_method = None
        self.stop = None
        self.rows = []
        for rate in settings["rates_rps"]:
            for method in METHODS:
                self.rows.append({"method": method, "target_rps": rate, "attempts": 0, "successes": 0,
                                  "errors": 0, "elapsed_seconds": None, "achieved_start_rps": None,
                                  "successes_per_second": None, "success_latency_ms": percentiles([]),
                                  "flood_wait_seconds": 0, "termination": "not_run"})
        self.discovery = {"catalog_attempts": 0, "resale_attempts": 0,
                          "catalog_elapsed_ms": None, "resale_elapsed_ms": None}
        self.started_at = utc_now()
        self.measurement_seconds = None

    async def pace(self, rate):
        next_start = self.last_start + 1 / rate if self.last_start is not None else self.clock()
        while True:
            now = self.clock()
            if now >= self.deadline or next_start >= self.deadline:
                raise Stop("deadline", "measurement_deadline")
            delay = next_start - now
            if delay <= 0:
                break
            # Event-loop timers can wake early. Recheck the high-resolution
            # monotonic clock rather than treating one sleep as the rate gate.
            await self.sleep(delay)
        if self.source_calls >= self.settings["max_source_calls"]:
            raise Stop("deadline", "source_call_cap")
        self.last_start = self.clock()

    async def request(self, client, method, request, validate, rate, row=None, starts=None, latencies=None):
        self.active_method = method
        await self.pace(rate)
        self.source_calls += 1
        if row is not None:
            row["attempts"] += 1
            starts.append(self.last_start)
        else:
            self.discovery["resale_attempts"] += 1
        started = self.clock()
        remaining = self.deadline - started
        try:
            response = await asyncio.wait_for(client(request), min(remaining, self.settings["request_timeout_seconds"]))
            elapsed_ms = (self.clock() - started) * 1000
            result = validate(response)
        except Exception as error:
            stop = failure(error)
            if isinstance(error, asyncio.TimeoutError) and self.clock() >= self.deadline:
                stop = Stop("deadline", "measurement_deadline")
            if row is not None:
                row["errors"] += 1
                row["flood_wait_seconds"] = stop.wait or 0
            raise stop from None
        if row is not None:
            row["successes"] += 1
            latencies.append(elapsed_ms)
        else:
            self.discovery["resale_elapsed_ms"] = round(elapsed_ms, 3)
        return result

    def resale_gift(self, response, gift_id):
        self.adapter.expect(response, "payments.resaleStarGifts")
        if not isinstance(response.gifts, list) or len(response.gifts) != 1:
            raise AdapterError()
        wire = self.adapter.sanitize_gift(response.gifts[0])
        self.adapter.normalize_gift(wire, utc_now())
        if wire["gift_id"] != gift_id:
            raise AdapterError()
        return wire

    async def __call__(self, client, catalog):
        from telethon import functions
        started = self.clock()
        self.deadline = started + self.settings["max_measurement_seconds"]
        # The shared login helper already made one catalog read. Pace discovery after it.
        self.last_start = started
        self.source_calls = 1
        self.discovery["catalog_attempts"] = 1
        self.active_method = METHODS[0]
        try:
            wire = self.adapter.sanitize_catalog(catalog)
            catalog_hash = int(wire["hash"])
            catalog_ids = {gift["id"] for gift in wire["gifts"]}
            candidate = next((gift for gift in catalog.gifts if type(getattr(gift, "availability_resale", None)) is int
                              and gift.availability_resale > 0), None)
            if candidate is None or str(candidate.id) not in catalog_ids:
                raise AdapterError()
            gift_id = str(candidate.id)
            gift = await self.request(client, METHODS[1], functions.payments.GetResaleStarGiftsRequest(
                gift_id=int(gift_id), offset="", limit=1, attributes_hash=0),
                lambda response: self.resale_gift(response, gift_id), 1)
            identity = tuple(gift[key] for key in ("id", "gift_id", "slug", "num"))
            slug = gift["slug"]

            def validate_catalog(response):
                nonlocal catalog_hash
                if type(response).__name__ == "StarGiftsNotModified":
                    self.adapter.expect(response, "payments.starGiftsNotModified")
                else:
                    catalog_hash = int(self.adapter.sanitize_catalog(response)["hash"])

            def validate_detail(response):
                self.adapter.expect(response, "payments.uniqueStarGift")
                value = self.adapter.sanitize_gift(response.gift)
                self.adapter.normalize_gift(value, utc_now())
                if tuple(value[key] for key in ("id", "gift_id", "slug", "num")) != identity:
                    raise AdapterError()

            profiles = (
                (lambda: functions.payments.GetStarGiftsRequest(hash=catalog_hash), validate_catalog),
                (lambda: functions.payments.GetResaleStarGiftsRequest(gift_id=int(gift_id), offset="", limit=1,
                                                                      attributes_hash=0),
                 lambda response: self.resale_gift(response, gift_id)),
                (lambda: functions.payments.GetUniqueStarGiftRequest(slug=slug), validate_detail),
                (lambda: functions.payments.GetUniqueStarGiftValueInfoRequest(slug=slug),
                 lambda response: self.values.normalize(self.values.sanitize(response, gift_id, slug), utc_now())),
            )
            for index, row in enumerate(self.rows):
                request, validate = profiles[index % 4]
                starts, latencies = [], []
                row_started = self.clock()
                try:
                    for _ in range(self.settings["samples_per_method"]):
                        await self.request(client, row["method"], request(), validate, row["target_rps"], row, starts, latencies)
                    row["termination"] = "completed"
                except Stop as stop:
                    row["termination"] = stop.outcome
                    raise
                finally:
                    elapsed = self.clock() - row_started
                    row["elapsed_seconds"] = round(elapsed, 6)
                    row["successes_per_second"] = round(row["successes"] / elapsed, 6) if elapsed > 0 else None
                    row["achieved_start_rps"] = round((len(starts) - 1) / (starts[-1] - starts[0]), 6) if len(starts) > 1 else None
                    row["success_latency_ms"] = percentiles(latencies)
        except Stop as stop:
            self.stop = stop
        except Exception as error:
            self.stop = failure(error)
        finally:
            self.measurement_seconds = round(self.clock() - started, 6)
        return {"status": "unavailable" if self.stop else "connected"}

    def report(self, connection):
        from telethon.tl.alltlobjects import LAYER
        self.discovery["catalog_attempts"] = connection.get("catalog_request_count", 0)
        self.discovery["catalog_elapsed_ms"] = connection.get("elapsed_ms")
        stop = self.stop
        if stop is None and connection["status"] != "connected":
            code = connection.get("error_code", "unsupported_client_response")
            outcome = "auth_quarantined" if code in AUTH_ERRORS else "flood_wait" if connection["status"] == "flood_wait" else "unavailable"
            stop = Stop(outcome, code, connection.get("wait_seconds"))
            if connection.get("stage") == "catalog" and self.discovery["catalog_attempts"]:
                self.active_method = METHODS[0]
        return {"schema_version": 1, "provider": "telegram", "scope": "bounded_single_session_measurement",
                "started_at": self.started_at, "finished_at": utc_now(), "client_layer": LAYER,
                "schema_selection_sha256": self.adapter.pin["selection_sha256"], "fiat_registry_sha256": self.values.registry_hash,
                "machine": {"os": platform.system(), "architecture": platform.machine(), "logical_cpus": os.cpu_count()},
                "config": self.settings, "session_count": 1, "session_storage": "memory_only", "logout": connection["logout"],
                "workload": {"catalog": "conditional_hash", "resale_limit": 1, "resale_offset": "first_page",
                             "resale_attributes_hash": 0, "collection_count": 1 if self.discovery["resale_attempts"] else 0,
                             "item_count": 1 if self.discovery["resale_elapsed_ms"] is not None else 0},
                "outcome": stop.outcome if stop else "completed", "error_code": stop.code if stop else None,
                "stop_method": self.active_method if stop else None, "wait_seconds": stop.wait if stop else None,
                "measurement_seconds": self.measurement_seconds, "discovery": self.discovery, "measurements": self.rows,
                "source_calls": self.discovery["catalog_attempts"] + self.discovery["resale_attempts"] + sum(row["attempts"] for row in self.rows),
                "percentile_definition": "nearest_rank_successful_rpc_duration",
                "safe_rate_rps": None, "required_session_count": None, "spike_a_complete": False}


def validate_report(report):
    from jsonschema import Draft202012Validator, FormatChecker
    Draft202012Validator(json.loads(SCHEMA.read_text(encoding="utf-8")), format_checker=FormatChecker()).validate(report)
    settings = report["config"]
    if config(settings["rates_rps"], settings["samples_per_method"], settings["max_measurement_seconds"]) != settings:
        raise ValueError()
    expected = [(rate, method) for rate in settings["rates_rps"] for method in METHODS]
    rows = report["measurements"]
    if [(row["target_rps"], row["method"]) for row in rows] != expected:
        raise ValueError()
    adapter = Adapter()
    if (report["schema_selection_sha256"] != adapter.pin["selection_sha256"]
            or report["fiat_registry_sha256"] != ValueAdapter(adapter).registry_hash
            or report["finished_at"] < report["started_at"]):
        raise ValueError()
    if (report["outcome"] == "completed") != (report["error_code"] is None):
        raise ValueError()
    if (report["outcome"] == "flood_wait") != (report["wait_seconds"] is not None):
        raise ValueError()
    count = report["discovery"]["catalog_attempts"] + report["discovery"]["resale_attempts"]
    halted = False
    for row in rows:
        if row["attempts"] != row["successes"] + row["errors"] or row["attempts"] > settings["samples_per_method"]:
            raise ValueError()
        timings = list(row["success_latency_ms"].values())
        if any((value is None) != (row["successes"] == 0) for value in timings):
            raise ValueError()
        ordered = [row["success_latency_ms"][key] for key in ("p50", "p95", "p99", "max")]
        if row["successes"] and ordered != sorted(ordered):
            raise ValueError()
        if row["achieved_start_rps"] is not None and (row["attempts"] < 2 or row["achieved_start_rps"] > row["target_rps"] + .000001):
            raise ValueError()
        if row["termination"] == "not_run":
            if row["attempts"] or row["elapsed_seconds"] is not None or row["successes_per_second"] is not None:
                raise ValueError()
        elif halted:
            raise ValueError()
        if row["termination"] not in ("completed", "not_run"):
            halted = True
        if row["termination"] == "completed" and (row["successes"] != settings["samples_per_method"] or row["errors"]):
            raise ValueError()
        if row["flood_wait_seconds"] and row["termination"] != "flood_wait":
            raise ValueError()
        count += row["attempts"]
    if count != report["source_calls"] or count > settings["max_source_calls"]:
        raise ValueError()
    if report["outcome"] == "completed" and any(row["termination"] != "completed" or row["successes"] != settings["samples_per_method"] for row in rows):
        raise ValueError()


def load_report(path):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError()
            result[key] = value
        return result
    with Path(path).open("rb") as stream:
        data = stream.read(MAX_REPORT_BYTES + 1)
    if len(data) > MAX_REPORT_BYTES:
        raise ValueError()
    report = json.loads(data, object_pairs_hook=unique, parse_constant=lambda _: (_ for _ in ()).throw(ValueError()))
    validate_report(report)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--credentials", type=Path, default=probe.default_credentials())
    parser.add_argument("--output", type=Path, help="New aggregate report; no item facts or identities")
    parser.add_argument("--check", type=Path, help="Validate an aggregate report offline")
    parser.add_argument("--rates", default="1,3", help="Increasing rates from 1 to 3 requests/s; default 1,3")
    parser.add_argument("--samples", type=int, default=20, help="2 to 20 calls per method and rate")
    parser.add_argument("--duration", type=int, default=180, help="10 to 300 seconds after initial catalog discovery; excludes login/logout")
    args = parser.parse_args()
    try:
        if args.check:
            report = load_report(args.check)
            result = {"status": "validated", "outcome": report["outcome"], "source_calls": report["source_calls"]}
        else:
            settings = config(tuple(int(rate) for rate in args.rates.split(",")), args.samples, args.duration)
            if (args.output is None or args.output.exists() or args.output.resolve() == args.credentials.resolve()
                    or args.output.resolve().is_relative_to(ROOT / "api") or args.output.resolve().is_relative_to(ROOT / "ops")):
                parser.error("Choose a new aggregate --output file outside api/ and ops/")
            runner = Measurement(settings)
            connection = asyncio.run(probe.probe_telegram(probe.load_credentials(args.credentials), after_catalog=runner))
            report = runner.report(connection)
            validate_report(report)
            data = (json.dumps(report, indent=2, allow_nan=False) + "\n").encode("utf-8")
            if len(data) > MAX_REPORT_BYTES:
                raise ValueError()
            args.output.parent.mkdir(parents=True, exist_ok=True)
            with args.output.open("xb") as stream:
                stream.write(data)
            result = {"status": "recorded", "outcome": report["outcome"], "source_calls": report["source_calls"],
                      "logout": report["logout"], "wait_seconds": report["wait_seconds"], "report_written": True,
                      "spike_a_complete": False}
    except (KeyboardInterrupt, EOFError):
        result = {"status": "cancelled", "raw_payload_retained": False}
    except Exception:
        # Validation, SDK and filesystem exception text can contain private input.
        result = {"status": "unavailable", "error_code": "invalid_or_unavailable_measurement", "raw_payload_retained": False}
    print(json.dumps(result, indent=2))
    return 0 if result["status"] == "validated" or result.get("outcome") == "completed" else 2


if __name__ == "__main__":
    sys.exit(main())
