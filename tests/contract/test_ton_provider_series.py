"""Bounded latency observations must retain budgets, failures and sample limits."""

import contextlib
import copy
import io
import json
from pathlib import Path
import unittest
from unittest.mock import MagicMock, patch

from jsonschema import Draft202012Validator
from ops import compare_ton_providers as p
from ops import measure_ton_providers as m

ROOT = Path(__file__).resolve().parents[2]
KEYS = {'toncenter':'synthetic_center_key_only','tonapi':'synthetic_api_key_only'}


def fixture(name):
    return json.loads((ROOT/f'tests/fixtures/ton-provider-series/{name}.json').read_text())


class ProviderSeriesTests(unittest.TestCase):
    def test_five_fixture_states_keep_failures_and_head_regressions_explicit(self):
        Draft202012Validator.check_schema(m.validator().schema)
        paths=list((ROOT/'tests/fixtures/ton-provider-series').glob('*.json'))
        self.assertEqual(len(paths),5)
        for path in paths:
            value=m.validate_bundle(json.loads(path.read_text()))
            self.assertFalse(value['facts']['chain_verified'])
            self.assertNotIn('fresh',json.dumps(value))
        self.assertEqual(fixture('head_regression')['facts']['toncenter_head']['head_regressions'],1)
        self.assertEqual(fixture('second_unavailable')['facts']['completed_rounds'],0)
        self.assertEqual(fixture('later_transport')['facts']['completed_rounds'],1)

    def test_nearest_rank_quantiles_use_successes_and_leave_missing_samples_null(self):
        self.assertIsNone(m.nearest_rank([],95))
        self.assertEqual(m.nearest_rank([20,1,14,7],50),7)
        self.assertEqual(m.nearest_rank(list(range(1,13)),95),12)
        self.assertEqual(m.nearest_rank(list(range(1,13)),99),12)
        limited=fixture('first_limited')['facts']
        self.assertEqual(limited['toncenter_head']['attempt_count'],1)
        self.assertEqual(limited['toncenter_head']['rate_limited_count'],1)
        self.assertEqual(limited['tonapi_head']['attempt_count'],0)
        for name in ['toncenter_head','tonapi_head']:
            for key in ['min_ms','p50_ms','p95_ms','p99_ms','max_ms','first_seqno','last_seqno']:
                self.assertIsNone(limited[name][key])

    def test_embedded_call_contract_matches_original_with_only_head_operations(self):
        call=copy.deepcopy(p.validator().schema['properties']['snapshot']['properties']['calls']['items'])
        call['properties']['operation']={'enum':['toncenter_head','tonapi_head']}
        call['properties']['requested_seqno']={'type':'null'}
        self.assertEqual(m.validator().schema['properties']['snapshot']['properties']['calls']['items'],call)

    def test_measure_alternates_order_global_pacing_and_stops_on_first_error(self):
        for name in ['completed','head_regression','first_limited','second_unavailable','later_transport']:
            value=fixture(name);snapshot=value['snapshot'];calls=snapshot['calls']
            request=MagicMock(side_effect=copy.deepcopy(calls));sleep=MagicMock();progress=MagicMock()
            now=MagicMock(side_effect=[snapshot['started_at'],snapshot['finished_at']])
            actual=m.measure(KEYS,2,request=request,sleep=sleep,now=now,progress=progress)
            self.assertEqual(actual['facts'],value['facts'])
            self.assertEqual(request.call_count,len(calls));self.assertEqual(sleep.call_count,len(calls)-1)
            for sent,call in zip(request.call_args_list,calls):
                self.assertEqual(sent.args,(call['operation'],KEYS[call['operation'].split('_')[0]],None))
            self.assertTrue(all(sent.args==(4.2,) for sent in sleep.call_args_list))
            for sent in progress.call_args_list:self.assertEqual(set(sent.args[0]),{'attempted_rounds','source_requests','stopped'})
            self.assertNotIn('synthetic_',json.dumps(actual))

    def test_invalid_budgets_and_credentials_do_not_start_requests(self):
        request=MagicMock(side_effect=AssertionError('network request'))
        for rounds in [True,1,61,0,2.0,-1]:
            with self.assertRaises(m.SeriesError):m.measure(KEYS,rounds,request=request)
        for keys in [{}, {'tonapi':'invalid'}, {'tonapi':'bad','toncenter':'bad'}]:
            with self.assertRaises(m.SeriesError):m.measure(keys,2,request=request)
        request.assert_not_called()

    def test_rehashed_private_budget_pacing_clock_summary_and_proof_tampering_fails(self):
        for scenario in ['private','block_private','order','lookup','rounds','pace','clock','fast','before_start','partial','error','summary','proof','digest']:
            value=fixture('completed');snapshot=value['snapshot'];calls=snapshot['calls']
            if scenario=='private':snapshot['owner']='PRIVATE_SECRET'
            elif scenario=='block_private':calls[0]['block']['creator']='PRIVATE_SECRET'
            elif scenario=='order':calls[2]['operation']='toncenter_head'
            elif scenario=='lookup':calls[0]['requested_seqno']=100
            elif scenario=='rounds':snapshot['planned_rounds']=3
            elif scenario=='pace':snapshot['pace_seconds']=0
            elif scenario=='clock':calls[2]['observed_at']='2026-12-04T00:00:00Z'
            elif scenario=='fast':calls[1]['observed_at']='2026-12-05T00:00:05.1Z'
            elif scenario=='before_start':snapshot['started_at']='2026-12-05T00:00:06Z'
            elif scenario=='partial':calls.pop()
            elif scenario=='error':calls[0].update(error='RATE_LIMITED',http_status=429,block=None)
            elif scenario=='summary':value['facts']['tonapi_head']['p95_ms']=0
            elif scenario=='proof':value['facts']['chain_verified']=True
            else:value['snapshot_sha256']='0'*64
            if scenario!='digest':value['snapshot_sha256']=p.canonical_digest(snapshot)
            with self.subTest(scenario=scenario),self.assertRaises(m.SeriesError):m.validate_bundle(value)

    def test_failure_latencies_are_excluded_and_unattempted_provider_has_no_zero_samples(self):
        value=fixture('later_transport');summary=value['facts']['tonapi_head']
        self.assertEqual(summary['attempt_count'],2);self.assertEqual(summary['success_count'],1)
        self.assertEqual(summary['error_count'],1);self.assertEqual(summary['p95_ms'],11)
        self.assertEqual(fixture('first_limited')['facts']['tonapi_head']['success_count'],0)

    def test_cli_replay_ignores_credentials_and_collision_or_invalid_rounds_precede_network(self):
        path=ROOT/'tests/fixtures/ton-provider-series/completed.json'
        with patch.object(p,'load_key',side_effect=AssertionError('credential read')),patch.object(m,'measure',side_effect=AssertionError('source capture')),contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(m.main(['--replay',str(path),'--tonapi-credentials','PRIVATE_SECRET']),0)
            self.assertEqual(m.main(['--capture','--output',str(path)]),2)
            self.assertEqual(m.main(['--capture','--rounds','61','--output','unused-provider-series.json']),2)
        result=out.getvalue();self.assertIn('"source_requests": 0',result)
        for forbidden in ['PRIVATE_SECRET','root_hash','api_key','Authorization']:self.assertNotIn(forbidden,result)

    def test_recorded_sixty_round_series_validates_with_sixty_successes_per_provider(self):
        path=ROOT/'tests/recorded/ton-provider-series/2026-12-11-provider-series-60.json'
        value=m.validate_bundle(json.loads(path.read_text()))
        self.assertEqual(value['facts']['request_count'],120)
        self.assertEqual(value['facts']['completed_rounds'],60)
        self.assertFalse(value['facts']['chain_verified'])
        for name in ['toncenter_head','tonapi_head']:
            summary=value['facts'][name]
            self.assertEqual(summary['success_count'],60)
            self.assertEqual(summary['error_count'],0)
            self.assertEqual(summary['rate_limited_count'],0)
            self.assertEqual(summary['head_regressions'],0)
            self.assertLess(summary['p95_ms'],summary['max_ms'])

    def test_recorded_series_has_twelve_successes_per_provider_and_unverified_chain(self):
        path=ROOT/'tests/recorded/ton-provider-series/2026-12-05-head-baseline.json'
        value=m.validate_bundle(json.loads(path.read_text()))
        self.assertEqual(value['dataset'],'recorded-ton-provider-series-v1')
        self.assertEqual(value['facts']['request_count'],24)
        self.assertEqual(value['facts']['completed_rounds'],12)
        self.assertFalse(value['facts']['chain_verified'])
        for name in ['toncenter_head','tonapi_head']:
            summary=value['facts'][name]
            self.assertEqual(summary['success_count'],12)
            self.assertEqual(summary['error_count'],0)
            self.assertEqual(summary['rate_limited_count'],0)
            self.assertEqual(summary['p95_ms'],summary['max_ms'])
            self.assertEqual(summary['p99_ms'],summary['max_ms'])


if __name__=='__main__':unittest.main()
