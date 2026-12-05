"""Cross-provider NFT facts must preserve domains and exclude all private payloads."""

import contextlib
import copy
import io
import json
from pathlib import Path
import unittest
from unittest.mock import MagicMock,patch
from urllib.parse import urlsplit,parse_qs

from jsonschema import Draft202012Validator
from ops import compare_ton_providers as p
from ops import compare_ton_nft as n

ROOT=Path(__file__).resolve().parents[2]
ADDRESS='0:'+'a'*64
COLLECTION='0:'+'b'*64
KEYS={'toncenter':'synthetic_center_key_only','tonapi':'synthetic_api_key_only'}


def fixture(name):return json.loads((ROOT/f'tests/fixtures/ton-nft-comparison/{name}.json').read_text())


def wire(operation):
    common={'address':ADDRESS.upper().replace('0:','0:'),'code_hash':'C'*64,'data_hash':'d'*64,
            'owner':{'address':'PRIVATE_SECRET'},'bidder':'PRIVATE_SECRET','metadata':{'sender':'PRIVATE_SECRET','message':'PRIVATE_SECRET','image':'https://untrusted.example/media'},
            'sale':{'beneficiary':'PRIVATE_SECRET'},'previews':[{'url':'https://untrusted.example/preview'}]}
    if operation=='toncenter_nft':
        common.update(index='9007199254740993',init=True,collection_address=COLLECTION,collection={'address':COLLECTION,'owner':'PRIVATE_SECRET'})
        return {'nft_items':[common],'address_book':{'PRIVATE_SECRET':{}}}
    common.update(index=9007199254740993,verified=True,collection={'address':COLLECTION,'name':'PRIVATE_SECRET','description':'PRIVATE_SECRET'})
    return common


