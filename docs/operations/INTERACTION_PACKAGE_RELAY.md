# Interaction package relay runbook

This runbook is for the isolated relay host. It accepts encrypted packages over mutual TLS, keeps source queues separate, and performs a manually selected upload to the configured object destination.

## Source registration and limits

Register one opaque source ID and one SHA-256 client-certificate fingerprint per business sender. Use placeholders such as `<SOURCE_ID>` and `<CERTIFICATE_SHA256>` in examples and keep the registration file root-owned (`0600`). Set global and per-source byte limits and concurrent-upload limits. A manifest from a different certificate, source ID, or conflicting batch hash is rejected.

The relay stores only manifests, state records, and encrypted archives. Health and status responses expose source ID, batch ID, state, size, and hash; they do not read or return payload bytes. Failed writes remove partial files and mark the batch failed so a later retry can reuse its reservation.

## Inspecting state

Inspect the state directory as the relay account. A `ready` batch has a manifest and archive; `failed` batches retain their record for retry and audit. Do not use recursive content tools against the archive. Review aggregate capacity, source queue counts, and status records instead.

## Manual upload

Uploads are explicit operator actions:

```text
interaction-package-relay upload --count 1
interaction-package-relay upload --count 1 --source-id <SOURCE_ID>
interaction-package-relay upload --batch-id <BATCH_ID> --source-id <SOURCE_ID>
```

`--count` selects complete ready batches in queue order. `--batch-id` selects exactly one batch and requires its source ID. The uploader writes two objects per successful batch using an Asia/Shanghai date key (`ins/YYYY-MM-DD/<source>_<batch>_...`). The date is the upload time, not a client supplied value.

The object API must return the requested SHA-256 checksum. A missing or mismatched checksum is a failed upload and the local archive remains ready. The relay never reads objects back and never issues delete requests. Configure the destination credential with write-only object permission and no read or delete permission.

## Secrets and service files

Install `/etc/new-api/interaction-package-relay.env` as a root-owned `0600` file. Store destination settings in a root-owned JSON secret file with mode `0600`; reference the file through `INTERACTION_PACKAGE_RELAY_B2_SECRET_FILE`. Use placeholders such as `<OBJECT_ENDPOINT>`, `<OBJECT_REGION>`, `<OBJECT_BUCKET>`, and `<OBJECT_PREFIX>` in templates. Keep both files outside source control and rotate them through the host secret-management process.

On success, the relay records object keys and a confirmation timestamp, then removes the local archive and manifest while preserving the state tombstone. On failure, retain the archive and state record, inspect the error and capacity counters, and retry with an explicit count or batch ID.
