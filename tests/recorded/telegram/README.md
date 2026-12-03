# Recorded sanitized Telegram samples

Only `ops/capture_telegram.py` output belongs here. It selects public gift facts
from SDK objects before serialization; it never dumps TL objects, original gift
details, owner/host identity, users/chats, messages, bidders or access references.
Credentials and sessions live outside this repository and all containers.

Each bundle records method, UTC observation time, one-call timing, client layer,
the schema selection digest, a record digest, sanitized wire fields and normalized
expected observations. Python replays the wire projection; Go also validates the
closed normalized observations. These are sampled DTO projections, not original
MTProto frames or a complete replay lake. No full coverage/rate budget is implied.

Synthetic protocol-shaped bundles live separately in `tests/fixtures/telegram`.
Do not call a synthetic bundle recorded or change an upstream value to make a
parser test pass. Update the reviewed adapter or mark compatibility unavailable.
