"""Spike D Typesense benchmark over a generated NDJSON dataset.

Creates a fresh bench_items collection, imports the dataset, then runs the
plan section 9.10 query mix (facet browse, facet floors via group_by,
cross-collection attribute search, owner lookup, slug text) sequentially and
Q2 under bounded concurrency. Loopback/localhost API key comes from the
TYPESENSE_API_KEY env (default matches compose.yaml local default). Reports
JSON only; dataset must be synthetic.
"""

import argparse
import json
import os
import statistics
import time
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

BASE = os.environ.get("TYPESENSE_URL", "http://127.0.0.1:8108")
KEY = os.environ.get("TYPESENSE_API_KEY", "lochin-local-only")
COLLECTION = "bench_items"
Q2_FILTER = ("listed:=true && model:[Model01,Model02] && backdrop:=Backdrop05 "
             "&& price_usd_micro:>=10000000 && price_usd_micro:<=500000000")


def request(method, path, body=None, raw=False):
    data = None
    headers = {"X-TYPESENSE-API-KEY": KEY}
    if body is not None:
        data = body if raw else json.dumps(body).encode()
        if not raw:
            headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=120) as resp:
        return json.loads(resp.read().decode() or "{}")


def percentile(sorted_values, p):
    if not sorted_values:
        return 0.0
    idx = max(0, min(len(sorted_values) - 1, int(p * len(sorted_values)) - 1))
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


def import_dataset(path):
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
    raw = Path(path).read_bytes()
    req = urllib.request.Request(
        BASE + f"/collections/{COLLECTION}/documents/import?action=upsert&batch_size=1000",
        data=raw, method="POST",
        headers={"X-TYPESENSE-API-KEY": KEY, "Content-Type": "text/plain; charset=utf-8"},
    )
    start = time.perf_counter()
    with urllib.request.urlopen(req, timeout=3600) as resp:
        text = resp.read().decode()
    seconds = time.perf_counter() - start
    failure_lines = [line for line in text.splitlines() if '"success":false' in line.replace(" ", "")]
    failures = len(failure_lines)
    first_failure = failure_lines[0][:200] if failure_lines else None
    info = request("GET", f"/collections/{COLLECTION}")
    return {"import_seconds": seconds, "failures": failures, "first_failure": first_failure, "documents": info.get("num_documents")}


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


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--file", required=True)
    parser.add_argument("--reps", type=int, default=200)
    parser.add_argument("--json", default="")
    args = parser.parse_args()
    top_collection, owner_example = largest_collection(args.file)
    imported = import_dataset(args.file)

    queries = {}

    def run(name, fn, result_of):
        fn()
        samples, results = [], 0
        for _ in range(args.reps):
            res, ms = timed(fn)
            samples.append(ms)
            results = result_of(res)
        queries[name] = stats(samples, results)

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
    run("q4_slug_prefix", lambda: search({
        "q": "Bench000-1", "query_by": "slug", "per_page": 50, "prefix": "true",
    }), lambda r: r.get("found", 0))

    # Bounded concurrency indication on Q2 (not a load certification).
    def q2_once():
        _, ms = timed(lambda: search({
            "q": "*", "query_by": "slug",
            "filter_by": Q2_FILTER,
            "sort_by": "price_usd_micro:asc", "per_page": 50,
        }))
        return ms

    workers, per_worker = 20, 50
    start = time.perf_counter()
    with ThreadPoolExecutor(max_workers=workers) as pool:
        latencies = list(pool.map(lambda _: q2_once(), range(workers * per_worker)))
    elapsed = time.perf_counter() - start
    concurrent = stats(latencies, workers * per_worker)
    concurrent.update({"workers": workers, "achieved_rps": round(len(latencies) / elapsed, 1), "elapsed_s": round(elapsed, 3)})

    report = {
        "engine": "typesense", "base": BASE, "import": imported,
        "top_collection_sampled": top_collection, "queries": queries,
        "q2_concurrent": concurrent,
    }
    text = json.dumps(report, indent=2)
    if args.json:
        Path(args.json).write_text(text + "\n")
    print(text)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
