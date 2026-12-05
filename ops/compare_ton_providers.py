"""Opt-in three-read masterchain comparison; no account data or polling."""

import argparse
import base64
import datetime as dt
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import ssl
import sys
import time

from jsonschema import Draft202012Validator, FormatChecker

ROOT = Path(__file__).resolve().parents[1]
MAX_BYTES = 1024 * 1024
SHARD = '-9223372036854775808'
OPERATIONS = {
    'toncenter_head': ('toncenter', 'toncenter.com', 'GET', '/api/v3/masterchainInfo'),
    'tonapi_head': ('tonapi', 'tonapi.io', 'GET', '/v2/blockchain/masterchain-head'),
    'toncenter_block': ('toncenter', 'toncenter.com', 'POST', '/api/v2/lookupBlock'),
    'tonapi_block': ('tonapi', 'tonapi.io', 'GET', '/v2/blockchain/blocks/'),
}


class ComparisonError(ValueError):
    def __init__(self):
        super().__init__('Provider comparison unavailable')


def parse_json(data):
    def unique(pairs):
        value = {}
        for key, item in pairs:
            if key in value: raise ComparisonError()
            value[key] = item
        return value
    if not isinstance(data, bytes) or len(data) > MAX_BYTES: raise ComparisonError()
    try:
        value = json.loads(data.decode('utf-8'), object_pairs_hook=unique,
                           parse_constant=lambda _: (_ for _ in ()).throw(ComparisonError()))
        pending = [(value, 0)]
        while pending:
            node, depth = pending.pop()
            if depth > 32: raise ComparisonError()
            if isinstance(node, dict): pending.extend((v, depth+1) for v in node.values())
            elif isinstance(node, list): pending.extend((v, depth+1) for v in node)
        return value
    except (ValueError, UnicodeError, RecursionError):
        raise ComparisonError() from None


def selected(value, names):
    if not isinstance(value, dict): raise ComparisonError()
    for key in value:
        if key not in names and key.casefold() in {name.casefold() for name in names}: raise ComparisonError()
    return {name: value.get(name) for name in names}


def hash_value(value):
    if not isinstance(value, str): raise ComparisonError()
    if re.fullmatch('[0-9a-fA-F]{64}', value): return value.lower()
    try:
        if not re.fullmatch('[A-Za-z0-9_+/=-]{43,44}', value): raise ComparisonError()
        raw = base64.b64decode(value + '=' * (-len(value) % 4), altchars=b'-_', validate=True)
        if len(raw) != 32: raise ComparisonError()
        return raw.hex()
    except ValueError:
        raise ComparisonError() from None


def block_value(value, operation):
    provider = OPERATIONS[operation][0]
    workchain = 'workchain_id' if provider == 'tonapi' else 'workchain'
    v = selected(value, [workchain, 'shard', 'seqno', 'root_hash', 'file_hash'])
    # Toncenter v3 and TonAPI use hexadecimal; Toncenter v2 uses signed decimal.
    shard = SHARD if operation == 'toncenter_block' else '8000000000000000'
    if type(v[workchain]) is not int or v[workchain] != -1 or v['shard'] != shard or type(v['seqno']) is not int or not 1 <= v['seqno'] <= 2147483647:
        raise ComparisonError()
    return {'workchain': -1, 'shard': SHARD, 'seqno': v['seqno'],
            'root_hash': hash_value(v['root_hash']), 'file_hash': hash_value(v['file_hash'])}


def decode_block(data, operation, requested_seqno):
    value = parse_json(data)
    if operation == 'toncenter_head': value = selected(value, ['last'])['last']
    elif operation == 'toncenter_block':
        value = selected(value, ['ok', 'result'])
        if value['ok'] is not True: raise ComparisonError()
        value = value['result']
    block = block_value(value, operation)
    if requested_seqno is not None and block['seqno'] != requested_seqno: raise ComparisonError()
    return block


def request_block(operation, key, requested_seqno=None):
    provider, _, method, path = OPERATIONS[operation]
    if operation.endswith('_head') != (requested_seqno is None) or requested_seqno is not None and (type(requested_seqno) is not int or not 1 <= requested_seqno <= 2147483647):
        raise ComparisonError()
    body = None
    if operation == 'tonapi_block': path += f'(-1,8000000000000000,{requested_seqno})'
    if operation == 'toncenter_block': body = json.dumps({'workchain': -1, 'shard': SHARD, 'seqno': requested_seqno})
    result = request_projection(provider, key, method, path,
                                lambda data: decode_block(data,operation,requested_seqno), body)
    return {'operation': operation, 'requested_seqno': requested_seqno, **{k:v for k,v in result.items() if k!='value'}, 'block': result['value']}


