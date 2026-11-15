# Interaction package sender runbook

This runbook is for the business server that captures approved interaction metadata, creates encrypted packages, and transfers them to the relay. It intentionally contains no destination-provider or network inventory details.

## Data and package contract

Capture applies structural exclusion before a package is written. Fields that can identify a request, response, person, credential, host, path, or network peer are removed from manifests and summaries. The encrypted archive contains the approved event records and summaries only; operators must never add excluded fields to metadata.

The event body is preserved exactly inside the encrypted archive. Compression and encryption wrap the bytes but do not rewrite them. The sender hashes the final archive and streams those exact bytes; a size or SHA-256 mismatch stops transfer and retains the package for inspection.

Exact request and response text may itself contain names, addresses, secrets, or other personal information. Structural field removal is not content anonymization: treat preserved text as sensitive, limit access to the service account, and do not add text to manifests, summaries, receipts, or transfer logs.

Each capture source has an opaque source ID. A package receives a unique batch ID, generated with a cryptographically random suffix. The package directory contains `<batch>.tar.zst.age`, `<batch>.manifest.json`, and, after transfer, a receipt and small status log. The manifest binds source ID, batch ID, time window, archive size/hash, and relative part and summary names. It contains no event text.

## Configuration

Keep the package directory and statistics file on a dedicated filesystem owned by the service account (`0700` directories, `0600` files). Configure the one-day window with `INTERACTION_CAPTURE_START_AT` and `INTERACTION_CAPTURE_END_AT`, then set `INTERACTION_PACKAGE_SOURCE_ID` and the relay URL. The sender uses a CA file, client certificate, and private key for mutual TLS; keep all three readable only by the sender account. Never place a private key or token in a unit command line.

Install `/etc/new-api/interaction-capture.env` and `/etc/new-api/interaction-package-sender.env` as root-owned `0600` files and grant each service account read access through the service-manager environment-file mechanism. The sender unit runs as `interaction-package-sender` with state rooted at `/var/lib/new-api/interaction-package-sender`; set `INTERACTION_PACKAGE_DIR` to the package subdirectory used by the capture/sealing job. Rotate environment files atomically and restart the unit after a change.

## Transfer and retries

The sender first posts a manifest, then streams the archive with its declared size and hash. A retry of the same batch is idempotent when the manifest and hash match. A conflicting hash is a permanent failure. Timeouts, capacity responses, and temporary relay errors are retryable; the next timer run retries the retained archive. Sender logs and receipts contain only batch ID, status, hash, size, and timestamps.

After a confirmed receipt, `Reconcile` removes the archive, manifest, receipt, and transfer log together. Cleanup is attempted only after the relay binds source ID, batch ID, size, and hash. Failed or unconfirmed transfers retain all package files. Do not manually delete a retained package until its status has been reconciled.

## Operations checklist

1. Verify the configured window is in the future and no longer than 24 hours.
2. Verify the source ID and certificate files belong to this service account.
3. Start the capture and sender units; inspect aggregate counters and relay status.
4. Confirm package size/hash and exact body preservation in a synthetic test before enabling a production window.
5. On failure, leave files in place, capture the batch ID and status, and retry after relay health returns.
6. Record only aggregate counts and capacity state in change notes.
