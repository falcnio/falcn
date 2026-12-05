"""Code-bound numeric getter evidence must not become deployment/lifecycle proof."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]


class AuctionCaptureContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = json.loads((ROOT/'api/schemas/ton-auction-capture.schema.json').read_text())
        Draft202012Validator.check_schema(cls.schema)
        cls.validator = Draft202012Validator(cls.schema, format_checker=FormatChecker())
        cls.example = json.loads((ROOT/'tests/fixtures/ton-auction-capture/observed.json').read_text())

    def test_synthetic_variants_preserve_two_or_three_calls_and_unavailable_proof(self):
        paths = list((ROOT/'tests/fixtures/ton-auction-capture').glob('*.json'))
        self.assertEqual(len(paths), 9)
        for path in paths:
            value = json.loads(path.read_text()); self.validator.validate(value)
            self.assertEqual(value['dataset'], 'synthetic-ton-auction-capture-v1')
            self.assertFalse(value['facts']['deployment_verified'])
            self.assertEqual(value['facts']['outcome'], 'unavailable')
            snapshot = value['snapshot']
            self.assertEqual(len(snapshot['code']['snapshot']['calls']), 2)
            self.assertEqual(len(snapshot['calls']), int(snapshot['getter'] is not None))

    def test_embedded_code_contract_matches_independent_source_schema(self):
        code = json.loads((ROOT/'api/schemas/toncenter-code.schema.json').read_text())
        code.pop('$schema'); code.pop('$id'); definitions = code.pop('$defs')
        self.assertEqual(self.schema['$defs']['CodeBundle'], code)
        for name, definition in definitions.items():
            self.assertEqual(self.schema['$defs'][name], definition)

    def test_recorded_no_auction_response_binds_to_code_without_lifecycle_inference(self):
        value = json.loads((ROOT/'tests/recorded/ton-auction-capture/2026-12-05-nft-auction.json').read_text())
        self.validator.validate(value)
        self.assertEqual(value['dataset'], 'recorded-ton-auction-capture-v1')
        snapshot = value['snapshot']; code = snapshot['code']['snapshot']
        self.assertEqual(snapshot['getter']['block'], code['account_code']['block'])
        for key in ['workchain','seqno','root_hash']:
            self.assertEqual(snapshot['getter']['block'][key], code['head'][key])
        self.assertEqual(snapshot['getter']['state'], {
            'exit_code':219,'bid':None,'bid_ts':None,'min_bid':None,'end_time_unix':None})
        self.assertEqual(value['facts'], {
            'status':'unavailable','reason':'no_auction_reported',
            'deployment_verified':False,'outcome':'unavailable'})

    def test_private_and_raw_payload_fields_are_rejected_at_every_level(self):
        paths = [(), ('snapshot',), ('snapshot','getter'), ('snapshot','getter','state'),
                 ('snapshot','getter','block'), ('snapshot','code'),
                 ('snapshot','code','snapshot','account_code'), ('facts',)]
        for location in paths:
            for field in ['bidder', 'owner', 'raw_response', 'stack', 'data', 'boc']:
                value = copy.deepcopy(self.example); target = value
                for key in location: target = target[key]
                target[field] = 'PRIVATE_SECRET'
                with self.subTest(location=location,field=field), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_unknown_or_missing_code_never_allows_getter_or_observed_facts(self):
        for name in ['unrecognized','inactive','suspended','missing_code','missing_suspension']:
            value = json.loads((ROOT/f'tests/fixtures/ton-auction-capture/{name}.json').read_text())
            self.assertIsNone(value['snapshot']['getter'])
            value['snapshot']['getter'] = copy.deepcopy(self.example['snapshot']['getter'])
            value['snapshot']['calls'] = copy.deepcopy(self.example['snapshot']['calls'])
            with self.subTest(name=name), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_failed_and_absent_auction_states_cannot_fabricate_zero_or_outcome(self):
        for name in ['no_auction','failed']:
            value = json.loads((ROOT/f'tests/fixtures/ton-auction-capture/{name}.json').read_text())
            self.assertIsNone(value['snapshot']['getter']['state']['bid'])
            value['snapshot']['getter']['state']['bid'] = '0'
            with self.subTest(name=name), self.assertRaises(ValidationError):
                self.validator.validate(value)
        for key, fact in [('deployment_verified', True), ('outcome', 'sold'), ('reason','no_auction_reported')]:
            value = copy.deepcopy(self.example); value['facts'][key] = fact
            with self.subTest(key=key), self.assertRaises(ValidationError): self.validator.validate(value)

    def test_call_block_required_fields_and_dataset_pairs_are_closed(self):
        for key in ['block', 'state']:
            value = copy.deepcopy(self.example); del value['snapshot']['getter'][key]
            with self.subTest(key=key), self.assertRaises(ValidationError): self.validator.validate(value)
        for field, replacement in [('workchain',0), ('seqno',0), ('shard','1'), ('root_hash','invalid')]:
            value = copy.deepcopy(self.example); value['snapshot']['getter']['block'][field] = replacement
            with self.subTest(field=field), self.assertRaises(ValidationError): self.validator.validate(value)
        for mutate in ['missing_call','extra_call','endpoint','dataset','missing_getter']:
            value = copy.deepcopy(self.example)
            if mutate == 'missing_call': value['snapshot']['calls'] = []
            elif mutate == 'extra_call': value['snapshot']['calls'] *= 2
            elif mutate == 'endpoint': value['snapshot']['calls'][0]['endpoint'] = '/api/v2/getAddressInformation'
            elif mutate == 'dataset': value['dataset'] = 'recorded-ton-auction-capture-v1'
            else: del value['snapshot']['getter']
            with self.subTest(mutate=mutate), self.assertRaises(ValidationError): self.validator.validate(value)


if __name__ == '__main__': unittest.main()
