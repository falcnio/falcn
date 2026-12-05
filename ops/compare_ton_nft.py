"""Bounded cross-provider NFT asset facts; never persist owner/metadata/media."""

import argparse
import datetime as dt
import json
from pathlib import Path
import re
import sys
import time
from urllib.parse import urlencode

from jsonschema import Draft202012Validator, FormatChecker

try:
    from ops import compare_ton_providers as provider
except ModuleNotFoundError:
    import compare_ton_providers as provider

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0,str(ROOT/'services/tg-ingest'))
# Reuse the existing mainnet/CRC16 address parser; no Telegram client is constructed.
from lochin_tg_ingest.adapter import raw_address, AdapterError

NFTError = provider.ComparisonError


def canonical_address(value):
    try:
        normalized = raw_address(value)
        if normalized is None: raise NFTError()
        return normalized
    except (AdapterError, ValueError):
        raise NFTError() from None


def request_address(value):
    if not isinstance(value,str) or canonical_address(value) != value: raise NFTError()
    return value


def decimal_index(value, domain):
    if value is None: return None
    if domain == 'uint256':
        if not isinstance(value,str) or not re.fullmatch('0|[1-9][0-9]{0,77}',value) or int(value) >= 1 << 256: raise NFTError()
        return value
    if type(value) is not int or not -(1 << 63) <= value < 1 << 63: raise NFTError()
    return str(value)


def optional_hash(value):
    return None if value is None else provider.hash_value(value)


def decode_item(data, operation, address):
    request_address(address)
    value = provider.parse_json(data)
    if operation == 'toncenter_nft':
        rows = provider.selected(value,['nft_items'])['nft_items']
        if not isinstance(rows,list) or len(rows)>1: raise NFTError()
        if not rows: return None
        v = provider.selected(rows[0],['address','collection_address','collection','index','init','code_hash','data_hash'])
        collection = canonical_address(v['collection_address']) if v['collection_address'] is not None else None
        if v['collection'] is not None:
            nested = canonical_address(provider.selected(v['collection'],['address'])['address'])
            if nested != collection: raise NFTError()
        initialized, verified, domain = v['init'], None, 'uint256'
    elif operation == 'tonapi_nft':
        v = provider.selected(value,['address','collection','index','verified','code_hash','data_hash'])
        collection = canonical_address(provider.selected(v['collection'],['address'])['address']) if v['collection'] is not None else None
        initialized, verified, domain = None, v['verified'], 'int64'
    else: raise NFTError()
    item_address = canonical_address(v['address'])
    if item_address != address or initialized is not None and type(initialized) is not bool or verified is not None and type(verified) is not bool: raise NFTError()
    return {'address': item_address, 'collection_address': collection,
            'source_index': decimal_index(v['index'],domain), 'index_domain': domain,
            'initialized': initialized, 'provider_collection_verified': verified,
            'code_hash': optional_hash(v['code_hash']), 'data_hash': optional_hash(v['data_hash'])}


def request_item(operation, key, address):
    request_address(address)
    if operation == 'toncenter_nft':
        source, path = 'toncenter', '/api/v3/nft/items?' + urlencode({'address':address,'limit':1,'offset':0})
    elif operation == 'tonapi_nft':
        source, path = 'tonapi', '/v2/nfts/' + address
    else: raise NFTError()
    result = provider.request_projection(source,key,'GET',path,lambda data:decode_item(data,operation,address))
    return {'operation':operation,**{k:v for k,v in result.items() if k!='value'},'item':result['value']}


def can_continue(call):
    return call['error'] is None and call['item'] is not None and call['item']['initialized'] is not False


def agreement(a,b):
    return 'unavailable' if a is None or b is None else 'matched' if a==b else 'mismatch'