def request_projection(provider, key, method, path, decode, body=None):
    # Fixed origins and credential routing shared by the bounded development tools.
    if provider not in ('toncenter','tonapi') or method not in ('GET','POST') or not isinstance(path,str) or not path.startswith('/') or path.startswith('//') or not isinstance(key,str) or not re.fullmatch('[A-Za-z0-9_-]{16,256}',key):
        raise ComparisonError()
    host = 'toncenter.com' if provider == 'toncenter' else 'tonapi.io'
    headers = {'Accept': 'application/json', 'User-Agent': 'Lochin-Provider-Comparison/1'}
    headers['Authorization' if provider == 'tonapi' else 'X-API-Key'] = 'Bearer ' + key if provider == 'tonapi' else key
    if body is not None: headers['Content-Type'] = 'application/json'
    context = ssl.create_default_context()
    context.minimum_version = ssl.TLSVersion.TLSv1_3
    connection = http.client.HTTPSConnection(host, timeout=15, context=context)
    call = {'observed_at': None, 'elapsed_ms': None, 'http_status': None, 'error': None, 'value': None}
    started = time.perf_counter()
    try:
        connection.request(method, path, body=body, headers=headers)
        response = connection.getresponse()
        call['http_status'] = response.status
        if response.status != 200:
            call['error'] = 'RATE_LIMITED' if response.status == 429 else 'HTTP_UNAVAILABLE'
        else:
            call['value'] = decode(response.read(MAX_BYTES + 1))
    except (OSError, http.client.HTTPException):
        call['error'] = 'TRANSPORT_UNAVAILABLE'
    except (ComparisonError, ValueError, RecursionError):
        call['error'] = 'DECODE_UNAVAILABLE'
    finally:
        call['observed_at'] = dt.datetime.now(dt.UTC).isoformat(timespec='microseconds').replace('+00:00', 'Z')
        call['elapsed_ms'] = round((time.perf_counter() - started) * 1000, 2)
        connection.close()
    return call


def canonical_digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':'), allow_nan=False).encode()).hexdigest()


def facts_for(snapshot):
    calls = snapshot['calls']
    facts = {'status': 'unavailable', 'reason': 'provider_request_unavailable',
             'head_seqno_delta': None, 'comparison_seqno': None, 'chain_verified': False}
    previous = None
    for i, call in enumerate(calls):
        expected = ['toncenter_head', 'tonapi_head'][i] if i < 2 else ('tonapi_block' if calls[1]['block']['seqno'] >= calls[0]['block']['seqno'] else 'toncenter_block')
        if call['operation'] != expected: raise ComparisonError()
        requested = None if i < 2 else min(c['block']['seqno'] for c in calls[:2])
        if call['requested_seqno'] != requested: raise ComparisonError()
        observed = dt.datetime.fromisoformat(call['observed_at'].replace('Z', '+00:00'))
        if not call['observed_at'].endswith('Z') or previous is not None and observed < previous: raise ComparisonError()
        previous = observed
        error, block, status = call['error'], call['block'], call['http_status']
        if status is not None and type(status) is not int or call['requested_seqno'] is not None and type(call['requested_seqno']) is not int: raise ComparisonError()
        if block is not None and (type(block['workchain']) is not int or type(block['seqno']) is not int): raise ComparisonError()
        if error is not None:
            if i != len(calls)-1 or block is not None: raise ComparisonError()
            if error == 'RATE_LIMITED' and status != 429 or error == 'HTTP_UNAVAILABLE' and (status is None or status in (200,429)) or error == 'DECODE_UNAVAILABLE' and status != 200: raise ComparisonError()
        elif status != 200 or block is None or requested is not None and block['seqno'] != requested:
            raise ComparisonError()
    if any(c['error'] for c in calls):
        if len(calls) >= 3:
            facts['head_seqno_delta'] = calls[1]['block']['seqno'] - calls[0]['block']['seqno']
            facts['comparison_seqno'] = min(c['block']['seqno'] for c in calls[:2])
        return facts
    if len(calls) != 3: raise ComparisonError()
    facts['head_seqno_delta'] = calls[1]['block']['seqno'] - calls[0]['block']['seqno']
    common = min(c['block']['seqno'] for c in calls[:2]); facts['comparison_seqno'] = common
    hashes = {(c['block']['root_hash'], c['block']['file_hash']) for c in calls if c['block']['seqno'] == common}
    facts['status'], facts['reason'] = ('matched', 'provider_block_hashes_agree') if len(hashes) == 1 else ('mismatch', 'provider_block_hashes_disagree')
    return facts


