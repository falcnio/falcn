"""Provider block agreement is distinct from deployment/consensus proof."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT=Path(__file__).resolve().parents[2]


class AccountCodeContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schema=json.loads((ROOT/'api/schemas/toncenter-code.schema.json').read_text())
        Draft202012Validator.check_schema(schema)
        cls.validator=Draft202012Validator(schema,format_checker=FormatChecker())
        cls.example=json.loads((ROOT/'tests/fixtures/toncenter-code/matched_library.json').read_text())

    def test_six_synthetic_states_are_closed_and_never_verified_deployments(self):
        paths=list((ROOT/'tests/fixtures/toncenter-code').glob('*.json'))
        self.assertEqual(len(paths),6)
        for path in paths:
            value=json.loads(path.read_text());self.validator.validate(value)
            self.assertEqual(value['dataset'],'synthetic-toncenter-code-v1')
            self.assertIs(value['facts']['deployment_verified'],False)
            self.assertEqual(value['facts']['outcome'],'unavailable')

    def test_recorded_sample_retains_only_provider_block_code_evidence(self):
        value=json.loads((ROOT/'tests/recorded/ton-code/2026-12-05-nft-code.json').read_text())
        self.validator.validate(value)
        self.assertEqual(value['dataset'],'recorded-toncenter-code-v1')
        snapshot=value['snapshot'];block=snapshot['account_code']['block']
        for key in ['workchain','seqno','root_hash']:
            self.assertEqual(block[key],snapshot['head'][key])
        self.assertEqual(value['facts'],{
            'status':'catalog_matched','reason':'provider_code_hash_matches_reference',
            'deployment_verified':False,'outcome':'unavailable'})
        self.assertEqual(snapshot['account_code']['code']['code_hash'],
                         self.example['snapshot']['account_code']['code']['code_hash'])

    def test_storage_owner_balance_and_raw_code_fields_are_excluded(self):
        for location,key in [('root','raw_response'),('account_code','data'),('account_code','balance'),
                             ('account_code','owner'),('account_code','bidder'),('code','boc'),
                             ('code','bytes'),('facts','finality'),('facts','freshness')]:
            value=copy.deepcopy(self.example)
            target=value if location=='root' else value['facts'] if location=='facts' else value['snapshot']['account_code']['code'] if location=='code' else value['snapshot']['account_code']
            target[key]='PRIVATE_SECRET'
            with self.subTest(location=location,key=key),self.assertRaises(ValidationError):self.validator.validate(value)

    def test_code_graph_counts_hashes_and_nullable_fields_keep_types(self):
        for key,value in [('code_hash','bad'),('cell_count',0),('cell_count',2049),('byte_length',262145),
                          ('depth',1025),('library_references',2049)]:
            sample=copy.deepcopy(self.example);sample['snapshot']['account_code']['code'][key]=value
            with self.subTest(key=key),self.assertRaises(ValidationError):self.validator.validate(sample)
        for key in ['state','suspended','code','reference']:
            sample=copy.deepcopy(self.example);del sample['snapshot']['account_code'][key]
            with self.subTest(key=key),self.assertRaises(ValidationError):self.validator.validate(sample)
        code=self.example['snapshot']['account_code']['code']
        self.assertNotEqual(code['code_hash'],code['root_library_hash'])

    def test_request_block_and_endpoint_shapes_do_not_allow_unanchored_fallback(self):
        for key,value in [('workchain',0),('seqno',0),('shard','1'),('root_hash','bad')]:
            sample=copy.deepcopy(self.example);sample['snapshot']['account_code']['block'][key]=value
            with self.subTest(key=key),self.assertRaises(ValidationError):self.validator.validate(sample)
        for mutate in ['extra_call','wrong_endpoint','missing_call']:
            sample=copy.deepcopy(self.example);calls=sample['snapshot']['calls']
            if mutate=='extra_call':calls.append(copy.deepcopy(calls[0]))
            elif mutate=='wrong_endpoint':calls[1]['endpoint']='/api/v2/getAddressState'
            else:calls.pop()
            with self.subTest(mutate=mutate),self.assertRaises(ValidationError):self.validator.validate(sample)

    def test_missing_and_inactive_states_cannot_claim_catalog_or_lifecycle_proof(self):
        for name in ['inactive','suspended','missing_code','missing_suspension']:
            value=json.loads((ROOT/f'tests/fixtures/toncenter-code/{name}.json').read_text())
            self.assertIsNone(value['snapshot']['account_code']['code'])
            value['facts']['status']='catalog_matched'
            with self.subTest(name=name),self.assertRaises(ValidationError):self.validator.validate(value)
        for key,value in [('deployment_verified',True),('outcome','sold')]:
            sample=copy.deepcopy(self.example);sample['facts'][key]=value
            with self.subTest(key=key),self.assertRaises(ValidationError):self.validator.validate(sample)

    def test_independent_oracle_vectors_cover_header_variants_and_public_code(self):
        vectors=json.loads((ROOT/'tests/fixtures/ton-code-boc/vectors.json').read_text())
        self.assertEqual(vectors['oracle'],{'package':'@ton/core','version':'0.63.1'})
        self.assertEqual(len(vectors['vectors']),32)
        matched=[v for v in vectors['vectors'] if v['name'].startswith('library_reference')]
        self.assertEqual(len(matched),4)
        self.assertTrue(all(v['expected']['code_hash']==self.example['snapshot']['account_code']['code']['code_hash'] for v in matched))


if __name__=='__main__':unittest.main()
