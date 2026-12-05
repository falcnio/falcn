# Synthetic Fragment purchases

These three fictional bundles are generated from Telethon SDK-shaped objects.
They contain no live requests, accounts, owners or source URLs. `username_usd`
exercises exact integers above JavaScript precision, `number_jpy` preserves an
observed zero with a zero-decimal fiat, and `unknown_units` leaves fiat/crypto
scale information explicitly unavailable. Every source crypto scale stays null.

Replay through `ops/replay_telegram_collectible.py`; Go consumer tests validate
the same normalized observations. Hashes bind content for offline consistency,
not source authenticity. See `ops/runbooks/telegram-collectibles.md`.
