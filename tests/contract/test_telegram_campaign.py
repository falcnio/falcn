"""Offline mixed-workload, privacy, pacing and report-boundary checks for Spike A."""

import asyncio
import copy
import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from jsonschema.exceptions import ValidationError
from telethon import errors, types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "ops"))
import measure_telegram_campaign as campaign
from test_telegram_adapter import sdk_objects
from test_telegram_measurement import Clock, EarlyWakeClock, PrivateError, connection
from test_telegram_values import sdk_value


class Client:
    def __init__(self, clock, collections=3, items=4, delay=.05, fail_at=None, error=None):
        self.clock, self.delay, self.fail_at, self.error = clock, delay, fail_at, error
        self.requests, self.starts = [], []
        catalog, gift = sdk_objects()
        self.catalog = catalog
        self.catalog.gifts = []
        self.items = {}
        for index in range(collections):
            base = copy.deepcopy(catalog.gifts[0]) if catalog.gifts else copy.deepcopy(sdk_objects()[0].gifts[0])
            base.id += index
            base.availability_resale = items
            self.catalog.gifts.append(base)
            selected = []
            for number in range(1, items + 1):
                item = copy.deepcopy(gift)
                item.id += index * 100 + number
                item.gift_id = base.id
                item.slug, item.num = f"FixtureBloom{chr(65+index)}-{number}", number
                selected.append(item)
            self.items[base.id] = selected

    async def __call__(self, request):
        self.requests.append(request)
        self.starts.append(self.clock())
        self.clock.now += self.delay
        if len(self.requests) == self.fail_at:
            raise self.error
        name = type(request).__name__
        if name == "GetStarGiftsRequest":
            return self.catalog if request.hash == 0 else types.payments.StarGiftsNotModified()
        if name == "GetResaleStarGiftsRequest":
            selected = self.items[request.gift_id][:request.limit]
            value = types.payments.ResaleStarGifts(count=len(selected), gifts=selected, chats=[], users=[])
        elif name == "GetUniqueStarGiftRequest":
            item = next(item for values in self.items.values() for item in values if item.slug == request.slug)
            value = types.payments.UniqueStarGift(gift=item, chats=[], users=[])
        elif name == "GetUniqueStarGiftValueInfoRequest":
            return sdk_value()
        else:
            raise AssertionError("Unexpected campaign method")
        value.users = value.chats = "PRIVATE_SECRET_USERS"
        value.to_dict = lambda: (_ for _ in ()).throw(AssertionError("Whole SDK serialization"))
        return value


