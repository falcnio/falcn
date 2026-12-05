# Synthetic alternating provider series

Five fictional two-round records cover completion, an observed head regression,
first-request rate limit, second-request unavailability and a later transport
failure. Requests alternate Toncenter/TonAPI then TonAPI/Toncenter, with fictional
UTC spacing that satisfies the declared pacing. No provider network or credentials
are used. All datasets are `synthetic-ton-provider-series-v1`.

Failure records preserve actual attempted count and successful completed pairs.
Unattempted or unsuccessful provider statistics are null; error latency is excluded
from successful-call quantiles. Regression is retained without inferring freshness,
forks or source faults. All chain verification remains false.

See [schema](../../../api/schemas/ton-provider-series.schema.json) and
[runbook](../../../ops/runbooks/ton-provider-series.md).
