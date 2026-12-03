# ADR 0007 — Retain localized value units before any USD conversion

Date: 2026-12-03. Status: accepted for the bounded Phase 0 value-info slice.
Plan: §6.2.1, §7.3, §16, §18 and Spike A.

`payments.getUniqueStarGiftValueInfo` reports localized fiat prices in the
smallest unit of its returned ISO currency. It does not promise USD. Add a typed
public value observation and preserve currency plus integer minor units as
decimal strings. Source estimates remain Telegram estimates; they are not a
Lochin valuation model or a recommendation.

Pin the exponents from Telegram's official payment-currency metadata and verify
the derived table digest in both Go and Python. The initial table contains 94
currencies. Known source units produce exact decimal strings; unknown codes keep
their raw minor units with null exponent/decimal. Do not guess a two-decimal
currency or an FX rate. An explicit source USD quote can be converted exactly
from source cents into Lochin's six-decimal USD representation. A non-USD quote
does not acquire a USD value. Whole initial-sale Stars remain a separate amount.

The live sample returned **UZS**, with source exponent 2. This validates the
need to retain currency rather than interpreting every fiat integer as USD.
No currency preference, account identity, balance or profile data is retained.
Optional absent prices/counts/dates are null; observed zero remains zero.

The adapter selects constructor-checked public value fields before serialization.
It ignores unknown optional fields and drops Fragment listing URLs and identity
fields. It never serializes whole SDK objects. Capture v2 appends one value-info
request for the exact already-observed gift slug to the existing three-method
sample. Its fixture also pins the fiat-table digest. V1 fixtures and the default
three-method command remain compatible. The bare response does not echo the
asset ID, so its identity is bound to the recorded request context and preceding
resale/detail identity checks.

Go validates the closed normalized payload, signed-64 source ranges, currency
consistency, date bounds and exact amounts. Python replays the public wire
projection and compares normalized observations. Synthetic and recorded fixtures
remain separate. Four successful method calls are compatibility samples, not a
sustained throughput/flood-wait budget or complete collection coverage.

No applied migration, public route, FX feed, pricing recommendation, machine
learning, media processing or persistent personal-data storage is introduced.
Auction/name families, remaining resale fields, encrypted persistent sessions and
full Phase 0 measurements remain open.

Primary references:

- [Value-info fields and localized minor units](https://core.telegram.org/constructor/payments.uniqueStarGiftValueInfo)
- [Official currency exponents](https://core.telegram.org/bots/payments/currencies.json)
- [Payment currency metadata](https://core.telegram.org/bots/payments#supported-currencies)