class CampaignFlowTests(unittest.IsolatedAsyncioTestCase):
    async def run_campaign(self, settings=None, clock=None, **kwargs):
        clock = clock or Clock()
        client = Client(clock, **kwargs)
        runner = campaign.Campaign(settings or campaign.config((1,), 60, 2, 2, 100), clock, clock.sleep)
        result = await runner(client, client.catalog)
        report = runner.report(connection(result["status"]))
        campaign.validate_report(report)
        return runner, client, clock, report

    async def test_mixed_methods_visit_observed_collections_and_items_with_one_budget(self):
        _, client, _, report = await self.run_campaign()
        self.assertEqual(report["outcome"], "completed")
        self.assertEqual(report["workload"]["collection_count"], 2)
        self.assertEqual(report["workload"]["item_count"], 4)
        self.assertEqual(report["workload"]["measured_detail_items"],4)
        self.assertEqual(report["workload"]["measured_value_items"],4)
        self.assertEqual(report["workload"]["measured_resale_collections"],2)
        self.assertEqual(report["workload"]["resale_returned_min"], 4)
        self.assertEqual(report["source_calls"], 1 + len(client.requests))
        for previous, current in zip(client.starts, client.starts[1:]):
            self.assertGreaterEqual(current - previous + 1e-9, 1)
        requests = client.requests[2:]
        self.assertEqual([type(request).__name__ for request in requests[:4]],
                         ["GetStarGiftsRequest", "GetResaleStarGiftsRequest", "GetUniqueStarGiftRequest", "GetUniqueStarGiftValueInfoRequest"])
        resale = [r for r in requests if type(r).__name__ == "GetResaleStarGiftsRequest"]
        self.assertEqual(len({r.gift_id for r in resale}), 2)
        self.assertTrue(all((r.limit, r.offset, r.attributes_hash) == (100, "", 0) for r in resale))
        details = [r.slug for r in requests if type(r).__name__ == "GetUniqueStarGiftRequest"]
        self.assertEqual(len(set(details)), 4)
        self.assertEqual([r.hash for r in requests if type(r).__name__ == "GetStarGiftsRequest"][:4], [0, -1, 0, -1])
        for text in ("PRIVATE_SECRET", "FixtureBloom", "owner", "original_details", "5000000000000000001"):
            self.assertNotIn(text, json.dumps(report))
        self.assertFalse(report["spike_a_complete"])
        self.assertIsNone(report["safe_rate_rps"])
        self.assertIsNone(report["required_session_count"])

    async def test_first_flood_wait_stops_all_later_methods_and_rate_stages(self):
        _, client, _, report = await self.run_campaign(campaign.config((1, 2, 3), 60, 2, 2, 100),
            fail_at=8, error=errors.FloodWaitError(None, capture=73))
        self.assertEqual(len(client.requests), 8)
        self.assertEqual((report["outcome"], report["wait_seconds"]), ("flood_wait", 73))
        self.assertEqual(sum(row["errors"] for row in report["stages"][0]["measurements"]), 1)
        self.assertTrue(all(stage["termination"] == "not_run" for stage in report["stages"][1:]))
        self.assertEqual(report["stages"][0]["measurements"][1]["success_latency_ms"]["p95"], 50)

    async def test_discovery_failure_and_private_errors_never_start_measured_reads(self):
        for error in (PrivateError(), errors.SessionRevokedError(None), asyncio.TimeoutError()):
            with self.subTest(error=type(error).__name__):
                _, client, _, report = await self.run_campaign(fail_at=2, error=error)
                self.assertEqual(len(client.requests), 2)
                self.assertEqual(report["workload"]["collection_count"], 1)
                self.assertTrue(all(stage["termination"] == "not_run" for stage in report["stages"]))
                self.assertNotEqual(report["outcome"], "completed")

    async def test_insufficient_observed_workload_does_not_reduce_requested_sample(self):
        _, client, _, report = await self.run_campaign(collections=1)
        self.assertEqual(client.requests, [])
        self.assertEqual(report["error_code"], "insufficient_workload")
        self.assertEqual(report["source_calls"], 1)

    async def test_early_wakes_and_slow_responses_cannot_create_bursts(self):
        for clock, delay in ((EarlyWakeClock(), .05), (Clock(), 1.2)):
            with self.subTest(delay=delay):
                _, client, _, report = await self.run_campaign(campaign.config((1, 3), 60, 2, 2, 100), clock=clock, delay=delay)
                self.assertEqual(report["outcome"], "completed")
                self.assertTrue(all(b-a+1e-9 >= 1/3 for a,b in zip(client.starts,client.starts[1:])))
                self.assertTrue(all(stage["elapsed_seconds"] >= 60 for stage in report["stages"]))

    async def test_oversleep_never_starts_a_request_at_or_after_stage_cutoff(self):
        class OversleepClock(Clock):
            async def sleep(self, seconds):
                self.now += seconds + (5 if self.now > 58 else 0)
        _, client, _, report = await self.run_campaign(clock=OversleepClock())
        stage_start = 2.05
        self.assertTrue(all(start < stage_start + 60 for start in client.starts[2:]))
        self.assertEqual(report["outcome"], "completed")

    async def test_suspension_before_stage_reads_preserves_an_incomplete_report(self):
        class SuspendedClock(Clock):
            async def sleep(self,seconds):
                self.now += seconds + (61 if self.now > 2 else 0)
        _,client,_,report=await self.run_campaign(clock=SuspendedClock())
        self.assertEqual(len(client.requests),2)
        self.assertEqual(report['error_code'],'insufficient_workload')
        self.assertEqual(report['stages'][0]['attempts'],0)
        self.assertEqual(report['stages'][0]['termination'],'unavailable')

    async def test_duplicate_or_mismatched_discovery_gifts_stop_without_claiming_diversity(self):
        for mismatch in (False, True):
            clock = Clock()
            client = Client(clock)
            first = next(iter(client.items.values()))
            if mismatch:
                first[0].gift_id += 999
            else:
                first[1] = copy.deepcopy(first[0])
            runner = campaign.Campaign(campaign.config((1,),60,2,2,100),clock,clock.sleep)
            result = await runner(client,client.catalog)
            report = runner.report(connection(result["status"]))
            campaign.validate_report(report)
            self.assertEqual(len(client.requests),1)
            self.assertEqual(report["workload"]["collection_count"],0)
            self.assertEqual(report["outcome"],"unavailable")

    async def test_report_mutations_cannot_claim_success_or_leak_personal_fields(self):
        _, _, _, report = await self.run_campaign()
        mutations = [lambda r:r.update(spike_a_complete=True),lambda r:r.update(safe_rate_rps=1),
                     lambda r:r.update(owner_id="PRIVATE_SECRET"),lambda r:r.update(source_calls=999),
                     lambda r:r["stages"][0].update(elapsed_seconds=1),
                     lambda r:r["stages"][0].update(achieved_start_rps=3),
                     lambda r:r["workload"].update(item_count=1),
                     lambda r:r["workload"].update(measured_detail_items=0),
                     lambda r:r["stages"][0]["measurements"][0].update(errors=1),
                     lambda r:r["workload"].update(full_attempts=999),
                     lambda r:r.update(callback_seconds=None)]
        for index, mutate in enumerate(mutations):
            changed = copy.deepcopy(report)
            mutate(changed)
            with self.subTest(index=index),self.assertRaises((ValueError,ValidationError)):
                campaign.validate_report(changed)
        # Object key order does not alter percentile semantics.
        changed=copy.deepcopy(report)
        for row in changed['stages'][0]['measurements']:
            row['success_latency_ms']=dict(reversed(list(row['success_latency_ms'].items())))
        campaign.validate_report(changed)

    async def test_rpc_deadlines_cancel_inflight_work_and_stop_the_campaign(self):
        clock = Clock()
        client = Client(clock)
        runner = campaign.Campaign(campaign.config((1,),60,2,2,100),clock,clock.sleep)
        original = asyncio.wait_for
        cancelled = []

        async def blocked(request):
            try:
                await asyncio.Event().wait()
            finally:
                cancelled.append(True)

        async def short_timeout(awaitable, timeout):
            self.assertGreater(timeout,0)
            self.assertLessEqual(timeout,15)
            return await original(awaitable,.001)

        with patch.object(campaign.asyncio,'wait_for',short_timeout):
            result = await runner(blocked,client.catalog)
        report = runner.report(connection(result['status']))
        campaign.validate_report(report)
        self.assertEqual(cancelled,[True])
        self.assertEqual(report['error_code'],'timeout')
        self.assertEqual(report['source_calls'],2)
        self.assertEqual(report['discovery']['resale_successes'],0)

    async def test_cross_collection_duplicate_item_identity_cannot_inflate_cohort(self):
        clock=Clock()
        client=Client(clock)
        groups=list(client.items.values())
        groups[1][0].id=groups[0][0].id
        runner=campaign.Campaign(campaign.config((1,),60,2,2,100),clock,clock.sleep)
        result=await runner(client,client.catalog)
        report=runner.report(connection(result['status']))
        campaign.validate_report(report)
        self.assertEqual(report['outcome'],'unavailable')
        self.assertEqual(report['workload']['collection_count'],1)
        self.assertEqual(len(client.requests),2)


