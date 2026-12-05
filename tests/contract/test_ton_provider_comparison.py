"""Keep provider credentials and account data outside bounded block evidence."""

import base64
import contextlib
import copy
import io
import json
from pathlib import Path
import ssl
import tempfile
import unittest
from unittest.mock import MagicMock, patch

from jsonschema import Draft202012Validator
from ops import compare_ton_providers as p

ROOT = Path(__file__).resolve().parents[2]


def fixture(name):
    return json.loads((ROOT/f'tests/fixtures/ton-provider-comparison/{name}.json').read_text())


def wire(provider='tonapi', seqno=100, operation=None):
    value = {'workchain_id' if provider=='tonapi' else 'workchain':-1,
             'shard':p.SHARD if operation=='toncenter_block' else '8000000000000000',
             'seqno':seqno,'root_hash':'a'*64,'file_hash':'b'*64,
             'created_by':'PRIVATE_SECRET','owner':'PRIVATE_SECRET',
             'value_flow':{'owner':'PRIVATE_SECRET'},'raw_state':'PRIVATE_SECRET'}
    return value


class ProviderComparisonTests(unittest.TestCase):
    def test_seven_fixture_states_replay_without_claiming_proof_or_freshness(self):
        paths = list((ROOT/'tests/fixtures/ton-provider-comparison').glob('*.json'))
        self.assertEqual(len(paths),7)
        Draft202012Validator.check_schema(p.validator().schema)
        for path in paths:
            value = p.validate_bundle(json.loads(path.read_text()))
            self.assertIs(value['facts']['chain_verified'],False)
            self.assertNotIn('fresh',json.dumps(value))
        self.assertEqual(fixture('tonapi_ahead')['facts']['head_seqno_delta'],2)
        self.assertEqual(fixture('toncenter_ahead')['facts']['head_seqno_delta'],-2)

    def test_source_projection_normalizes_hashes_and_discards_all_other_fields(self):
        for provider in ['tonapi','toncenter']:
            value = wire(provider)
            value['root_hash'] = base64.b64encode(bytes.fromhex('a'*64)).decode()
            source = value if provider=='tonapi' else {'last':value,'address_book':'PRIVATE_SECRET'}
            result = p.decode_block(json.dumps(source).encode(),provider+'_head',None)
            self.assertEqual(result['root_hash'],'a'*64)
            self.assertEqual(set(result),{'workchain','shard','seqno','root_hash','file_hash'})
            self.assertNotIn('PRIVATE_SECRET',json.dumps(result))
        value = {'ok':True,'result':wire('toncenter',operation='toncenter_block')}
        self.assertEqual(p.decode_block(json.dumps(value).encode(),'toncenter_block',100)['seqno'],100)

    def test_shard_encodings_are_specific_to_each_api_operation(self):
        # Observed first-party v3 head is hex, unlike v2 lookup's signed decimal.
        value=wire('toncenter');value['shard']=p.SHARD
        with self.assertRaises(p.ComparisonError):p.decode_block(json.dumps({'last':value}).encode(),'toncenter_head',None)
        value=wire('toncenter')
        with self.assertRaises(p.ComparisonError):p.decode_block(json.dumps({'ok':True,'result':value}).encode(),'toncenter_block',100)

    def test_recorded_unavailable_and_aligned_samples_keep_exact_observed_facts(self):
        folder=ROOT/'tests/recorded/ton-provider-comparison'
        initial=p.validate_bundle(json.loads((folder/'2026-12-05-masterchain.json').read_text()))
        aligned=p.validate_bundle(json.loads((folder/'2026-12-05-masterchain-aligned.json').read_text()))
        self.assertEqual(initial['facts']['status'],'unavailable')
        self.assertEqual(len(initial['snapshot']['calls']),1)
        self.assertEqual(initial['snapshot']['calls'][0]['error'],'DECODE_UNAVAILABLE')
        self.assertIsNone(initial['snapshot']['calls'][0]['block'])
        self.assertEqual(aligned['facts']['status'],'matched')
        self.assertEqual(aligned['snapshot']['calls'][0]['block'],aligned['snapshot']['calls'][2]['block'])
        self.assertEqual(aligned['facts']['comparison_seqno'],109772527)
        self.assertFalse(aligned['facts']['chain_verified'])

    def test_invalid_missing_alias_duplicate_and_wrong_height_blocks_fail_closed(self):
        for key, replacement in [('seqno',True),('seqno',0),('workchain_id',0),('shard',p.SHARD),('root_hash',None),('file_hash','invalid')]:
            value = wire(); value[key] = replacement
            with self.subTest(key=key),self.assertRaises(p.ComparisonError): p.decode_block(json.dumps(value).encode(),'tonapi_head',None)
        raw = json.dumps(wire()).encode()
        for bad in [raw.replace(b'"seqno": 100',b'"Seqno":100'),raw.replace(b'"seqno": 100',b'"seqno":100,"seqno":100'),b'{}',b'['*34+b'0'+b']'*34,b'x'*(p.MAX_BYTES+1),b'{"seqno":NaN}']:
            with self.assertRaises(p.ComparisonError): p.decode_block(bad,'tonapi_head',None)
        with self.assertRaises(p.ComparisonError): p.decode_block(raw,'tonapi_block',99)

    def test_tls_fixed_hosts_auth_routing_and_exact_lookup_payloads(self):
        for operation in p.OPERATIONS:
            provider,host,method,path = p.OPERATIONS[operation]
            conn = MagicMock(); response = conn.getresponse.return_value; response.status = 200
            source = wire(provider,operation=operation)
            if operation=='toncenter_head': source={'last':source}
            elif operation=='toncenter_block': source={'ok':True,'result':source}
            response.read.return_value=json.dumps(source).encode()
            with patch.object(p.http.client,'HTTPSConnection',return_value=conn) as factory:
                result=p.request_block(operation,'synthetic_key_for_tests_only',None if operation.endswith('_head') else 100)
            self.assertIsNone(result['error'])
            self.assertEqual(factory.call_args.args,(host,))
            context=factory.call_args.kwargs['context']
            self.assertEqual(context.minimum_version,ssl.TLSVersion.TLSv1_3)
            self.assertTrue(context.check_hostname);self.assertEqual(context.verify_mode,ssl.CERT_REQUIRED)
            sent=conn.request.call_args
            self.assertEqual(sent.args[0],method)
            headers=sent.kwargs['headers']
            if provider=='tonapi':
                self.assertEqual(headers['Authorization'],'Bearer synthetic_key_for_tests_only');self.assertNotIn('X-API-Key',headers)
            else:self.assertEqual(headers['X-API-Key'],'synthetic_key_for_tests_only');self.assertNotIn('Authorization',headers)
            if operation=='tonapi_block':self.assertEqual(sent.args[1],'/v2/blockchain/blocks/(-1,8000000000000000,100)')
            if operation=='toncenter_block':self.assertEqual(json.loads(sent.kwargs['body']),{'workchain':-1,'shard':p.SHARD,'seqno':100})
            self.assertNotIn('synthetic_key',json.dumps(result));conn.close.assert_called_once()

    def test_http_redirect_limit_decode_and_transport_errors_never_retry_or_log_bodies(self):
        for status,data,error in [(302,b'PRIVATE_SECRET','HTTP_UNAVAILABLE'),(401,b'PRIVATE_SECRET','HTTP_UNAVAILABLE'),(429,b'PRIVATE_SECRET','RATE_LIMITED'),(200,b'PRIVATE_SECRET','DECODE_UNAVAILABLE'),(200,b'x'*(p.MAX_BYTES+1),'DECODE_UNAVAILABLE')]:
            conn=MagicMock();conn.getresponse.return_value.status=status;conn.getresponse.return_value.read.return_value=data
            with patch.object(p.http.client,'HTTPSConnection',return_value=conn):result=p.request_block('tonapi_head','synthetic_key_for_tests_only')
            self.assertEqual(result['error'],error);self.assertIsNone(result['block']);conn.request.assert_called_once()
            if status!=200:conn.getresponse.return_value.read.assert_not_called()
            self.assertNotIn('PRIVATE_SECRET',json.dumps(result))
        conn=MagicMock();conn.request.side_effect=OSError('PRIVATE_SECRET')
        with patch.object(p.http.client,'HTTPSConnection',return_value=conn):result=p.request_block('tonapi_head','synthetic_key_for_tests_only')
        self.assertEqual(result['error'],'TRANSPORT_UNAVAILABLE');self.assertIsNone(result['http_status']);self.assertNotIn('PRIVATE_SECRET',json.dumps(result))

    def test_capture_uses_common_lower_height_and_stops_at_first_error(self):
        for name in ['tonapi_ahead','toncenter_ahead','equal_heads','hash_mismatch','tonapi_limited','lookup_unavailable','toncenter_unavailable']:
            calls=fixture(name)['snapshot']['calls'];request=MagicMock(side_effect=copy.deepcopy(calls));sleep=MagicMock()
            value=p.capture({'tonapi':'synthetic_api_key','toncenter':'synthetic_center_key'},request=request,sleep=sleep)
            self.assertEqual(value['facts'],fixture(name)['facts'])
            self.assertEqual(request.call_count,len(calls));self.assertEqual(sleep.call_count,len(calls)-1)
            for sent,call in zip(request.call_args_list,calls):
                self.assertEqual(sent.args[0],call['operation']);self.assertEqual(sent.args[2],call['requested_seqno'])
            self.assertTrue(all(call.args==(4.2,) for call in sleep.call_args_list))

    def test_rehashed_semantic_and_private_tampering_is_rejected(self):
        for scenario in ['unknown','block_private','order','requested','height','clock','delta','proof','float','error','extra']:
            value=fixture('tonapi_ahead');calls=value['snapshot']['calls']
            if scenario=='unknown':value['snapshot']['owner']='PRIVATE_SECRET'
            elif scenario=='block_private':calls[0]['block']['created_by']='PRIVATE_SECRET'
            elif scenario=='order':calls[0]['operation']='tonapi_head'
            elif scenario=='requested':calls[2]['requested_seqno']=101
            elif scenario=='height':calls[2]['block']['seqno']=101
            elif scenario=='clock':calls[2]['observed_at']='2026-12-04T00:00:00Z'
            elif scenario=='delta':value['facts']['head_seqno_delta']=0
            elif scenario=='proof':value['facts']['chain_verified']=True
            elif scenario=='float':calls[0]['block']['seqno']=100.0
            elif scenario=='error':calls[0].update(error='RATE_LIMITED',http_status=429,block=None)
            else:calls.append(copy.deepcopy(calls[2]))
            value['snapshot_sha256']=p.canonical_digest(value['snapshot'])
            with self.subTest(scenario=scenario),self.assertRaises(p.ComparisonError):p.validate_bundle(value)

    def test_credentials_stay_external_and_bound_to_the_intended_provider(self):
        with self.assertRaises(p.ComparisonError):p.load_key(ROOT/'secrets.json','tonapi')
        with tempfile.TemporaryDirectory() as temp:
            path=Path(temp)/'credentials.json'
            for provider in ['tonapi','toncenter']:
                path.write_text(json.dumps({'schema_version':1,'chain':{'provider':provider,'api_key':'synthetic_key_for_tests_only'}}))
                self.assertEqual(p.load_key(path,provider),'synthetic_key_for_tests_only')
                with self.assertRaises(p.ComparisonError):p.load_key(path,'toncenter' if provider=='tonapi' else 'tonapi')
            path.write_bytes(b' '*65537)
            with self.assertRaises(p.ComparisonError):p.load_key(path,'tonapi')

    def test_cli_replay_is_offline_and_existing_output_refused_before_credentials(self):
        path=ROOT/'tests/fixtures/ton-provider-comparison/tonapi_ahead.json'
        with patch.object(p,'load_key',side_effect=AssertionError('credential read')),patch.object(p,'capture',side_effect=AssertionError('network capture')),contextlib.redirect_stdout(io.StringIO()) as output:
            self.assertEqual(p.main(['--replay',str(path),'--tonapi-credentials','PRIVATE_SECRET']),0)
            self.assertEqual(p.main(['--capture','--output',str(path)]),2)
        value=output.getvalue();self.assertIn('"source_requests": 0',value)
        for forbidden in ['PRIVATE_SECRET','root_hash','file_hash','api_key']:self.assertNotIn(forbidden,value)


if __name__=='__main__':unittest.main()
