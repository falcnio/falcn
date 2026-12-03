"""Bounded measurement uses a fake clock and real SDK shapes, without network access."""

import asyncio
import copy
import json
from pathlib import Path
import sys
import tempfile
import unittest

from jsonschema.exceptions import ValidationError
from telethon import errors, types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "ops"))
import measure_telegram as measurement
from test_telegram_adapter import sdk_objects
from test_telegram_values import sdk_value


class Clock:
    def __init__(self):
        self.now = 0.0
        self.sleeps = []

    def __call__(self):
        return self.now

    async def sleep(self, seconds):
        if seconds < 0:
            raise AssertionError("Negative pacing delay")
        self.sleeps.append(seconds)
        self.now += seconds


class EarlyWakeClock(Clock):
    async def sleep(self, seconds):
        self.sleeps.append(seconds)
        # Every first sleep wakes halfway through; the next reaches its target.
        self.now += seconds / 2 if len(self.sleeps) % 2 else seconds


class Client:
    def __init__(self, clock, *, delay=.05, fail_at=None, error=None, not_modified=False):
        self.clock, self.delay = clock, delay
        self.fail_at, self.error, self.not_modified = fail_at, error, not_modified
        self.catalog, self.gift = sdk_objects()
        self.requests, self.starts = [], []

    async def __call__(self, request):
        self.requests.append(request)
        self.starts.append(self.clock())
        self.clock.now += self.delay
        if len(self.requests) == self.fail_at:
            raise self.error
        name = type(request).__name__
        if name == "GetStarGiftsRequest":
            return types.payments.StarGiftsNotModified() if self.not_modified else self.catalog
        if name == "GetResaleStarGiftsRequest":
            result = types.payments.ResaleStarGifts(count=1, gifts=[self.gift], chats=[], users=[])
        elif name == "GetUniqueStarGiftRequest":
            result = types.payments.UniqueStarGift(gift=self.gift, chats=[], users=[])
        elif name == "GetUniqueStarGiftValueInfoRequest":
            return sdk_value()
        else:
            raise AssertionError("Unexpected method in bounded experiment")
        result.users = result.chats = "PRIVATE_SECRET_ENVELOPE"
        result.to_dict = lambda: (_ for _ in ()).throw(AssertionError("Whole TL serialization is forbidden"))
        return result


class PrivateError(Exception):
    def __str__(self):
        raise AssertionError("Exception text must not be accessed")


def connection(status="connected", **extra):
    return {"status": status, "catalog_request_count": 1, "elapsed_ms": 542.43,
            "logout": "confirmed", **extra}


