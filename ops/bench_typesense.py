"""Spike D Typesense benchmark over a generated NDJSON dataset.

Creates a fresh bench_items collection, imports the dataset, then runs the
plan section 9.10 query mix (facet browse, facet floors via group_by,
cross-collection attribute search, owner lookup, slug text) sequentially and
Q2 under bounded concurrency. Loopback/localhost API key comes from the
TYPESENSE_API_KEY env (default matches compose.yaml local default). Reports
JSON only; dataset must be synthetic.

Percentiles are nearest-rank on ascending samples: rank = ceil(p * N),
index = rank - 1 (clamped to [0, N-1]). This matches the method named in
docs/verification/2026-12-11-spike-d-benchmark.md; for the default 200 reps
it gives identical values to the previous int(p*N)-1 truncation, which was
wrong whenever p*N was not an integer.

Q4 semantics (do not conflate): the Typesense query below runs a tokenized
text search on ``slug`` with ``prefix=true``. That is NOT slug string-prefix
matching: Typesense token hits were 4 where true slug-prefix hits were
25,979 on the 1M run. The report therefore records both the raw Typesense
``found`` count and the exact slug-string-prefix count scanned from the
dataset file. Making Typesense answer the true prefix query would need a
dedicated prefix structure (for example precomputed truncated-prefix fields
or the Hot Index prefix trie in plan section 9.6), not the tokenized slug
field alone. This harness deliberately does not rewrite Q4 to fake equality.

Imports stream the NDJSON file from disk (raw ``text/plain`` body with an
explicit Content-Length, never multipart and never whole-file buffering), so
the same harness covers 1M and 12M datasets on a small test server. Use
``--expected-documents`` to verify the imported document count against the
generated size (1000000 or 12000000). Socket timeouts are per operation;
bound total wall time externally too, e.g. ``timeout 1500 python3
ops/bench_typesense.py --file ... --import-timeout 1500`` on the server.
"""

import argparse
import http.client
import json
import math
import os
import statistics
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

BASE = os.environ.get("TYPESENSE_URL", "http://127.0.0.1:8108")
KEY = os.environ.get("TYPESENSE_API_KEY", "lochin-local-only")
COLLECTION = os.environ.get("TYPESENSE_COLLECTION", "bench_items")
Q2_FILTER = ("listed:=true && model:[Model01,Model02] && backdrop:=Backdrop05 "
             "&& price_usd_micro:>=10000000 && price_usd_micro:<=500000000")
Q4_PREFIX = "Bench000-1"
Q4_SEMANTICS = {
    "typesense_query": {"q": Q4_PREFIX, "query_by": "slug", "prefix": "true"},
    "semantics": "tokenized_text_search_NOT_slug_string_prefix",
    "requirement_for_true_slug_prefix": (
        "dedicated prefix structure/field (precomputed truncated-prefix "
        "fields or Hot Index prefix trie, plan section 9.6); tokenized slug "
        "text search alone does not implement slug string-prefix semantics"
    ),
}

# Per-operation timeouts/retries, set from CLI in main() (defaults preserve
# the original 120 s request and 3600 s import behaviour). Retries apply
# only to idempotent requests (GET/DELETE); the import POST is never
# blindly retried because a retry could mask a partial failure.
TIMEOUT_S = 120.0
IMPORT_TIMEOUT_S = 3600.0
RETRIES = 2
RETRY_BACKOFF_S = 1.0
_RETRYABLE_HTTP = {429, 502, 503, 504}


def _request_once(method, path, body=None, raw=False, timeout=None):
    data = None
    headers = {"X-TYPESENSE-API-KEY": KEY}
    if body is not None:
        data = body if raw else json.dumps(body).encode()
        if not raw:
            headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=TIMEOUT_S if timeout is None else timeout) as resp:
        return json.loads(resp.read().decode() or "{}")


def request(method, path, body=None, raw=False, timeout=None, retries=None):
    """One request with bounded retries for idempotent methods only."""
    attempts = 1 + (RETRIES if retries is None else retries) if method.upper() in ("GET", "DELETE") else 1
    last_exc = None
    for attempt in range(attempts):
        try:
            return _request_once(method, path, body=body, raw=raw, timeout=timeout)
        except urllib.error.HTTPError as exc:
            last_exc = exc
            if exc.code not in _RETRYABLE_HTTP or attempt == attempts - 1:
                raise
        except (urllib.error.URLError, TimeoutError, ConnectionError, OSError) as exc:
            last_exc = exc
            if attempt == attempts - 1:
                raise
        time.sleep(RETRY_BACKOFF_S * (2 ** attempt))
    raise last_exc  # pragma: no cover - unreachable (loop returns or raises)


