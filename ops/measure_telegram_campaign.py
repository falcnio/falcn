"""Opt-in Spike A campaign: mixed public reads, aggregate evidence, first-error stop."""

import argparse
import asyncio
import datetime as dt
import json
import os
from pathlib import Path
import platform
import sys
import time

import measure_telegram as baseline

ROOT = baseline.ROOT
SCHEMA = ROOT / "api/schemas/telegram-campaign.schema.json"
MAX_REPORT_BYTES = 131072
METHODS = baseline.METHODS


def config(rates=(1,), stage_seconds=600, collections=5, items_per_collection=2, resale_limit=100):
    rates = list(rates)
    if (not 1 <= len(rates) <= 3 or any(type(v) is not int or not 1 <= v <= 3 for v in rates)
            or rates != sorted(set(rates)) or type(stage_seconds) is not int
            or not 60 <= stage_seconds <= 1800 or len(rates) * stage_seconds > 3600
            or type(collections) is not int or not 2 <= collections <= 10
            or type(items_per_collection) is not int or not 2 <= items_per_collection <= 10
            or type(resale_limit) is not int or not items_per_collection <= resale_limit <= 100):
        raise ValueError()
    return {"rates_rps": rates, "stage_seconds": stage_seconds, "collection_count": collections,
            "items_per_collection": items_per_collection, "resale_limit": resale_limit,
            "request_timeout_seconds": 15,
            "max_source_calls": 1 + collections + sum(rate * stage_seconds for rate in rates),
            "max_callback_seconds": collections * 16 + len(rates) * (stage_seconds + 16)}


def empty_row(method):
    return {"method": method, "attempts": 0, "successes": 0, "errors": 0,
            "first_start_seconds": None, "last_start_seconds": None,
            "success_latency_ms": baseline.percentiles([])}


class WindowFinished(Exception):
    pass