class NFTComparisonTests(unittest.TestCase):
    def test_nine_synthetic_variants_preserve_partial_and_unavailable_evidence(self):
        Draft202012Validator.check_schema(n.validator().schema)
        paths=list((ROOT/'tests/fixtures/ton-nft-comparison').glob('*.json'));self.assertEqual(len(paths),9)
        for path in paths:
            value=n.validate_bundle(json.loads(path.read_text()));self.assertFalse(value['facts']['chain_verified'])
        self.assertEqual(fixture('wide_index')['facts']['index_agreement'],'unavailable')
        self.assertEqual(fixture('negative_index')['facts']['index_agreement'],'unavailable')
        self.assertEqual(fixture('data_changed')['facts']['status'],'mismatch')
        self.assertEqual(fixture('missing_facts')['facts']['status'],'partial')
        self.assertIsNone(fixture('missing_item')['snapshot']['calls'][0]['item'])

    def test_source_projection_keeps_exact_fields_and_discards_owner_metadata_media(self):
        for operation in ['toncenter_nft','tonapi_nft']:
            item=n.decode_item(json.dumps(wire(operation)).encode(),operation,ADDRESS)
            self.assertEqual(item['address'],ADDRESS);self.assertEqual(item['collection_address'],COLLECTION)
            self.assertEqual(item['source_index'],'9007199254740993')
            self.assertEqual(item['code_hash'],'c'*64)
            self.assertEqual(set(item),{'address','collection_address','source_index','index_domain','initialized','provider_collection_verified','code_hash','data_hash'})
            for forbidden in ['PRIVATE_SECRET','owner','sender','bidder','metadata','image','https://','sale']:
                self.assertNotIn(forbidden,json.dumps(item))
            if operation=='tonapi_nft':self.assertIsNone(item['initialized']);self.assertIs(item['provider_collection_verified'],True)
            else:self.assertTrue(item['initialized']);self.assertIsNone(item['provider_collection_verified'])

    def test_domain_limits_zero_and_missing_values_never_round_or_reinterpret(self):
        self.assertEqual(n.decimal_index(str((1<<256)-1),'uint256'),str((1<<256)-1))
        self.assertEqual(n.decimal_index(-(1<<63),'int64'),str(-(1<<63)))
        self.assertEqual(n.decimal_index((1<<63)-1,'int64'),str((1<<63)-1))
        self.assertEqual(n.decimal_index(0,'int64'),'0');self.assertEqual(n.decimal_index('0','uint256'),'0')
        self.assertIsNone(n.decimal_index(None,'int64'))
        for value,domain in [(str(1<<256),'uint256'),('-1','uint256'),('00','uint256'),(42,'uint256'),('42','int64'),(1<<63,'int64'),(-(1<<63)-1,'int64'),(42.0,'int64'),(True,'int64')]:
            with self.subTest(value=value,domain=domain),self.assertRaises(n.NFTError):n.decimal_index(value,domain)

    def test_request_identity_nested_parent_case_duplicates_and_shapes_fail_closed(self):
        for operation in ['toncenter_nft','tonapi_nft']:
            for kind in ['address','alias','duplicate','index','parent','flag']:
                value=wire(operation);row=value['nft_items'][0] if operation=='toncenter_nft' else value
                if kind=='address':row['address']='0:'+'f'*64
                elif kind=='alias':row['Address']=row.pop('address')
                elif kind=='index':row['index']=3.5
                elif kind=='parent':row['collection']={}
                elif kind=='flag':row['init' if operation=='toncenter_nft' else 'verified']=1
                data=json.dumps(value)
                if kind=='duplicate':data=data.replace('"address":','"address":"PRIVATE_SECRET","address":',1)
                with self.subTest(operation=operation,kind=kind),self.assertRaises(n.NFTError):n.decode_item(data.encode(),operation,ADDRESS)
        value=wire('toncenter_nft');value['nft_items'][0]['collection']['address']='0:'+'c'*64
        with self.assertRaises(n.NFTError):n.decode_item(json.dumps(value).encode(),'toncenter_nft',ADDRESS)
        value=wire('toncenter_nft');value['nft_items']*=2
        with self.assertRaises(n.NFTError):n.decode_item(json.dumps(value).encode(),'toncenter_nft',ADDRESS)
        self.assertIsNone(n.decode_item(b'{"nft_items":[]}','toncenter_nft',ADDRESS))
        value=wire('tonapi_nft');value['collection']=None;value['index']=None;value['verified']=None
        item=n.decode_item(json.dumps(value).encode(),'tonapi_nft',ADDRESS)
        self.assertIsNone(item['collection_address']);self.assertIsNone(item['source_index']);self.assertIsNone(item['provider_collection_verified'])

    def test_transport_uses_only_fixed_provider_hosts_and_exact_one_item_lookup(self):
        for operation in ['toncenter_nft','tonapi_nft']:
            conn=MagicMock();response=conn.getresponse.return_value;response.status=200;response.read.return_value=json.dumps(wire(operation)).encode()
            with patch.object(p.http.client,'HTTPSConnection',return_value=conn) as factory:
                result=n.request_item(operation,'synthetic_key_for_tests_only',ADDRESS)
            self.assertIsNone(result['error']);conn.request.assert_called_once();factory.assert_called_once()
            self.assertEqual(conn.request.call_args.args[0],'GET')
            path=conn.request.call_args.args[1];headers=conn.request.call_args.kwargs['headers']
            if operation=='toncenter_nft':
                self.assertEqual(factory.call_args.args,('toncenter.com',))
                self.assertEqual(urlsplit(path).path,'/api/v3/nft/items')
                self.assertEqual(parse_qs(urlsplit(path).query),{'address':[ADDRESS],'limit':['1'],'offset':['0']})
                self.assertEqual(headers['X-API-Key'],'synthetic_key_for_tests_only');self.assertNotIn('Authorization',headers)
            else:
                self.assertEqual(factory.call_args.args,('tonapi.io',));self.assertEqual(path,'/v2/nfts/'+ADDRESS)
                self.assertEqual(headers['Authorization'],'Bearer synthetic_key_for_tests_only');self.assertNotIn('X-API-Key',headers)
            self.assertNotIn('synthetic_key',json.dumps(result));self.assertNotIn('PRIVATE_SECRET',json.dumps(result))

    def test_errors_and_disallowed_origins_or_addresses_never_retry_or_fetch_media(self):
        for status,data,error in [(302,b'PRIVATE_SECRET','HTTP_UNAVAILABLE'),(404,b'PRIVATE_SECRET','HTTP_UNAVAILABLE'),(429,b'PRIVATE_SECRET','RATE_LIMITED'),(200,b'PRIVATE_SECRET','DECODE_UNAVAILABLE'),(200,b'x'*(p.MAX_BYTES+1),'DECODE_UNAVAILABLE')]:
            conn=MagicMock();response=conn.getresponse.return_value;response.status=status;response.read.return_value=data
            with patch.object(p.http.client,'HTTPSConnection',return_value=conn):result=n.request_item('tonapi_nft','synthetic_key_for_tests_only',ADDRESS)
            self.assertEqual(result['error'],error);self.assertIsNone(result['item']);conn.request.assert_called_once()
            if status!=200:response.read.assert_not_called()
            self.assertNotIn('PRIVATE_SECRET',json.dumps(result))
        with patch.object(p.http.client,'HTTPSConnection') as factory:
            for address in ['invalid',ADDRESS.upper(),'0:'+('a'*63),'https://untrusted.example']:
                with self.assertRaises(n.NFTError):n.request_item('tonapi_nft','synthetic_key_for_tests_only',address)
            for source,path in [('unknown','/v2/nfts/abc'),('tonapi','//untrusted.example')]:
                with self.assertRaises(p.ComparisonError):p.request_projection(source,'synthetic_key_for_tests_only','GET',path,lambda _:None)
            factory.assert_not_called()

    def test_capture_obeys_one_or_two_call_budget_and_stop_conditions(self):
        for name in ['matched','wide_index','negative_index','missing_facts','data_changed','missing_item','uninitialized','second_limited','first_unavailable']:
            value=fixture(name);calls=value['snapshot']['calls'];request=MagicMock(side_effect=copy.deepcopy(calls));sleep=MagicMock()
            actual=n.capture(ADDRESS,KEYS,request=request,sleep=sleep)
            self.assertEqual(actual['facts'],value['facts']);self.assertEqual(request.call_count,len(calls));self.assertEqual(sleep.call_count,len(calls)-1)
            for sent,call in zip(request.call_args_list,calls):self.assertEqual(sent.args,(call['operation'],KEYS[call['operation'].split('_')[0]],ADDRESS))
            self.assertTrue(all(sent.args==(4.2,) for sent in sleep.call_args_list))

    def test_rehashed_private_binding_domains_clock_summary_and_proof_tampering_fails(self):
        for kind in ['private','item_private','request','address','domain','overflow','uint_negative','flag','clock','fast','extra','missing_call','proof','facts','hash']:
            value=fixture('matched');snapshot=value['snapshot'];calls=snapshot['calls']
            if kind=='private':snapshot['bidder']='PRIVATE_SECRET'
            elif kind=='item_private':calls[1]['item']['metadata']={'owner':'PRIVATE_SECRET'}
            elif kind=='request':snapshot['nft_address']='0:'+'f'*64
            elif kind=='address':calls[1]['item']['address']='0:'+'f'*64
            elif kind=='domain':calls[1]['item']['index_domain']='uint256'
            elif kind=='overflow':calls[1]['item']['source_index']=str(1<<63)
            elif kind=='uint_negative':calls[0]['item']['source_index']='-1'
            elif kind=='flag':calls[1]['item']['initialized']=True
            elif kind=='clock':calls[1]['observed_at']='2026-12-04T00:00:00Z'
            elif kind=='fast':calls[1]['observed_at']='2026-12-05T00:00:01Z'
            elif kind=='extra':calls.append(copy.deepcopy(calls[1]))
            elif kind=='missing_call':calls.pop()
            elif kind=='proof':value['facts']['chain_verified']=True
            elif kind=='facts':value['facts']['index_agreement']='unavailable'
            else:value['snapshot_sha256']='0'*64
            if kind!='hash':value['snapshot_sha256']=p.canonical_digest(snapshot)
            with self.subTest(kind=kind),self.assertRaises(n.NFTError):n.validate_bundle(value)

    def test_cli_replay_is_offline_and_bad_context_or_output_precedes_credentials(self):
        path=ROOT/'tests/fixtures/ton-nft-comparison/wide_index.json'
        with patch.object(p,'load_key',side_effect=AssertionError('credentials read')),patch.object(n,'capture',side_effect=AssertionError('network capture')),contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(n.main(['--replay',str(path),'--tonapi-credentials','PRIVATE_SECRET']),0)
            self.assertEqual(n.main(['--capture',ADDRESS,'--output',str(path)]),2)
            self.assertEqual(n.main(['--capture','invalid','--output','unused-new-nft-file.json']),2)
        text=out.getvalue();self.assertIn('"source_requests": 0',text)
        for forbidden in ['PRIVATE_SECRET',ADDRESS,'root_hash','api_key','source_index','code_hash"']:
            self.assertNotIn(forbidden,text)

    def test_recorded_gift_keeps_negative_int64_distinct_from_full_uint256_index(self):
        path=ROOT/'tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json'
        value=n.validate_bundle(json.loads(path.read_text()))
        self.assertEqual(value['dataset'],'recorded-ton-nft-comparison-v1')
        self.assertEqual(value['facts']['status'],'partial')
        self.assertEqual(value['facts']['index_agreement'],'unavailable')
        self.assertFalse(value['facts']['chain_verified'])
        first,second=(call['item'] for call in value['snapshot']['calls'])
        self.assertGreater(int(first['source_index']),(1<<63)-1)
        self.assertEqual(second['source_index'],'-3824455680331982542')
        self.assertEqual(first['index_domain'],'uint256');self.assertEqual(second['index_domain'],'int64')
        for key in ['address','collection_address','code_hash','data_hash']:self.assertEqual(first[key],second[key])


if __name__=='__main__':unittest.main()
