# Structural privacy fixtures

`structural-envelope.json` contains a zero-filled placeholder ciphertext, fictional
opaque references and no key or plaintext identity. It validates the closed wire
shape only. It is deliberately not an authenticated encryption sample and cannot
be decrypted; the Go suite verifies that it resolves as unavailable.

`redacted.json` and `unavailable.json` have explicit null personal fields. Actual
encryption, random nonces, tamper rejection, rotation, quota and deletion tests
generate disposable synthetic keys in memory inside Go tests. No production
backend, stored credential, live personal fixture or source login is supplied.
