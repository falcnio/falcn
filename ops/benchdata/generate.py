"""Deterministic synthetic gift dataset for the Spike D filter benchmark.

Produces NDJSON items resembling plan section 9 datasets at a bounded scale:
125 collections with Zipf-like sizes, per-collection model/pattern names
collapsed to shared vocabularies for the bitmap prototype, ~8% listed with
lognormal-ish prices, and a Zipf owner pool. Seeded and reproducible; this is
benchmark data, never market data.
"""

import argparse
import json
import math
import random
import sys
from pathlib import Path

MODELS = [f"Model{i:02d}" for i in range(20)]
PATTERNS = [f"Pattern{i:02d}" for i in range(15)]
BACKDROPS = [f"Backdrop{i:02d}" for i in range(24)]
MARKETS = ["mrkt", "portals", "telegram", "getgems"]
MARKET_W = [0.44, 0.34, 0.12, 0.10]


def weighted_choice(rng, weights):
    total = sum(weights)
    x = rng.random() * total
    acc = 0.0
    for i, w in enumerate(weights):
        acc += w
        if x <= acc:
            return i
    return len(weights) - 1


def iter_items(count, seed=20261211, collections=125):
    rng = random.Random(seed)
    # Zipf-like collection sizes summing to count.
    weights = [1.0 / (rank + 1) ** 0.8 for rank in range(collections)]
    total = sum(weights)
    sizes = [max(1, round(count * w / total)) for w in weights]
    sizes[0] += count - sum(sizes)
    model_w = [1.0 / (i + 1) ** 0.9 for i in range(len(MODELS))]
    pattern_w = [1.0 / (i + 1) ** 0.7 for i in range(len(PATTERNS))]
    backdrop_w = [1.0 / (i + 1) ** 0.5 for i in range(len(BACKDROPS))]
    owners = 200_000
    next_id = 0
    for rank, size in enumerate(sizes):
        for num in range(1, size + 1):
            listed = rng.random() < 0.08
            price = 0
            market = "none"
            if listed:
                # Lognormal-ish around 50 USD in microdollars, clipped.
                price = int(min(10_000_000_000, max(1_000, math.exp(rng.gauss(math.log(50_000_000), 1.1)))))
                market = MARKETS[weighted_choice(rng, MARKET_W)]
            owner_idx = int(owners * (rng.random() ** 3))
            yield {
                "id": str(next_id),
                "slug": f"Bench{rank:03d}-{num}",
                "collection": rank,
                "num": num,
                "model": MODELS[weighted_choice(rng, model_w)],
                "pattern": PATTERNS[weighted_choice(rng, pattern_w)],
                "backdrop": BACKDROPS[weighted_choice(rng, backdrop_w)],
                "price_usd_micro": price,
                "listed": listed,
                "market": market,
                "owner": f"0:{owner_idx:064x}",
            }
            next_id += 1


def generate(count, seed=20261211, collections=125):
    return list(iter_items(count, seed, collections))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--count", type=int, default=1_000_000)
    parser.add_argument("--seed", type=int, default=20261211)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    if not 1_000 <= args.count <= 50_000_000:
        return 2
    out = Path(args.output)
    out.parent.mkdir(parents=True, exist_ok=True)
    count = 0
    with out.open("w") as stream:
        for item in iter_items(args.count, args.seed):
            stream.write(json.dumps(item, separators=(",", ":")) + "\n")
            count += 1
    print(json.dumps({"count": count, "seed": args.seed, "output": str(out)}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