class Campaign(baseline.Measurement):
    def __init__(self, settings, clock=time.perf_counter, sleep=asyncio.sleep):
        # Reuse the existing high-resolution, rechecking shared pacing gate.
        super().__init__(settings, clock, sleep)
        self.settings = settings
        self.stages = [{"target_rps": rate, "elapsed_seconds": None, "termination": "not_run",
                        "attempts": 0, "achieved_start_rps": None, "minimum_start_gap_seconds": None,
                        "measurements": [empty_row(method) for method in METHODS]}
                       for rate in settings["rates_rps"]]
        self.discovery = {"catalog_attempts": 0, "resale_attempts": 0, "resale_successes": 0}
        self.collection_count = self.item_count = 0
        self.resale_min = self.resale_max = None
        self.catalog_modes = {"full_attempts": 0, "conditional_attempts": 0}
        self.measured = {"detail_items": set(), "value_items": set(), "resale_collections": set()}
        self.callback_seconds = None

    async def read(self, client, request, validate, rate, row=None, starts=None, values=None, origin=None,
                   latest_start=None, catalog_mode=None):
        await self.pace(rate)
        if latest_start is not None and self.clock() >= latest_start:
            raise WindowFinished()
        self.source_calls += 1
        if catalog_mode is not None:
            self.catalog_modes[catalog_mode] += 1
        if row is not None:
            row["attempts"] += 1
            starts.append(self.last_start)
            relative = round(self.last_start - origin, 6)
            if row["first_start_seconds"] is None:
                row["first_start_seconds"] = relative
            row["last_start_seconds"] = relative
        else:
            self.discovery["resale_attempts"] += 1
        started = self.clock()
        try:
            response = await asyncio.wait_for(client(request), min(15, self.deadline - started))
            elapsed = (self.clock() - started) * 1000
            result = validate(response)
        except Exception as error:
            if row is not None:
                row["errors"] += 1
            raise baseline.failure(error) from None
        if row is not None:
            row["successes"] += 1
            values.append(elapsed)
        else:
            self.discovery["resale_successes"] += 1
        return result

    def resale(self, response, gift_id, discovery=False, previous=()):
        self.adapter.expect(response, "payments.resaleStarGifts")
        gifts = response.gifts
        if not isinstance(gifts, list) or len(gifts) > self.settings["resale_limit"]:
            raise baseline.AdapterError()
        identities = []
        for gift in gifts:
            wire = self.adapter.sanitize_gift(gift)
            self.adapter.normalize_gift(wire, baseline.utc_now())
            identity = tuple(wire[key] for key in ("id", "gift_id", "slug", "num"))
            if wire["gift_id"] != gift_id or identity in identities or any(i[2] == wire["slug"] for i in identities):
                raise baseline.AdapterError()
            if any(old[0] == identity[0] or old[2] == identity[2] for old in previous):
                raise baseline.AdapterError()
            identities.append(identity)
        if discovery and len(identities) < self.settings["items_per_collection"]:
            raise baseline.AdapterError()
        if self.resale_min is None or len(gifts) < self.resale_min:
            self.resale_min = len(gifts)
        if self.resale_max is None or len(gifts) > self.resale_max:
            self.resale_max = len(gifts)
        return identities[:self.settings["items_per_collection"]]

    async def __call__(self, client, catalog):
        from telethon import functions
        started = self.clock()
        self.deadline = started + self.settings["max_callback_seconds"]
        self.last_start = started  # Initial catalog read belongs to the same session budget.
        self.source_calls = self.discovery["catalog_attempts"] = 1
        self.active_method = METHODS[0]
        try:
            wire = self.adapter.sanitize_catalog(catalog)
            catalog_hash = int(wire["hash"])
            allowed = {gift["id"] for gift in wire["gifts"]}
            candidates = []
            for gift in catalog.gifts:
                if (str(gift.id) in allowed and type(getattr(gift, "availability_resale", None)) is int
                        and gift.availability_resale >= self.settings["items_per_collection"]):
                    if str(gift.id) in candidates:
                        raise baseline.AdapterError()
                    candidates.append(str(gift.id))
            candidates = candidates[:self.settings["collection_count"]]
            if len(candidates) != self.settings["collection_count"]:
                raise baseline.Stop("unavailable", "insufficient_workload")
            targets = []
            for gift_id in candidates:
                self.active_method = METHODS[1]
                identities = await self.read(client, functions.payments.GetResaleStarGiftsRequest(
                    gift_id=int(gift_id), offset="", limit=self.settings["resale_limit"], attributes_hash=0),
                    lambda response, gid=gift_id: self.resale(response, gid, discovery=True, previous=targets), 1)
                self.collection_count += 1
                self.item_count += len(identities)
                targets.extend(identities)

            def detail(response, expected):
                self.adapter.expect(response, "payments.uniqueStarGift")
                item = self.adapter.sanitize_gift(response.gift)
                self.adapter.normalize_gift(item, baseline.utc_now())
                if tuple(item[key] for key in ("id", "gift_id", "slug", "num")) != expected:
                    raise baseline.AdapterError()

            for stage in self.stages:
                stage_started = self.clock()
                stage_end = stage_started + self.settings["stage_seconds"]
                starts, samples = [], [[] for _ in METHODS]
                turn = 0
                try:
                    while self.clock() < stage_end:
                        next_start = self.last_start + 1 / stage["target_rps"]
                        if next_start >= stage_end:
                            # Complete the whole observation window; timers may wake early.
                            while self.clock() < stage_end:
                                await self.sleep(stage_end - self.clock())
                            break
                        index = turn % 4
                        cycle = turn // 4
                        identity = targets[cycle % len(targets)]
                        gift_id = candidates[cycle % len(candidates)]
                        if index == 0:
                            full = cycle % 2 == 0
                            request = functions.payments.GetStarGiftsRequest(hash=0 if full else catalog_hash)

                            def validate(response, full=full):
                                nonlocal catalog_hash
                                if type(response).__name__ == "StarGiftsNotModified":
                                    if full:
                                        raise baseline.AdapterError()
                                    self.adapter.expect(response, "payments.starGiftsNotModified")
                                else:
                                    catalog_hash = int(self.adapter.sanitize_catalog(response)["hash"])

                            mode = "full_attempts" if full else "conditional_attempts"
                        elif index == 1:
                            request = functions.payments.GetResaleStarGiftsRequest(
                                gift_id=int(gift_id), offset="", limit=self.settings["resale_limit"], attributes_hash=0)
                            validate = lambda response, gid=gift_id: self.resale(response, gid)
                        elif index == 2:
                            request = functions.payments.GetUniqueStarGiftRequest(slug=identity[2])
                            validate = lambda response, expected=identity: detail(response, expected)
                        else:
                            request = functions.payments.GetUniqueStarGiftValueInfoRequest(slug=identity[2])
                            validate = lambda response, expected=identity: self.values.normalize(
                                self.values.sanitize(response, expected[1], expected[2]), baseline.utc_now())
                        self.active_method = METHODS[index]
                        await self.read(client, request, validate, stage["target_rps"],
                                        stage["measurements"][index], starts, samples[index], stage_started,
                                        latest_start=stage_end, catalog_mode=mode if index == 0 else None)
                        if index == 1:
                            self.measured["resale_collections"].add(gift_id)
                        elif index in (2, 3):
                            self.measured["detail_items" if index == 2 else "value_items"].add(identity)
                        turn += 1
                    if any(row["successes"] < 2 for row in stage["measurements"]):
                        raise baseline.Stop("unavailable", "insufficient_workload")
                    stage["termination"] = "completed"
                except WindowFinished:
                    if any(row["successes"] < 2 for row in stage["measurements"]):
                        stage["termination"] = "unavailable"
                        raise baseline.Stop("unavailable", "insufficient_workload")
                    stage["termination"] = "completed"
                except baseline.Stop as stop:
                    stage["termination"] = stop.outcome
                    raise
                except Exception as error:
                    stop = baseline.failure(error)
                    stage["termination"] = stop.outcome
                    raise stop from None
                finally:
                    stage["elapsed_seconds"] = round(self.clock() - stage_started, 6)
                    stage["attempts"] = len(starts)
                    stage["achieved_start_rps"] = round((len(starts)-1)/(starts[-1]-starts[0]), 6) if len(starts)>1 else None
                    stage["minimum_start_gap_seconds"] = round(min(b-a for a,b in zip(starts,starts[1:])), 6) if len(starts)>1 else None
                    for row, values in zip(stage["measurements"], samples):
                        row["success_latency_ms"] = baseline.percentiles(values)
        except baseline.Stop as stop:
            self.stop = stop
        except Exception as error:
            self.stop = baseline.failure(error)
        finally:
            self.callback_seconds = round(self.clock() - started, 6)
        return {"status": "unavailable" if self.stop else "connected"}

    def report(self, connection):
        from telethon.tl.alltlobjects import LAYER
        self.discovery["catalog_attempts"] = connection.get("catalog_request_count", 0)
        stop = self.stop
        if stop is None and connection["status"] != "connected":
            code = connection.get("error_code", "unsupported_client_response")
            outcome = "auth_quarantined" if code in baseline.AUTH_ERRORS else "flood_wait" if connection["status"] == "flood_wait" else "unavailable"
            stop = baseline.Stop(outcome, code, connection.get("wait_seconds"))
            if connection.get("stage") == "catalog" and self.discovery["catalog_attempts"]:
                self.active_method = METHODS[0]
        return {"schema_version": 1, "provider": "telegram", "started_at": self.started_at,
            "finished_at": baseline.utc_now(), "client_layer": LAYER,
            "schema_selection_sha256": self.adapter.pin["selection_sha256"],
            "fiat_registry_sha256": self.values.registry_hash,
            "machine": {"os": platform.system(), "architecture": platform.machine(), "logical_cpus": os.cpu_count()},
            "session_count": 1, "session_storage": "memory_only", "logout": connection["logout"],
            "outcome": stop.outcome if stop else "completed", "error_code": stop.code if stop else None,
            "stop_method": self.active_method if stop else None, "wait_seconds": stop.wait if stop else None,
            "percentile_definition": "nearest_rank_successful_rpc_duration",
            "safe_rate_rps": None, "required_session_count": None, "spike_a_complete": False,
            "scope": "bounded_multi_collection_campaign", "config": self.settings,
            "callback_seconds": self.callback_seconds,
            "discovery": dict(self.discovery), "stages": self.stages,
            "workload": {"selection": "catalog_order_resale_eligible", "resale_offset": "first_page",
                         "resale_attributes_hash": 0, "collection_count": self.collection_count,
                         "item_count": self.item_count, "resale_returned_min": self.resale_min,
                         "resale_returned_max": self.resale_max, **self.catalog_modes,
                         **{"measured_"+key: len(values) for key, values in self.measured.items()}},
            "source_calls": self.discovery["catalog_attempts"] + self.discovery["resale_attempts"]
                            + sum(stage["attempts"] for stage in self.stages)}