def facts_for(snapshot):
    address, calls = request_address(snapshot['nft_address']), snapshot['calls']
    if not 1 <= len(calls) <= 2 or len(calls)==2 and not can_continue(calls[0]) or len(calls)==1 and can_continue(calls[0]): raise NFTError()
    facts = {'status':'unavailable','reason':'provider_request_unavailable','item_binding':'unavailable',
             'collection_agreement':'unavailable','index_agreement':'unavailable',
             'code_hash_agreement':'unavailable','data_hash_agreement':'unavailable','chain_verified':False}
    previous = None
    for i,call in enumerate(calls):
        operation = ['toncenter_nft','tonapi_nft'][i]
        if call['operation'] != operation or call['http_status'] is not None and type(call['http_status']) is not int: raise NFTError()
        observed = dt.datetime.fromisoformat(call['observed_at'].replace('Z','+00:00'))
        if not call['observed_at'].endswith('Z') or previous is not None and (observed-previous).total_seconds()*1000-call['elapsed_ms']<4190: raise NFTError()
        previous = observed
        item = call['item']
        if call['error'] is not None:
            if i!=len(calls)-1 or item is not None: raise NFTError()
        elif call['http_status'] != 200: raise NFTError()
        if item is not None:
            if item['address'] != address: raise NFTError()
            domain = 'uint256' if i==0 else 'int64'
            if item['index_domain'] != domain or i==0 and item['provider_collection_verified'] is not None or i==1 and item['initialized'] is not None: raise NFTError()
            index=item['source_index']
            if index is not None:
                number=int(index)
                if str(number)!=index or domain=='uint256' and not 0<=number<1<<256 or domain=='int64' and not -(1<<63)<=number<1<<63: raise NFTError()
    if any(c['error'] is not None for c in calls): return facts
    if any(c['item'] is None for c in calls): facts['reason']='item_not_reported';return facts
    first=calls[0]['item']
    if first['initialized'] is False: facts['reason']='toncenter_item_not_initialized';return facts
    second=calls[1]['item'];facts['item_binding']='matched'
    for field in ['collection','code_hash','data_hash']:
        key='collection_address' if field=='collection' else field
        facts[field+'_agreement']=agreement(first[key],second[key])
    a,b=first['source_index'],second['source_index']
    if a is not None and b is not None and int(a)<1<<63 and int(b)>=0:
        facts['index_agreement']=agreement(a,b)
    states=[facts[k] for k in ['collection_agreement','index_agreement','code_hash_agreement','data_hash_agreement']]
    if 'mismatch' in states: facts['status'],facts['reason']='mismatch','reported_asset_facts_disagree'
    elif 'unavailable' in states or first['initialized'] is None: facts['status'],facts['reason']='partial','some_facts_unavailable'
    else: facts['status'],facts['reason']='matched','public_asset_facts_agree'
    return facts


def validator():
    schema=json.loads((ROOT/'api/schemas/ton-nft-comparison.schema.json').read_text())
    return Draft202012Validator(schema,format_checker=FormatChecker())


def validate_bundle(bundle):
    try:
        validator().validate(bundle)
        if type(bundle['schema_version']) is not int or bundle['snapshot_sha256']!=provider.canonical_digest(bundle['snapshot']) or bundle['facts']!=facts_for(bundle['snapshot']): raise NFTError()
    except Exception: raise NFTError() from None
    return bundle


def make_bundle(snapshot,dataset):
    return validate_bundle({'schema_version':1,'dataset':dataset,'privacy':'public-nft-facts-only-v1',
                            'snapshot':snapshot,'snapshot_sha256':provider.canonical_digest(snapshot),'facts':facts_for(snapshot)})


def capture(address,keys,*,request=None,sleep=None):
    request_address(address)
    if set(keys)!={'toncenter','tonapi'} or any(not isinstance(v,str) or not re.fullmatch('[A-Za-z0-9_-]{16,256}',v) for v in keys.values()):raise NFTError()
    request,sleep=request or request_item,sleep or time.sleep
    calls=[]
    for operation in ['toncenter_nft','tonapi_nft']:
        if calls:sleep(4.2)
        call=request(operation,keys[operation.split('_')[0]],address);calls.append(call)
        if not can_continue(call):break
    return make_bundle({'nft_address':address,'calls':calls},'recorded-ton-nft-comparison-v1')


def main(argv=None):
    parser=argparse.ArgumentParser(description=__doc__)
    modes=parser.add_mutually_exclusive_group(required=True)
    modes.add_argument('--capture',metavar='CANONICAL_NFT');modes.add_argument('--replay',type=Path)
    parser.add_argument('--output',type=Path)
    parser.add_argument('--toncenter-credentials',type=Path,default=provider.default_key_path('dev-credentials.json'))
    parser.add_argument('--tonapi-credentials',type=Path,default=provider.default_key_path('tonapi-credentials.json'))
    args=parser.parse_args(argv)
    try:
        if args.replay:
            if args.output:raise NFTError()
            with args.replay.open('rb') as stream:bundle=validate_bundle(provider.parse_json(stream.read(provider.MAX_BYTES+1)))
        else:
            request_address(args.capture)
            if args.output is None or args.output.exists() or args.output.is_symlink():raise NFTError()
            keys={name:provider.load_key(path,name) for name,path in [('toncenter',args.toncenter_credentials),('tonapi',args.tonapi_credentials)]}
            bundle=capture(args.capture,keys)
            args.output.parent.mkdir(parents=True,exist_ok=True)
            with args.output.open('x',encoding='utf-8',newline='\n') as stream:json.dump(bundle,stream,indent=2,allow_nan=False);stream.write('\n')
        result={**bundle['facts'],'source_requests':0 if args.replay else len(bundle['snapshot']['calls']),
                'recorded_request_count':len(bundle['snapshot']['calls']),'scope':'current_indexed_nft_facts_only'}
        print(json.dumps(result,indent=2));return 0 if result['status'] in ('matched','partial') else 2
    except (OSError,ValueError,TypeError,KeyError):
        print(json.dumps({'status':'unavailable','reason':'configuration_or_replay_unavailable','scope':'current_indexed_nft_facts_only'}));return 2


if __name__=='__main__':sys.exit(main())
