"""Numeric getter facts have no owner/content slots or chain-proof authority."""
import copy
import json
from pathlib import Path
import unittest
from jsonschema import Draft202012Validator,FormatChecker,ValidationError
ROOT=Path(__file__).resolve().parents[2]
class TonAPIGetterContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema=json.loads((ROOT/'api/schemas/tonapi-nft-getter.schema.json').read_text());Draft202012Validator.check_schema(cls.schema)
        cls.validator=Draft202012Validator(cls.schema,format_checker=FormatChecker());cls.example=json.loads((ROOT/'tests/fixtures/tonapi-nft-getter/matched.json').read_text())
    def test_seven_synthetic_states_keep_exact_large_strings_and_false_proof(self):
        paths=list((ROOT/'tests/fixtures/tonapi-nft-getter').glob('*.json'));self.assertEqual(len(paths),7)
        for path in paths:
            value=json.loads(path.read_text());self.validator.validate(value);self.assertFalse(value['facts']['chain_verified']);self.assertEqual(value['dataset'],'synthetic-tonapi-nft-getter-v1')
        self.assertGreater(int(self.example['snapshot']['state']['index']),1<<63)
    def test_private_raw_enriched_fields_are_closed_everywhere(self):
        for location in [(),('snapshot',),('snapshot','state'),('snapshot','binding'),('snapshot','call'),('facts',)]:
            for key in ['owner','content','decoded','stack','boc','bidder']:
                value=copy.deepcopy(self.example);target=value
                for part in location:target=target[part]
                target[key]='PRIVATE_SECRET'
                with self.subTest(location=location,key=key),self.assertRaises(ValidationError):self.validator.validate(value)
    def test_failure_requires_nulls_and_known_method_only(self):
        value=json.loads((ROOT/'tests/fixtures/tonapi-nft-getter/failed.json').read_text());self.assertIsNone(value['snapshot']['state']['index']);value['snapshot']['state']['index']='0'
        with self.assertRaises(ValidationError):self.validator.validate(value)
        value=copy.deepcopy(self.example);value['snapshot']['call']['endpoint']='/v2/blockchain/message'
        with self.assertRaises(ValidationError):self.validator.validate(value)
    def test_missing_nullable_fields_and_proof_claims_are_rejected(self):
        for key in ['index','initialized','collection_address']:
            value=copy.deepcopy(self.example);del value['snapshot']['state'][key]
            with self.subTest(key=key),self.assertRaises(ValidationError):self.validator.validate(value)
        value=copy.deepcopy(self.example);value['facts']['chain_verified']=True
        with self.assertRaises(ValidationError):self.validator.validate(value)
    def test_recorded_getter_preserves_full_index_and_parent_from_independent_item_facts(self):
        value=json.loads((ROOT/'tests/recorded/tonapi-nft-getter/2026-12-05-ChillFlame-337.json').read_text());self.validator.validate(value)
        indexed=json.loads((ROOT/'tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json').read_text())['snapshot']['calls'][0]['item']
        self.assertEqual(value['dataset'],'recorded-tonapi-nft-getter-v1');self.assertEqual(value['facts']['status'],'matched');self.assertFalse(value['facts']['chain_verified'])
        self.assertEqual(value['snapshot']['state']['index'],indexed['source_index'])
        self.assertEqual(value['snapshot']['state']['collection_address'],indexed['collection_address'])
        self.assertEqual(value['snapshot']['binding']['nft_address'],indexed['address'])
if __name__=='__main__':unittest.main()
