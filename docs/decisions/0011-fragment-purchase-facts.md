# ADR 0011: Fragment purchase facts with a strict identity boundary

Date: 2026-12-04. Status: accepted for the Phase 0 offline adapter slice.
Plan: §6.2.1, §6.6, §7.2–7.3, §16, §18 and §20.2/§20.4.

## Evidence

The existing 38-symbol official schema pin includes
`fragment.getCollectibleInfo` (`be1e85ba`), `fragment.collectibleInfo`
(`6ebdff91`) and both `InputCollectible` constructors. These definitions and
the original pin are preserved. The official method, constructor and flow
documentation were reviewed on 2026-12-04:

- [Method](https://core.telegram.org/method/fragment.getCollectibleInfo)
- [Purchase fields and units](https://core.telegram.org/constructor/fragment.collectibleInfo)
- [Collectible flow and visibility](https://core.telegram.org/api/fragment)

The response supplies a purchase timestamp, fiat currency/amount, crypto
currency/amount and a URL. It does not echo the collectible identifier or prove
current ownership, assignment, a current listing or a finalized chain sale.
Fiat units follow Telegram's currency-exponent registry. The crypto amount is in
smallest units, but this constructor supplies no crypto exponent.

## Decision

Validate the SDK method and input/response constructor IDs before selecting any
facts. Bind the observation to the supplied request collectible. Canonical
usernames are lowercase without `@`; numbers are ASCII digits without `+` and
must have the existing `888` prefix. These are shape checks, not guesses about
issuance, registration policy or whether a session can see a collectible.

Retain required purchase dates and nonnegative signed-64 amounts exactly.
Reject missing, invalid, unsupported or future facts; do not replace them with
zero or a successful empty observation. Reuse the integrity-checked fiat unit
registry. Keep source crypto names and integer minor units verbatim; expose
`exponent` and `decimal` as null even for `TON`. Do not guess a GRAM alias,
crypto scale, USD conversion or FX rate from this response.

Never traverse or serialize the response URL, profile data, owner/account
identifiers, wallet links or whole SDK objects. Closed normalized contracts
reject extra, duplicate and case-aliased keys, including nested price objects.
Historical purchase time stays distinct from response observation time; this
slice creates no freshness assertion or state/event transition.

Ship three explicitly synthetic SDK-shaped fixtures and an offline-only replay
CLI. Bind replay to the existing protocol pin, fiat registry and record digest.
The CLI accepts only the synthetic dataset label, makes no source requests and
prints only a safe count/status. It cannot capture real account-visible names
or phone numbers. A hash is a reproducibility check, not proof of authenticity.

## Boundaries and continuation

No live session, capture command, public route, storage write or event publisher
is introduced. Original plan and applied migrations stay unchanged. Runtime
polling/quarantine, source metrics and alerts, consent/public-visibility policy,
encryption/key lifecycle and live compatibility remain open. A live fixture or
event integration requires those privacy gates first. This is one Phase 0
method-family boundary, not completion of Spike B, name indexing or the MVP.