def validate_report(report):
    from jsonschema import Draft202012Validator, FormatChecker
    Draft202012Validator(json.loads(SCHEMA.read_text(encoding="utf-8")), format_checker=FormatChecker()).validate(report)
    settings = report["config"]
    if settings != config(settings["rates_rps"], settings["stage_seconds"], settings["collection_count"],
                          settings["items_per_collection"], settings["resale_limit"]):
        raise ValueError()
    if [stage["target_rps"] for stage in report["stages"]] != settings["rates_rps"]:
        raise ValueError()
    adapter = baseline.Adapter()
    if (report["schema_selection_sha256"] != adapter.pin["selection_sha256"]
            or report["fiat_registry_sha256"] != baseline.ValueAdapter(adapter).registry_hash
            or dt.datetime.fromisoformat(report["finished_at"]) < dt.datetime.fromisoformat(report["started_at"])):
        raise ValueError()
    if ((report["outcome"] == "completed") != (report["error_code"] is None)
            or (report["outcome"] == "flood_wait") != (report["wait_seconds"] is not None)
            or report["outcome"] == "completed" and report["stop_method"] is not None
            or report["outcome"] != "completed" and discovery_method_missing(report)):
        raise ValueError()
    discovery, workload = report["discovery"], report["workload"]
    if (not discovery["resale_successes"] <= discovery["resale_attempts"] <= settings["collection_count"]
            or workload["collection_count"] != discovery["resale_successes"]
            or workload["item_count"] != workload["collection_count"] * settings["items_per_collection"]):
        raise ValueError()
    if (workload["resale_returned_min"] is None) != (workload["collection_count"] == 0):
        raise ValueError()
    if ((workload["resale_returned_min"] is None) != (workload["resale_returned_max"] is None)
            or workload["resale_returned_min"] is not None and not 0 <= workload["resale_returned_min"] <= workload["resale_returned_max"] <= settings["resale_limit"]):
        raise ValueError()
    count = discovery["catalog_attempts"] + discovery["resale_attempts"]
    halted, unstarted, catalog_attempts, errors = False, False, 0, 0
    elapsed_sum = 0
    for stage in report["stages"]:
        if [row["method"] for row in stage["measurements"]] != list(METHODS):
            raise ValueError()
        attempts = sum(row["attempts"] for row in stage["measurements"])
        if attempts != stage["attempts"] or attempts > settings["stage_seconds"] * stage["target_rps"]:
            raise ValueError()
        if stage["termination"] == "not_run":
            unstarted = True
            if attempts or any(stage[key] is not None for key in ("elapsed_seconds", "achieved_start_rps", "minimum_start_gap_seconds")):
                raise ValueError()
        else:
            if halted or unstarted or workload["collection_count"] != settings["collection_count"] or stage["elapsed_seconds"] is None:
                raise ValueError()
            if stage["termination"] == "completed" and stage["elapsed_seconds"] < settings["stage_seconds"]:
                raise ValueError()
            if stage["termination"] not in ("completed", "not_run"):
                if stage["termination"] != report["outcome"]:
                    raise ValueError()
                halted = True
            elapsed_sum += stage["elapsed_seconds"]
        for index, row in enumerate(stage["measurements"]):
            if row["attempts"] != row["successes"] + row["errors"]:
                raise ValueError()
            if row["attempts"] != attempts // 4 + (index < attempts % 4):
                raise ValueError()
            values = [row["success_latency_ms"][key] for key in ("p50", "p95", "p99", "max")]
            if any((value is None) != (row["successes"] == 0) for value in values):
                raise ValueError()
            if row["successes"] and values != sorted(values):
                raise ValueError()
            if row["attempts"]:
                if row["first_start_seconds"] is None or row["last_start_seconds"] is None or not 0 <= row["first_start_seconds"] <= row["last_start_seconds"] < settings["stage_seconds"]:
                    raise ValueError()
            elif row["first_start_seconds"] is not None or row["last_start_seconds"] is not None:
                raise ValueError()
            errors += row["errors"]
        for key in ("achieved_start_rps", "minimum_start_gap_seconds"):
            if (stage[key] is None) != (attempts < 2):
                raise ValueError()
        if attempts >= 2 and (stage["achieved_start_rps"] > stage["target_rps"] + .000001
                or stage["minimum_start_gap_seconds"] + .000001 < 1 / stage["target_rps"]):
            raise ValueError()
        if attempts >= 2:
            first = min(row["first_start_seconds"] for row in stage["measurements"] if row["attempts"])
            last = max(row["last_start_seconds"] for row in stage["measurements"] if row["attempts"])
            if last <= first or abs(stage["achieved_start_rps"] - (attempts-1)/(last-first)) > .00001:
                raise ValueError()
        if stage["termination"] == "completed" and any(row["errors"] for row in stage["measurements"]):
            raise ValueError()
        if stage["termination"] == "completed" and any(row["successes"] < 2 for row in stage["measurements"]):
            raise ValueError()
        catalog_attempts += stage["measurements"][0]["attempts"]
        count += attempts
    if (count != report["source_calls"] or count > settings["max_source_calls"] or errors > 1
            or catalog_attempts != workload["full_attempts"] + workload["conditional_attempts"]
            or report["callback_seconds"] is not None and elapsed_sum > report["callback_seconds"] + .00001):
        raise ValueError()
    for key, index, limit in (("resale_collections",1,workload["collection_count"]),
                              ("detail_items",2,workload["item_count"]), ("value_items",3,workload["item_count"])):
        successes = sum(stage["measurements"][index]["successes"] for stage in report["stages"])
        distinct = workload["measured_"+key]
        if not 0 <= distinct <= min(limit, successes) or (distinct == 0) != (successes == 0):
            raise ValueError()
    if report["outcome"] == "completed" and (workload["collection_count"] != settings["collection_count"]
            or report["callback_seconds"] is None or any(stage["termination"] != "completed" for stage in report["stages"])):
        raise ValueError()