class MeasurementFlowTests(unittest.IsolatedAsyncioTestCase):
    async def run_experiment(self, settings=None, **client_options):
        clock = Clock()
        client = Client(clock, **client_options)
        runner = measurement.Measurement(settings or measurement.config((1, 3), 3, 180),
                                         clock=clock, sleep=clock.sleep)
        result = await runner(client, client.catalog)
        report = runner.report(connection(result["status"]))
        measurement.validate_report(report)
        return runner, client, clock, report

    async def test_all_four_methods_at_each_rate_share_one_pacing_budget(self):
        runner, client, clock, report = await self.run_experiment()
        self.assertEqual(report["outcome"], "completed")
        self.assertEqual(len(report["measurements"]), 8)
        self.assertEqual(len(client.requests), 25)  # One resale discovery plus 24 measured calls.
        self.assertEqual(report["source_calls"], 26)  # Includes the login helper's catalog read.
        self.assertEqual(report["source_calls"], report["config"]["max_source_calls"])
        self.assertEqual(report["discovery"]["catalog_attempts"], 1)
        self.assertEqual(report["discovery"]["resale_attempts"], 1)
        self.assertEqual(client.starts[0], 1)
        for index, row in enumerate(report["measurements"]):
            with self.subTest(method=row["method"], rate=row["target_rps"]):
                self.assertEqual(row["method"], measurement.METHODS[index % 4])
                self.assertEqual((row["attempts"], row["successes"], row["errors"]), (3, 3, 0))
                self.assertEqual(row["termination"], "completed")
                self.assertAlmostEqual(row["achieved_start_rps"], row["target_rps"], places=5)
                self.assertEqual(row["success_latency_ms"], {"p50": 50, "p95": 50, "p99": 50, "max": 50})
                first = 1 + index * 3
                for position in range(first, first + 3):
                    self.assertGreaterEqual(client.starts[position] - client.starts[position - 1] + 1e-9,
                                            1 / row["target_rps"])
        self.assertTrue(clock.sleeps)
        for request in client.requests:
            if type(request).__name__ == "GetStarGiftsRequest":
                self.assertEqual(request.hash, -1)
            elif type(request).__name__ == "GetResaleStarGiftsRequest":
                self.assertEqual((request.limit, request.offset, request.attributes_hash), (1, "", 0))
            else:
                self.assertEqual(request.slug, "FixtureBloom-1")
        encoded = json.dumps(report)
        for private in ("PRIVATE_SECRET", "FixtureBloom", "7000000000000000001", "880000", "owner_id", "original_details"):
            self.assertNotIn(private, encoded)
        self.assertIsNone(report["safe_rate_rps"])
        self.assertIsNone(report["required_session_count"])
        self.assertFalse(report["spike_a_complete"])

    async def test_conditional_catalog_accepts_not_modified_without_fabricating_rows(self):
        _, client, _, report = await self.run_experiment(measurement.config((1,), 2, 60), not_modified=True)
        self.assertEqual(report["outcome"], "completed")
        catalog_requests = [item for item in client.requests if type(item).__name__ == "GetStarGiftsRequest"]
        self.assertEqual([item.hash for item in catalog_requests], [-1, -1])

    async def test_slow_requests_do_not_accumulate_catch_up_bursts(self):
        _, client, _, report = await self.run_experiment(measurement.config((3,), 3, 60), delay=1.2)
        self.assertEqual(report["outcome"], "completed")
        for previous, current in zip(client.starts, client.starts[1:]):
            self.assertGreaterEqual(current - previous + 1e-9, 1.2)
        for row in report["measurements"]:
            self.assertLess(row["achieved_start_rps"], 1)
            self.assertEqual(row["success_latency_ms"]["p95"], 1200)

    async def test_early_timer_wakeups_recheck_the_shared_spacing_target(self):
        clock = EarlyWakeClock()
        client = Client(clock)
        runner = measurement.Measurement(measurement.config((3,), 2, 60), clock=clock, sleep=clock.sleep)
        result = await runner(client, client.catalog)
        report = runner.report(connection(result["status"]))
        measurement.validate_report(report)
        self.assertEqual(report["outcome"], "completed")
        self.assertEqual(len(client.requests), 9)
        self.assertGreaterEqual(client.starts[0], 1)
        self.assertGreaterEqual(len(clock.sleeps), 2 * len(client.requests))
        for previous, current in zip(client.starts, client.starts[1:]):
            self.assertGreaterEqual(current - previous + 1e-9, 1 / 3)
        self.assertTrue(all(row["achieved_start_rps"] <= 3 for row in report["measurements"]))

    async def test_first_flood_wait_keeps_partial_counts_and_stops_every_later_method(self):
        _, client, _, report = await self.run_experiment(fail_at=3, error=errors.FloodWaitError(None, capture=61))
        self.assertEqual(len(client.requests), 3)
        self.assertEqual(report["source_calls"], 4)
        self.assertEqual(report["outcome"], "flood_wait")
        self.assertEqual(report["wait_seconds"], 61)
        self.assertEqual(report["stop_method"], measurement.METHODS[0])
        first, *later = report["measurements"]
        self.assertEqual((first["attempts"], first["successes"], first["errors"]), (2, 1, 1))
        self.assertEqual(first["flood_wait_seconds"], 61)
        self.assertEqual(first["success_latency_ms"]["p50"], 50)
        self.assertTrue(all(row["attempts"] == 0 and row["termination"] == "not_run" for row in later))
        self.assertTrue(all(all(value is None for value in row["success_latency_ms"].values()) for row in later))

    async def test_failure_codes_are_safe_and_no_later_calls_are_sent(self):
        cases = [(asyncio.TimeoutError(), "unavailable", "timeout"),
                 (errors.SessionRevokedError(None), "auth_quarantined", "session_revoked"),
                 (errors.AuthKeyUnregisteredError(None), "auth_quarantined", "session_not_authorized"),
                 (OSError("PRIVATE_SECRET_HOST"), "unavailable", "connection_failed"),
                 (PrivateError("PRIVATE_SECRET_PHONE_AND_RESPONSE"), "unavailable", "unsupported_client_response")]
        for error, outcome, code in cases:
            with self.subTest(code=code):
                _, client, _, report = await self.run_experiment(fail_at=2, error=error)
                self.assertEqual(len(client.requests), 2)
                self.assertEqual((report["outcome"], report["error_code"]), (outcome, code))
                row = report["measurements"][0]
                self.assertEqual((row["attempts"], row["successes"], row["errors"]), (1, 0, 1))
                self.assertTrue(all(value is None for value in row["success_latency_ms"].values()))
                self.assertNotIn("PRIVATE_SECRET", json.dumps(report))

    async def test_discovery_failure_has_no_measured_samples(self):
        _, client, _, report = await self.run_experiment(fail_at=1, error=errors.FloodWaitError(None, capture=9))
        self.assertEqual(len(client.requests), 1)
        self.assertEqual(report["source_calls"], 2)
        self.assertEqual(report["stop_method"], measurement.METHODS[1])
        self.assertEqual(report["wait_seconds"], 9)
        self.assertTrue(all(row["termination"] == "not_run" and row["attempts"] == 0 for row in report["measurements"]))
        self.assertTrue(all(row["achieved_start_rps"] is None for row in report["measurements"]))

    async def test_wait_variants_stop_without_automatic_retry_or_later_methods(self):
        for error_type in (errors.FloodPremiumWaitError, errors.FloodTestPhoneWaitError, errors.SlowModeWaitError):
            with self.subTest(error=error_type.__name__):
                _, client, _, report = await self.run_experiment(fail_at=2, error=error_type(None, capture=17))
                self.assertEqual(len(client.requests), 2)
                self.assertEqual((report["outcome"], report["error_code"], report["wait_seconds"]),
                                 ("flood_wait", "flood_wait", 17))
                self.assertEqual(report["measurements"][0]["flood_wait_seconds"], 17)

    async def test_early_timeout_with_short_duration_is_not_a_deadline(self):
        _, client, clock, report = await self.run_experiment(measurement.config((1,), 2, 10),
                                                           fail_at=2, error=asyncio.TimeoutError())
        self.assertEqual(len(client.requests), 2)
        self.assertLess(clock(), 10)
        self.assertEqual((report["outcome"], report["error_code"]), ("unavailable", "timeout"))

    async def test_schema_drift_stops_before_any_followup_read(self):
        clock = Clock()
        client = Client(clock)
        client.gift.CONSTRUCTOR_ID = 1
        runner = measurement.Measurement(measurement.config((1,), 2, 60), clock=clock, sleep=clock.sleep)
        result = await runner(client, client.catalog)
        report = runner.report(connection(result["status"]))
        measurement.validate_report(report)
        self.assertEqual(len(client.requests), 1)
        self.assertEqual(report["error_code"], "unsupported_or_invalid_observation")
        self.assertEqual(report["outcome"], "unavailable")
        self.assertNotIn("PRIVATE_SECRET", json.dumps(report))

    async def test_deadline_stops_without_starting_a_call_at_or_after_the_bound(self):
        _, client, _, report = await self.run_experiment(measurement.config((1,), 20, 10))
        self.assertEqual(report["outcome"], "deadline")
        self.assertEqual(report["error_code"], "measurement_deadline")
        self.assertTrue(all(start < 10 for start in client.starts))
        self.assertLessEqual(report["measurement_seconds"], 10)
        self.assertLess(report["source_calls"], report["config"]["max_source_calls"])
        self.assertTrue(all(row["attempts"] == 0 for row in report["measurements"][1:]))

    async def test_source_call_cap_prevents_an_extra_client_call(self):
        clock = Clock()
        settings = measurement.config((1,), 2, 60)
        runner = measurement.Measurement(settings, clock=clock, sleep=clock.sleep)
        client = Client(clock)
        runner.deadline = 60
        runner.source_calls = settings["max_source_calls"]
        with self.assertRaises(measurement.Stop) as stopped:
            await runner.request(client, measurement.METHODS[0], object(), lambda response: response, 1)
        self.assertEqual(stopped.exception.code, "source_call_cap")
        self.assertEqual(client.requests, [])

    async def test_inflight_timeout_cancels_the_rpc(self):
        clock = Clock()
        settings = measurement.config((1,), 2, 60)
        settings["request_timeout_seconds"] = .01
        runner = measurement.Measurement(settings, clock=clock, sleep=clock.sleep)
        runner.deadline = 60
        cancelled = False

        async def stalled_client(request):
            nonlocal cancelled
            try:
                await asyncio.Event().wait()
            except asyncio.CancelledError:
                cancelled = True
                raise

        with self.assertRaises(measurement.Stop) as stopped:
            await runner.request(stalled_client, measurement.METHODS[0], object(), lambda response: response, 1)
        self.assertTrue(cancelled)
        self.assertEqual(stopped.exception.code, "timeout")


