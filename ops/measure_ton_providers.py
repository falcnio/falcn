"""Bounded, alternating head-request series; no automatic retries or rate probing."""

import argparse
import datetime as dt
import json
from pathlib import Path
import re
import sys
import time

from jsonschema import Draft202012Validator, FormatChecker

try:
    from ops import compare_ton_providers as provider
except ModuleNotFoundError:
    import compare_ton_providers as provider

ROOT = Path(__file__).resolve().parents[1]
MAX_ROUNDS = 60
DEFAULT_ROUNDS = 12
PACE_SECONDS = 4.2
SeriesError = provider.ComparisonError


def utc_now():
    return dt.datetime.now(dt.UTC).isoformat(timespec='microseconds').replace('+00:00', 'Z')


def instant(value):
    if not isinstance(value, str) or not value.endswith('Z'): raise SeriesError()
    return dt.datetime.fromisoformat(value.replace('Z', '+00:00'))


def operation_at(index):
    first = 'toncenter_head' if index // 2 % 2 == 0 else 'tonapi_head'
    return first if index % 2 == 0 else ('tonapi_head' if first == 'toncenter_head' else 'toncenter_head')


def nearest_rank(values, percentile):
    if not values: return None
    ordered = sorted(values)
    return ordered[(len(values) * percentile + 99) // 100 - 1]


def summarize(calls, operation):
    attempts = [c for c in calls if c['operation'] == operation]
    successes = [c for c in attempts if c['error'] is None]
    times = [c['elapsed_ms'] for c in successes]
    heads = [c['block']['seqno'] for c in successes]
    return {'attempt_count': len(attempts), 'success_count': len(successes),
            'error_count': len(attempts) - len(successes),
            'rate_limited_count': sum(c['error'] == 'RATE_LIMITED' for c in attempts),
            'min_ms': min(times) if times else None,
            'p50_ms': nearest_rank(times, 50), 'p95_ms': nearest_rank(times, 95),
            'p99_ms': nearest_rank(times, 99), 'max_ms': max(times) if times else None,
            'first_seqno': heads[0] if heads else None, 'last_seqno': heads[-1] if heads else None,
            'head_regressions': sum(b < a for a, b in zip(heads, heads[1:]))}


def facts_for(snapshot):
    rounds, calls = snapshot['planned_rounds'], snapshot['calls']
    if type(rounds) is not int or not 2 <= rounds <= MAX_ROUNDS or snapshot['pace_seconds'] != PACE_SECONDS or type(snapshot['pace_seconds']) is bool:
        raise SeriesError()
    if not 1 <= len(calls) <= rounds * 2: raise SeriesError()
    started, finished = instant(snapshot['started_at']), instant(snapshot['finished_at'])
    if finished < started or (finished - started).total_seconds() > 1800: raise SeriesError()
    previous = None
    for index, call in enumerate(calls):
        if call['operation'] != operation_at(index) or call['requested_seqno'] is not None: raise SeriesError()
        observed = instant(call['observed_at'])
        if observed < started or observed > finished: raise SeriesError()
        elapsed = call['elapsed_ms']
        if (observed - started).total_seconds() * 1000 + 10 < elapsed: raise SeriesError()
        # UTC timestamps plus rounded elapsed are an integrity check, not a clock proof.
        if previous is not None and (observed - previous).total_seconds() * 1000 - elapsed < PACE_SECONDS * 1000 - 10:
            raise SeriesError()
        previous = observed
        status, error, block = call['http_status'], call['error'], call['block']
        if status is not None and type(status) is not int: raise SeriesError()
        if error is not None:
            if index != len(calls) - 1 or block is not None: raise SeriesError()
        elif status != 200 or block is None or type(block['seqno']) is not int or type(block['workchain']) is not int:
            raise SeriesError()
    stopped = calls[-1]['error'] is not None
    if not stopped and len(calls) != rounds * 2: raise SeriesError()
    completed = sum(all(c['error'] is None for c in calls[i:i+2]) for i in range(0, len(calls)-1, 2))
    return {'status': 'stopped' if stopped else 'completed',
            'reason': 'provider_request_unavailable' if stopped else 'round_budget_complete',
            'completed_rounds': completed, 'request_count': len(calls),
            'window_ms': round((finished-started).total_seconds()*1000, 2),
            'chain_verified': False,
            'toncenter_head': summarize(calls, 'toncenter_head'),
            'tonapi_head': summarize(calls, 'tonapi_head')}


def validator():
    schema = json.loads((ROOT/'api/schemas/ton-provider-series.schema.json').read_text())
    return Draft202012Validator(schema, format_checker=FormatChecker())


def validate_bundle(bundle):
    try:
        validator().validate(bundle)
        if type(bundle['schema_version']) is not int or bundle['snapshot_sha256'] != provider.canonical_digest(bundle['snapshot']) or bundle['facts'] != facts_for(bundle['snapshot']): raise SeriesError()
    except Exception:
        raise SeriesError() from None
    return bundle


def make_bundle(snapshot, dataset):
    return validate_bundle({'schema_version': 1, 'dataset': dataset, 'privacy': 'chain-block-facts-only-v1',
                            'snapshot': snapshot, 'snapshot_sha256': provider.canonical_digest(snapshot),
                            'facts': facts_for(snapshot)})


def measure(keys, rounds=DEFAULT_ROUNDS, *, request=None, sleep=None, now=None, progress=None):
    if type(rounds) is not int or not 2 <= rounds <= MAX_ROUNDS or set(keys) != {'toncenter','tonapi'} or any(not isinstance(v,str) or not re.fullmatch('[A-Za-z0-9_-]{16,256}',v) for v in keys.values()): raise SeriesError()
    request, sleep, now = request or provider.request_block, sleep or time.sleep, now or utc_now
    snapshot = {'planned_rounds': rounds, 'pace_seconds': PACE_SECONDS, 'started_at': now(), 'finished_at': None, 'calls': []}
    for index in range(rounds * 2):
        if index: sleep(PACE_SECONDS)
        operation = operation_at(index)
        call = request(operation, keys[operation.split('_')[0]], None)
        snapshot['calls'].append(call)
        if progress and (index % 2 == 1 or call['error'] is not None):
            progress({'attempted_rounds': index // 2 + 1, 'source_requests': index + 1, 'stopped': call['error'] is not None})
        if call['error'] is not None: break
    snapshot['finished_at'] = now()
    return make_bundle(snapshot, 'recorded-ton-provider-series-v1')


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--capture', action='store_true'); mode.add_argument('--replay', type=Path)
    parser.add_argument('--rounds', type=int, default=DEFAULT_ROUNDS)
    parser.add_argument('--output', type=Path)
    parser.add_argument('--toncenter-credentials', type=Path, default=provider.default_key_path('dev-credentials.json'))
    parser.add_argument('--tonapi-credentials', type=Path, default=provider.default_key_path('tonapi-credentials.json'))
    args = parser.parse_args(argv)
    try:
        if args.replay:
            if args.output: raise SeriesError()
            with args.replay.open('rb') as stream: bundle = validate_bundle(provider.parse_json(stream.read(provider.MAX_BYTES+1)))
        else:
            if not 2 <= args.rounds <= MAX_ROUNDS or args.output is None or args.output.exists() or args.output.is_symlink(): raise SeriesError()
            keys = {name: provider.load_key(path,name) for name,path in [('toncenter',args.toncenter_credentials),('tonapi',args.tonapi_credentials)]}
            bundle = measure(keys,args.rounds,progress=lambda value: print(json.dumps(value),file=sys.stderr,flush=True))
            args.output.parent.mkdir(parents=True,exist_ok=True)
            with args.output.open('x',encoding='utf-8',newline='\n') as stream: json.dump(bundle,stream,indent=2,allow_nan=False); stream.write('\n')
        result = {'status': bundle['facts']['status'], 'source_requests': 0 if args.replay else bundle['facts']['request_count'],
                  'recorded_request_count': bundle['facts']['request_count'], 'completed_rounds': bundle['facts']['completed_rounds'],
                  'chain_verified': False, 'scope': 'bounded_alternating_head_latency_only'}
        print(json.dumps(result,indent=2));return 0 if result['status']=='completed' else 2
    except (OSError, ValueError, TypeError, KeyError):
        print(json.dumps({'status':'unavailable','reason':'configuration_or_replay_unavailable','scope':'bounded_alternating_head_latency_only'}));return 2


if __name__ == '__main__': sys.exit(main())