def discovery_method_missing(report):
    return report["stop_method"] is None and report["discovery"]["catalog_attempts"] != 0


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
    parser.add_argument("--credentials", type=Path, default=baseline.probe.default_credentials())
    parser.add_argument("--output", type=Path)
    parser.add_argument("--check", type=Path)
    parser.add_argument("--plan", action="store_true", help="Show request/time bounds without login or network")
    parser.add_argument("--rates", default="1")
    parser.add_argument("--stage-seconds", type=int, default=600)
    parser.add_argument("--collections", type=int, default=5)
    parser.add_argument("--items-per-collection", type=int, default=2)
    parser.add_argument("--resale-limit", type=int, default=100)
    args = parser.parse_args()
    try:
        settings = config(tuple(int(rate) for rate in args.rates.split(",")), args.stage_seconds,
                          args.collections, args.items_per_collection, args.resale_limit)
        if args.check:
            report = load_report(args.check)
            result = {"status": "validated", "outcome": report["outcome"], "source_calls": report["source_calls"]}
        elif args.plan:
            result = {"status": "planned", "config": settings, "source_requests": 0, "spike_a_complete": False}
        else:
            if (args.output is None or args.output.exists() or args.output.resolve() == args.credentials.resolve()
                    or args.output.resolve().is_relative_to(ROOT / "api") or args.output.resolve().is_relative_to(ROOT / "ops")):
                raise ValueError()
            runner = Campaign(settings)
            connection = asyncio.run(baseline.probe.probe_telegram(
                baseline.probe.load_credentials(args.credentials), after_catalog=runner))
            report = runner.report(connection)
            validate_report(report)
            data = (json.dumps(report, indent=2, allow_nan=False) + "\n").encode("utf-8")
            if len(data) > MAX_REPORT_BYTES:
                raise ValueError()
            args.output.parent.mkdir(parents=True, exist_ok=True)
            with args.output.open("xb") as stream:
                stream.write(data)
            result = {"status": "recorded", "outcome": report["outcome"], "source_calls": report["source_calls"],
                      "logout": report["logout"], "wait_seconds": report["wait_seconds"], "spike_a_complete": False}
    except (KeyboardInterrupt, EOFError):
        result = {"status": "cancelled", "raw_payload_retained": False}
    except Exception:
        result = {"status": "unavailable", "error_code": "invalid_or_unavailable_campaign", "raw_payload_retained": False}
    print(json.dumps(result, indent=2))
    return 0 if result["status"] in ("planned", "validated") or result.get("outcome") == "completed" else 2


if __name__ == "__main__":
    sys.exit(main())