class MeasurementReportTests(unittest.TestCase):
    def failed_login_report(self):
        runner = measurement.Measurement(measurement.config((1,), 2, 60))
        return runner.report(connection("unavailable", catalog_request_count=0, elapsed_ms=None,
                                        logout="not_needed", error_code="session_revoked"))

    def test_missing_samples_are_null_and_login_failure_is_not_success(self):
        report = self.failed_login_report()
        measurement.validate_report(report)
        self.assertEqual(report["outcome"], "auth_quarantined")
        self.assertEqual(report["source_calls"], 0)
        self.assertIsNone(report["measurement_seconds"])
        for row in report["measurements"]:
            self.assertIsNone(row["elapsed_seconds"])
            self.assertIsNone(row["successes_per_second"])
            self.assertTrue(all(value is None for value in row["success_latency_ms"].values()))

    def test_invalid_configuration_is_rejected_before_requests(self):
        invalid = [((), 2, 60), ((1, 1), 2, 60), ((3, 1), 2, 60), ((0,), 2, 60),
                   ((4,), 2, 60), ((True,), 2, 60), ((1.5,), 2, 60), ((1,), 1, 60),
                   ((1,), 21, 60), ((1,), True, 60), ((1,), 2, 9), ((1,), 2, 301), ((1,), 2, True)]
        for rates, samples, duration in invalid:
            with self.subTest(rates=rates, samples=samples, duration=duration), self.assertRaises(ValueError):
                measurement.config(rates, samples, duration)

    def test_initial_catalog_failure_is_attributed_without_inventing_samples(self):
        runner = measurement.Measurement(measurement.config((1,), 2, 60))
        report = runner.report(connection("flood_wait", stage="catalog", wait_seconds=23, error_code="flood_wait"))
        measurement.validate_report(report)
        self.assertEqual(report["stop_method"], measurement.METHODS[0])
        self.assertEqual(report["source_calls"], 1)
        self.assertEqual(report["wait_seconds"], 23)
        self.assertIsNone(report["measurement_seconds"])
        self.assertEqual(report["discovery"]["resale_attempts"], 0)
        self.assertTrue(all(row["attempts"] == 0 for row in report["measurements"]))

    def test_report_round_trip_is_closed_and_rejects_inconsistent_claims(self):
        report = self.failed_login_report()
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "aggregate.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            self.assertEqual(measurement.load_report(path), report)
            mutations = [lambda data: data.update(owner_id="PRIVATE_SECRET_OWNER"),
                         lambda data: data.update(source_calls=1),
                         lambda data: data.update(spike_a_complete=True),
                         lambda data: data.update(safe_rate_rps=3),
                         lambda data: data["measurements"].reverse(),
                         lambda data: data["measurements"][0].update(attempts=1),
                         lambda data: data["measurements"][0]["success_latency_ms"].update(p50=0),
                         lambda data: data["measurements"][0]["success_latency_ms"].update(p95=0),
                         lambda data: data.update(error_code=None),
                         lambda data: data.update(wait_seconds=5),
                         lambda data: data.update(outcome="completed")]
            for index, mutate in enumerate(mutations):
                changed = copy.deepcopy(report)
                mutate(changed)
                path.write_text(json.dumps(changed), encoding="utf-8")
                with self.subTest(index=index), self.assertRaises((ValueError, ValidationError)):
                    measurement.load_report(path)

    def test_duplicate_oversized_and_nonfinite_report_inputs_are_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "invalid.json"
            for data in ('{"schema_version":1,"schema_version":1}',
                         '{"nested":{"owner_id":1,"owner_id":2}}',
                         '{"source_calls":NaN}', '{"source_calls":Infinity}',
                         " " * (measurement.MAX_REPORT_BYTES + 1)):
                path.write_text(data, encoding="utf-8")
                with self.subTest(prefix=data[:35]), self.assertRaises(ValueError):
                    measurement.load_report(path)

    def test_committed_aggregate_report_is_closed_and_count_consistent_when_present(self):
        path = ROOT / "docs/verification/2026-12-03-telegram-budget.json"
        if not path.exists():
            self.skipTest("The optional recorded aggregate report is not present")
        report = measurement.load_report(path)
        discovery_count = report["discovery"]["catalog_attempts"] + report["discovery"]["resale_attempts"]
        self.assertEqual(report["source_calls"], discovery_count + sum(row["attempts"] for row in report["measurements"]))
        for row in report["measurements"]:
            self.assertEqual(row["attempts"], row["successes"] + row["errors"])
        changed = copy.deepcopy(report)
        changed["unexpected_private_field"] = "PRIVATE_SECRET"
        with self.assertRaises(ValidationError):
            measurement.validate_report(changed)


if __name__ == "__main__":
    unittest.main()