def percentile(sorted_values, p):
    """Nearest-rank percentile of ascending samples (rank=ceil(p*N))."""
    if not sorted_values:
        return 0.0
    rank = math.ceil(p * len(sorted_values))
    idx = max(0, min(len(sorted_values) - 1, rank - 1))
    return sorted_values[idx]


def stats(samples, results):
    ordered = sorted(samples)
    return {
        "reps": len(ordered), "p50_ms": percentile(ordered, 0.50),
        "p95_ms": percentile(ordered, 0.95), "p99_ms": percentile(ordered, 0.99),
        "max_ms": ordered[-1] if ordered else 0.0,
        "mean_ms": statistics.fmean(ordered) if ordered else 0.0,
        "results": results,
    }


def search(params):
    qs = urllib.parse.urlencode(params)
    return request("GET", f"/collections/{COLLECTION}/documents/search?{qs}")


def timed(fn):
    start = time.perf_counter()
    return fn(), (time.perf_counter() - start) * 1000


def _short_error(exc):
    return f"{type(exc).__name__}: {exc}"[:500]


def import_dataset(path, timeout=None, expected_documents=None):
    """Create the collection and stream-import NDJSON from disk.

    The body is sent raw (``text/plain``), streamed in blocks by
    http.client from the open file with an explicit Content-Length --
    never multipart, never read whole-file into memory (a 12M dataset is
    ~3 GB). ``timeout`` is the per-socket-operation timeout in seconds.
    No automatic retry: a failed import is reported, not repeated.
    """
    schema = {
        "name": COLLECTION,
        "fields": [
            {"name": "id", "type": "string"},
            {"name": "slug", "type": "string", "sort": True},
            {"name": "collection", "type": "int32", "facet": True, "sort": True},
            {"name": "num", "type": "int32", "sort": True},
            {"name": "model", "type": "string", "facet": True},
            {"name": "pattern", "type": "string", "facet": True},
            {"name": "backdrop", "type": "string", "facet": True},
            {"name": "price_usd_micro", "type": "int64", "sort": True, "optional": True},
            {"name": "listed", "type": "bool", "facet": True},
            {"name": "market", "type": "string", "facet": True},
            {"name": "owner", "type": "string", "facet": True},
        ],
    }
    try:
        request("DELETE", f"/collections/{COLLECTION}")
    except Exception:
        pass
    request("POST", "/collections", schema)
    effective_timeout = IMPORT_TIMEOUT_S if timeout is None else timeout
    parsed = urllib.parse.urlparse(BASE)
    prefix = parsed.path.rstrip("/")
    conn_cls = http.client.HTTPSConnection if parsed.scheme == "https" else http.client.HTTPConnection
    conn = conn_cls(parsed.hostname, parsed.port, timeout=effective_timeout)
    import_path = f"{prefix}/collections/{COLLECTION}/documents/import?action=upsert&batch_size=1000"
    file_size = Path(path).stat().st_size
    start = time.perf_counter()
    try:
        with open(path, "rb") as stream:
            conn.request("POST", import_path, body=stream, headers={
                "X-TYPESENSE-API-KEY": KEY,
                "Content-Type": "text/plain; charset=utf-8",
                "Content-Length": str(file_size),
            }, encode_chunked=False)
            resp = conn.getresponse()
            text = resp.read().decode()
            status = resp.status
    finally:
        conn.close()
    seconds = time.perf_counter() - start
    if status >= 400:
        raise RuntimeError(f"import failed: HTTP {status}: {text[:500]!r}")
    failure_lines = [line for line in text.splitlines() if '"success":false' in line.replace(" ", "")]
    failures = len(failure_lines)
    first_failure = failure_lines[0][:200] if failure_lines else None
    info = request("GET", f"/collections/{COLLECTION}")
    documents = info.get("num_documents")
    return {
        "import_seconds": seconds, "failures": failures,
        "first_failure": first_failure, "documents": documents,
        "bytes": file_size, "timeout_s": effective_timeout,
        "expected_documents": expected_documents or None,
        "documents_match_expected": (
            None if not expected_documents else documents == expected_documents),
    }


