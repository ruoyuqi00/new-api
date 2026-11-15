# Interaction Package Relay and Metadata De-identification Design

## Status

Design for review. This design supersedes the earlier assumption that the
capture body should replace IP literals. The approved privacy boundary is
metadata de-identification: request and response text are retained exactly as
captured, while structural identity and network fields are excluded.

## Goal

Run the existing one-day interaction capture on each business server, seal its
output into encrypted, checksummed delivery packages, transfer those packages
to an independent relay server, and upload only the packages explicitly
selected by the operator to Backblaze B2. A business server must know only the
relay transfer protocol; it must not receive B2 credentials or B2 object
layout.

## Non-goals

- The relay never accepts individual interaction events.
- The relay never decrypts, parses, or redacts package bodies.
- Business servers never connect to B2 and never contain B2 credentials.
- Upload is manual and explicit; there is no automatic B2 upload on package
  receipt.
- The system does not claim semantic anonymity of user-supplied text. The
  exact request/response text may itself contain names, addresses, secrets, or
  other personal information because the user explicitly requires text
  preservation.

## Privacy and data boundary

The persisted event contains only approved interaction fields and the exact
request/response text. The following structural fields are prohibited from
events, manifests, summaries, transfer logs, B2 object metadata, and operator
logs:

- request IDs, upstream request IDs, user IDs, usernames, display names,
  emails, phone numbers, OAuth/payment/referral identifiers, and user/group
  ownership fields;
- client, proxy, forwarded, server, and upstream IP fields;
- `Authorization`, `Cookie`, `X-Forwarded-For`, `X-Real-IP`, `Forwarded`,
  `Via`, API keys, access tokens, refresh tokens, provider credentials, and
  private task data;
- channel IDs, database rows, arbitrary context values, absolute host paths,
  hostnames, and source-to-machine mappings.

Request and response text are preserved byte-for-byte after normal protocol
decoding. IP literals or other personal information appearing inside that text
are not rewritten. Operational documentation must state this limitation
clearly so that “脱敏” is never interpreted as content anonymization.

## Package format

The business server creates one or more encrypted parts and a manifest after an
observation window. Each package has a random persistent `source_id` assigned
to the business server and a random unique `batch_id`. Neither value may be
derived from an IP address, hostname, domain, user, or deployment name.

The package contains only the encrypted capture parts and a manifest. The
manifest records:

- format/schema version;
- source ID and batch ID;
- observation start and end timestamps;
- part names and sequence numbers;
- ciphertext byte sizes and SHA-256 digests.

The manifest contains no event text, identity field, business address, real
absolute path, or source-to-machine mapping. Package filenames use source and
batch IDs only and are safe for transfer-side routing.

## Business-server sender

The sender authenticates to the relay with a source-specific credential over a
mutually authenticated encrypted connection. The source identity is derived
from the authenticated credential; a client-supplied source ID is advisory and
cannot select another source.

The sender uploads a package through a streaming endpoint with a bounded body
size. The relay returns a receipt only after the temporary file has been fully
written, its size and SHA-256 match the manifest, and the batch has been
atomically marked `ready`. A retry with the same source, batch, size, and hash
returns the existing state. A retry with the same batch and a different hash
is rejected.

The sender keeps the encrypted package while the batch is pending or failed.
After the relay reports the B2 upload as confirmed, the sender removes only the
corresponding package, receipt, and transfer log. Shared directories and other
sources are never scanned or deleted. The sender never logs package contents,
credentials, peer addresses, or the B2 destination.

## Relay receiver and queue

Each source has an isolated directory tree, capacity limit, concurrent upload
limit, and credential. Incoming files use a random temporary name and a
`.partial` marker. The receiver rejects path traversal, symbolic links,
overwrites of completed batches, cross-source reads/deletes, malformed
manifests, size mismatches, and digest mismatches. Only a fully validated file
is atomically renamed to `ready`.

The relay persists the minimum state required for idempotence and recovery:
source ID, batch ID, ciphertext digest, byte size, current state, and B2 object
keys after success. Detailed transmission logs are ephemeral and contain no
payload, credentials, IP address, hostname, or user information. Once a batch
is confirmed uploaded, the relay deletes its temporary package and detailed
transfer log while retaining the minimal tombstone needed to reject a
conflicting replay.

Capacity exhaustion is explicit. The receiver returns a bounded error and the
business server keeps its package. No failed package is silently deleted and
no failed upload is reported as successful.

## Manual B2 upload

The relay operator selects complete `ready` packages manually. “Upload N” means
N complete packages in queue order unless exact batch IDs are supplied. No
package is uploaded merely because it arrived.

For each selected package, the relay uses its own B2 credentials and network
egress. The object key is constructed from the actual upload date in
`Asia/Shanghai`:

```text
ins/YYYY-MM-DD/<source_id>_<batch_id>_part-0001.tar.zst.age
ins/YYYY-MM-DD/<source_id>_<batch_id>_manifest.json
```

The upload date is independent of the observation date. The relay records the
write response and the provider-supported checksum result. It does not claim a
read-back verification when the B2 credentials cannot read objects. After
success it sends the final receipt to the business server, deletes only the
corresponding local temporary package and detailed log, and retains the minimal
batch tombstone. Failed batches remain available for retry.

B2 credentials are stored only in a root-owned secret file or equivalent
secret manager on the relay. They never appear in source code, package files,
business-server configuration, process arguments, or logs.

## Collection sequence

1. Deploy and test the relay receiver with synthetic encrypted packages.
2. Adapt the business capture integration to the current production baseline;
   do not replace production with the older capture worktree wholesale.
3. Configure the business sender with its source credential, relay endpoint,
   encryption recipient, storage cap, and one observation window.
4. Run a bounded one-day capture window (maximum 24 hours plus the existing
   drain period). Capture failures never block user traffic.
5. Seal, validate, and transfer completed packages to the relay. Do not start
   B2 upload unless the operator explicitly selects packages.
6. Reconcile gateway counters, relay receipts, package manifests, and the
   local summary before treating the observation run as complete.

## Documentation deliverables

The business-facing runbook will be
`docs/operations/INTERACTION_PACKAGE_SENDER.md`. It will explain event-field
exclusion, exact body-preservation semantics, package creation, source and
batch IDs, manifest checksums, relay authentication, retries, receipts,
failure handling, and safe local cleanup. It will not contain B2 provider
names, endpoints, bucket names, object prefixes, access keys, secret keys, or
relay-to-machine mappings.

The relay-only runbook will document capacity, queue inspection, manual upload,
B2 date-prefix construction, provider checksum limits, success cleanup, and
secret-file permissions. It is not supplied to business-server operators.

## Validation

- Unit tests prove forbidden structural fields never enter events, manifests,
  summaries, transfer logs, or B2 metadata while request/response text is
  preserved exactly.
- Integration tests cover authenticated source isolation, partial-file atomic
  commit, size/digest mismatch, duplicate same-hash retry, duplicate
  different-hash rejection, capacity backpressure, restart recovery, manual
  upload selection, success cleanup, and failed-upload retention.
- Synthetic packages are used for all relay tests. No real business package is
  uploaded during implementation or preflight verification.
- Repository scans verify that B2 secrets, business addresses, real source
  mappings, payloads, and credentials are absent from tracked files and logs.
