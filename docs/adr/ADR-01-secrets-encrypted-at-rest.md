# ADR-01: Secrets are stored encrypted, not hashed

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 1, Phase 2

## Context

SigV4 derives the signing key from the raw secret key. A one-way hash cannot
verify a signature because the server needs the original secret to recompute
the HMAC chain. The pivot document originally proposed storing the secret as
`HMAC(masterKey, secret)`, which cannot work.

## Decision

Store each credential secret encrypted at rest with AES-256-GCM.

- The encryption key is derived from `DD_S3_ACCESS_KEY_MASTER` (required, 32+
  bytes, never defaulted, never logged).
- A fresh nonce is generated per credential and stored alongside the ciphertext
  in `credentials.secret_nonce`.
- The plaintext secret is decrypted per verification and cached in memory for
  the process lifetime.

The schema uses `secret_enc BLOB NOT NULL` and `secret_nonce BLOB NOT NULL`,
replacing `secret_hash`.

## Consequences

- The database alone is not enough to recover secrets; the master key must be
  kept separate.
- Losing the master key makes every credential unrecoverable. Rotation is a
  documented operation (new key, re-encrypt, revoke old).
- The master key is a high-value secret: it must never be logged or committed.

Supersedes `s3-pivot.md` §8.1 and §14.