class CampaignBoundaryTests(unittest.TestCase):
    def test_recorded_campaigns_remain_replayable_as_incomplete_spike_evidence(self):
        paths=list((ROOT/'docs/verification').glob('*-telegram-campaign-*.json'))
        if not paths:
            self.skipTest('No optional live campaign report is present')
        for path in paths:
            with self.subTest(report=path.name):
                report=campaign.load_report(path)
                self.assertFalse(report['spike_a_complete'])
                self.assertIsNone(report['safe_rate_rps'])
                self.assertIsNone(report['required_session_count'])

    def test_plan_is_offline_and_configuration_is_bounded(self):
        with patch.object(campaign.baseline.probe,'load_credentials',side_effect=AssertionError('No credentials')):
            with patch.object(sys,'argv',['campaign','--plan']):
                with contextlib.redirect_stdout(io.StringIO()):
                    self.assertEqual(campaign.main(),0)
        invalid=[((4,),600,5,2,100),((1,1),600,5,2,100),((1,),59,5,2,100),
                 ((1,2,3),1800,5,2,100),((1,),600,1,2,100),((1,),600,5,1,100),
                 ((1,),600,5,2,101),((True,),600,5,2,100)]
        for args in invalid:
            with self.subTest(args=args),self.assertRaises(ValueError):campaign.config(*args)

    def test_login_failure_has_no_fabricated_samples_and_closed_offline_report(self):
        runner=campaign.Campaign(campaign.config())
        report=runner.report(connection('unavailable',catalog_request_count=0,elapsed_ms=None,
                                       logout='not_needed',error_code='session_revoked'))
        campaign.validate_report(report)
        self.assertEqual(report['outcome'],'auth_quarantined')
        self.assertEqual(report['source_calls'],0)
        with tempfile.TemporaryDirectory() as directory:
            path=Path(directory)/'report.json'
            path.write_text(json.dumps(report),encoding='utf-8')
            self.assertEqual(campaign.load_report(path),report)
            for raw in ('{"a":1,"a":2}','{"a":NaN}',' '*(campaign.MAX_REPORT_BYTES+1)):
                path.write_text(raw,encoding='utf-8')
                with self.assertRaises(ValueError):campaign.load_report(path)

    def test_cli_rejects_existing_output_without_credentials_or_exception_text(self):
        with tempfile.TemporaryDirectory() as directory:
            path=Path(directory)/'PRIVATE_SECRET.json'
            path.write_text('preserved',encoding='utf-8')
            result=subprocess.run([sys.executable,str(ROOT/'ops/measure_telegram_campaign.py'),
                                   '--output',str(path),'--credentials','PRIVATE_SECRET_CONFIG'],
                                  capture_output=True,text=True,check=False)
            self.assertEqual(result.returncode,2)
            self.assertNotIn('PRIVATE_SECRET',result.stdout+result.stderr)
            self.assertEqual(path.read_text(),'preserved')


if __name__ == '__main__':
    unittest.main()