def validator():
    schema = json.loads((ROOT/'api/schemas/ton-provider-comparison.schema.json').read_text())
    return Draft202012Validator(schema, format_checker=FormatChecker())


def validate_bundle(bundle):
    try:
        validator().validate(bundle)
        if type(bundle['schema_version']) is not int: raise ComparisonError()
        if bundle['snapshot_sha256'] != canonical_digest(bundle['snapshot']) or bundle['facts'] != facts_for(bundle['snapshot']): raise ComparisonError()
    except Exception:
        raise ComparisonError() from None
    return bundle


def make_bundle(calls, dataset):
    snapshot = {'calls': calls}
    return validate_bundle({'schema_version': 1, 'dataset': dataset, 'privacy': 'chain-block-facts-only-v1',
                            'snapshot': snapshot, 'snapshot_sha256': canonical_digest(snapshot), 'facts': facts_for(snapshot)})


def load_key(path, provider):
    path = Path(path).resolve()
    if path.is_relative_to(ROOT): raise ComparisonError()
    with path.open('rb') as stream: data = stream.read(65537)
    if len(data) > 65536: raise ComparisonError()
    config = parse_json(data)
    if not isinstance(config, dict) or type(config.get('schema_version')) is not int or config['schema_version'] != 1: raise ComparisonError()
    chain = config.get('chain')
    if not isinstance(chain, dict) or set(chain) != {'provider','api_key'} or chain['provider'] != provider or not isinstance(chain['api_key'],str) or not re.fullmatch('[A-Za-z0-9_-]{16,256}',chain['api_key']): raise ComparisonError()
    return chain['api_key']


def capture(keys, *, request=request_block, sleep=time.sleep):
    calls = []
    for operation in ['toncenter_head', 'tonapi_head', None]:
        seqno = None
        if calls: sleep(4.2)  # Below the documented anonymous TonAPI rate too.
        if operation is None:
            seqno = min(c['block']['seqno'] for c in calls)
            operation = 'tonapi_block' if calls[1]['block']['seqno'] >= calls[0]['block']['seqno'] else 'toncenter_block'
        call = request(operation, keys[OPERATIONS[operation][0]], seqno)
        calls.append(call)
        if call['error'] is not None: break
    return make_bundle(calls, 'recorded-ton-provider-comparison-v1')


def default_key_path(name):
    base = Path(os.environ['LOCALAPPDATA'])/'Lochin' if os.environ.get('LOCALAPPDATA') else Path.home()/'.config/lochin'
    return base/'secrets'/name


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group(required=True)
    modes.add_argument('--capture', action='store_true'); modes.add_argument('--replay', type=Path)
    parser.add_argument('--output', type=Path)
    parser.add_argument('--toncenter-credentials', type=Path, default=default_key_path('dev-credentials.json'))
    parser.add_argument('--tonapi-credentials', type=Path, default=default_key_path('tonapi-credentials.json'))
    args = parser.parse_args(argv)
    try:
        if args.replay:
            if args.output: raise ComparisonError()
            with args.replay.open('rb') as stream: bundle = validate_bundle(parse_json(stream.read(MAX_BYTES+1)))
        else:
            if args.output is None or args.output.exists() or args.output.is_symlink(): raise ComparisonError()
            keys = {provider: load_key(path,provider) for provider,path in [('toncenter',args.toncenter_credentials),('tonapi',args.tonapi_credentials)]}
            bundle = capture(keys)
            args.output.parent.mkdir(parents=True, exist_ok=True)
            with args.output.open('x',encoding='utf-8',newline='\n') as stream: json.dump(bundle,stream,indent=2,allow_nan=False); stream.write('\n')
        result = {'status': bundle['facts']['status'], 'reason': bundle['facts']['reason'],
                  'source_requests': 0 if args.replay else len(bundle['snapshot']['calls']),
                  'recorded_request_count': len(bundle['snapshot']['calls']), 'chain_verified': False,
                  'head_seqno_delta': bundle['facts']['head_seqno_delta'], 'comparison_seqno': bundle['facts']['comparison_seqno'],
                  'scope': 'single_masterchain_block_comparison_only'}
        print(json.dumps(result,indent=2)); return 0 if result['status']=='matched' else 2
    except (OSError, ValueError, KeyError, TypeError):
        print(json.dumps({'status':'unavailable','reason':'configuration_or_replay_unavailable','scope':'single_masterchain_block_comparison_only'})); return 2


if __name__ == '__main__': sys.exit(main())