def largest_collection(path, limit=200_000):
    counts = {}
    owner_example = None
    with open(path) as stream:
        for i, line in enumerate(stream):
            if i >= limit:
                break
            item = json.loads(line)
            counts[item["collection"]] = counts.get(item["collection"], 0) + 1
            if owner_example is None:
                owner_example = item["owner"]
    top = max(counts, key=counts.get)
    return top, owner_example


def count_slug_prefix(path, prefix=Q4_PREFIX):
    """Exact slug string-prefix hits in the dataset file (ground truth).

    Streams the file line by line as bytes and counts lines whose slug
    field starts with ``prefix``. Handles both the generator's compact
    separators (``"slug":"..."``) and spaced JSON (``"slug": "..."``).
    This is the population Q4 *should* hit under slug-prefix semantics;
    compare it with the raw Typesense token-search ``found`` count.
    """
    needles = (f'"slug":"{prefix}'.encode(), f'"slug": "{prefix}'.encode())
    total = 0
    with open(path, "rb") as stream:
        for line in stream:
            if needles[0] in line or needles[1] in line:
                total += 1
    return total


def _emit(report, json_path):
    text = json.dumps(report, indent=2)
    if json_path:
        Path(json_path).write_text(text + "\n")
    print(text)


def main():
    global TIMEOUT_S, IMPORT_TIMEOUT_S, RETRIES, RETRY_BACKOFF_S, COLLECTION
    parser = argparse.ArgumentParser()
    parser.add_argument("--file", required=True)
    parser.add_argument("--collection", default=COLLECTION,
                        help="bench collection name (default: TYPESENSE_COLLECTION env or bench_items); "
                        "use a fresh name if a prior stalled attempt left partial state in the volume")
    parser.add_argument("--reps", type=int, default=200)
    parser.add_argument("--json", default="")
    parser.add_argument("--expected-documents", type=int, default=0,
                        help="generated dataset size to verify against, e.g. 1000000 or 12000000 (0 = unverified)")
    parser.add_argument("--timeout", type=float, default=120.0,
                        help="per-request socket timeout in seconds (default 120)")
    parser.add_argument("--import-timeout", type=float, default=3600.0,
                        help="per-socket-operation import timeout in seconds (default 3600)")
    parser.add_argument("--retries", type=int, default=2,
                        help="bounded retries for idempotent GET/DELETE only (default 2)")
    parser.add_argument("--retry-backoff-s", type=float, default=1.0)
    parser.add_argument("--workers", type=int, default=20, help="Q2 concurrency probe workers (default 20)")
    parser.add_argument("--per-worker", type=int, default=50, help="Q2 probe reps per worker (default 50)")
    parser.add_argument("--q4-prefix-count", action=argparse.BooleanOptionalAction, default=True,
                        help="stream-scan the dataset for exact slug string-prefix hits (default on)")
    args = parser.parse_args()
    if args.reps <= 0 or args.workers < 0 or args.per_worker < 0 or args.retries < 0 \
            or args.timeout <= 0 or args.import_timeout <= 0 or args.expected_documents < 0:
        parser.error("reps/timeout/import-timeout must be > 0; workers/per-worker/retries/expected-documents >= 0")

    COLLECTION = args.collection
    TIMEOUT_S, IMPORT_TIMEOUT_S = args.timeout, args.import_timeout
    RETRIES, RETRY_BACKOFF_S = args.retries, args.retry_backoff_s

    expected_prefix_hits = None
    try:
        top_collection, owner_example = largest_collection(args.file)
        if args.q4_prefix_count:
            expected_prefix_hits = count_slug_prefix(args.file)
        imported = import_dataset(args.file, timeout=args.import_timeout,
                                  expected_documents=args.expected_documents or None)
    except Exception as exc:  # clean failure report instead of a bare traceback
        report = {
            "engine": "typesense", "base": BASE, "stage": "scan_or_import",
            "error": _short_error(exc),
            "expected_slug_prefix_hits_in_dataset": expected_prefix_hits,
            "percentile_method": "nearest-rank: rank=ceil(p*N), index=rank-1",
        }
        _emit(report, args.json)
        return 1

    queries = {}
    query_errors = 0

    def run(name, fn, result_of):
        nonlocal query_errors
        try:
            fn()  # warm-up / fail-fast probe, kept from the original harness
        except Exception as exc:
            query_errors += 1
            queries[name] = {"reps": 0, "errors": 1, "first_error": _short_error(exc),
                             "p50_ms": 0.0, "p95_ms": 0.0, "p99_ms": 0.0,
                             "max_ms": 0.0, "mean_ms": 0.0, "results": 0}
            return
        samples, results, errors, first_error = [], 0, 0, None
        for _ in range(args.reps):
            try:
                res, ms = timed(fn)
                samples.append(ms)
                results = result_of(res)
            except Exception as exc:
                errors += 1
                if first_error is None:
                    first_error = _short_error(exc)
        if errors:
            query_errors += 1
        entry = stats(samples, results)
        entry.update({"errors": errors, "first_error": first_error})
        queries[name] = entry

    run("q1_facet_browse", lambda: search({
        "q": "*", "query_by": "slug", "filter_by": f"collection:={top_collection}",
        "facet_by": "model,pattern,backdrop", "per_page": 0, "max_facet_values": 24,
    }), lambda r: r.get("found", 0))
    run("q1_floors_group_by", lambda: search({
        "q": "*", "query_by": "slug",
        "filter_by": f"collection:={top_collection} && listed:=true",
        "group_by": "model", "group_limit": 1, "sort_by": "price_usd_micro:asc", "per_page": 20,
    }), lambda r: len(r.get("grouped_hits", [])))
    run("q2_cross_attribute_top50", lambda: search({
        "q": "*", "query_by": "slug",
        "filter_by": Q2_FILTER,
        "sort_by": "price_usd_micro:asc", "per_page": 50,
    }), lambda r: len(r.get("hits", [])))
    run("q3_owner_lookup", lambda: search({
        "q": "*", "query_by": "slug", "filter_by": f"owner:={owner_example}", "per_page": 50,
    }), lambda r: r.get("found", 0))
    # Q4 raw behaviour is kept as-is (tokenized `prefix=true` search); the
    # exact slug string-prefix population is reported alongside it so the
    # semantics gap is measured, never silently normalised away.
    run("q4_slug_prefix", lambda: search({
        "q": Q4_PREFIX, "query_by": "slug", "per_page": 50, "prefix": "true",
    }), lambda r: r.get("found", 0))
    q4_note = dict(Q4_SEMANTICS)
    q4_note["observed_typesense_found"] = queries["q4_slug_prefix"].get("results", 0)
    q4_note["expected_slug_string_prefix_hits_in_dataset"] = expected_prefix_hits
    queries["q4_slug_prefix"]["semantics"] = q4_note

    # Bounded concurrency indication on Q2 (not a load certification).
    def q2_once():
        _, ms = timed(lambda: search({
            "q": "*", "query_by": "slug",
            "filter_by": Q2_FILTER,
            "sort_by": "price_usd_micro:asc", "per_page": 50,
        }))
        return ms

    workers, per_worker = args.workers, args.per_worker
    attempted = workers * per_worker
    if attempted:
        latencies, errors, first_error = [], 0, None
        start = time.perf_counter()
        with ThreadPoolExecutor(max_workers=workers) as pool:
            futures = [pool.submit(q2_once) for _ in range(attempted)]
            for fut in futures:
                try:
                    latencies.append(fut.result())
                except Exception as exc:
                    errors += 1
                    if first_error is None:
                        first_error = _short_error(exc)
        elapsed = time.perf_counter() - start
        if errors:
            query_errors += 1
        concurrent = stats(latencies, len(latencies))
        concurrent.update({
            "attempted": attempted, "errors": errors, "first_error": first_error,
            "workers": workers,
            "achieved_rps": round(len(latencies) / elapsed, 1) if elapsed > 0 else 0.0,
            "elapsed_s": round(elapsed, 3),
        })
    else:
        concurrent = stats([], 0)
        concurrent.update({"attempted": 0, "errors": 0, "first_error": None,
                           "workers": workers, "achieved_rps": 0.0,
                           "elapsed_s": 0.0, "skipped": True})

    report = {
        "engine": "typesense", "base": BASE, "collection": COLLECTION, "import": imported,
        "timeout_s": args.timeout, "import_timeout_s": args.import_timeout,
        "retries_idempotent_only": args.retries,
        "percentile_method": "nearest-rank: rank=ceil(p*N), index=rank-1 on ascending samples",
        "expected_documents": args.expected_documents or None,
        "top_collection_sampled": top_collection, "queries": queries,
        "q4_semantics": q4_note,
        "q2_concurrent": concurrent,
        "query_error_groups": query_errors,
    }
    _emit(report, args.json)
    return 1 if query_errors or imported.get("documents_match_expected") is False \
        or imported.get("failures") else 0


if __name__ == "__main__":
    raise SystemExit(main())
