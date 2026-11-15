# Task 7 report

Implemented the operations runbooks, service units, environment placeholders, and synthetic end-to-end integration coverage.

## Changes

- Added business sender and relay operator runbooks with the required metadata, exact-byte, mTLS, retry, receipt, cleanup, capacity, checksum, and secret-file guidance.
- Added hardened systemd units for capture and relay with dedicated accounts, root-owned environment-file paths, private temporary directories, bounded restarts, and no command-line secrets.
- Added `.env.example` placeholders for capture, sender, relay TLS, and relay-only object settings.
- Added `pkg/interactionintegration/integration_test.go`: two synthetic certificate identities, isolation, duplicate/conflict handling, exact body checks, manual count and date-prefix upload selection, failure retention, success tombstones, sender reconciliation cleanup, and a fake object server that records PUT-only traffic.

## Verification

- `go test ./pkg/interactionintegration -count=1` — passed.
- `go vet ./pkg/interactioncapture ./pkg/interactionpackage ./pkg/interactiontransfer ./pkg/interactionrelay ./cmd/interaction-capture ./cmd/interaction-package-sender ./cmd/interaction-package-relay` — passed.
- Three requested binaries built successfully with `-trimpath`.
- `git diff --check` — passed.
- The full requested test command reached unrelated existing failures: a middleware rate-limiter mutex panic and linker memory exhaustion while compiling `controller`/relay packages under parallel load. The interaction packages themselves passed.

## Scope

No deployment, real destination upload, or production capture was performed.

## Review round 1 fixes

- Removed relay-only destination settings from the shared `.env.example`; the business sender surface now contains only capture/sender settings. Added an integration policy test that scans the shared environment file and sender runbook for relay-only provider setting names.
- Hardened `scripts/interaction-package-sender.service` with a dedicated account, root-owned environment-file path, explicit working/state directories, private temporary storage, bounded restart behavior, and journal-only output.
- Extended integration assertions for failed archive and manifest retention, successful removal of the exact archive and manifest while retaining an unrelated marker, and forbidden-field absence from transfer logs.

Focused verification after the fixes:

- `go test ./pkg/interactioncapture ./pkg/interactionpackage ./pkg/interactiontransfer ./pkg/interactionrelay ./pkg/interactionintegration -count=1` — passed.
- Targeted vet, three trimmed binary builds, forbidden-setting scan, and `git diff --check` — passed.

Residual documentation review: the sender runbook now states that preserved request/response text may contain identifying or secret information and that structural field removal is not content anonymization.

## Final review fix wave

- Implemented the collector protocol (`POST /v1/events`, `GET /healthz`) with bounded JSON input, structural event validation, durable batch append, stable event IDs, retry deduplication, and no payload logging.
- Wired the capture command to serve through mutual TLS during the capture and drain window, recover expired windows for sealing, and seal encrypted parts into the configured sender package directory using source and batch IDs.
- Added an end-to-end synthetic test that posts an event through the collector, retries the same batch, rejects partial invalid batches, decrypts the sealed archive to verify exact request/response text, checks manifest hashes, and submits through the sender relay path.
- Enforced HTTPS for production object uploads; HTTP is available only through an explicit test-only B2 configuration flag. Added deterministic ready-queue tie breaking and source-ID path validation.
- Sanitized targeted task, Midjourney, Gemini, and upstream transport diagnostics to avoid IDs, addresses, reasons, or response payloads; added sentinel coverage.

Focused interaction, collector, relay, Gemini, and sender tests passed; targeted builds and `git diff --check` passed. Broad vet still reports the repository's pre-existing unreachable code in `controller/yucore_media.go`; the broad controller suite remains noisy/failing on existing fixture/database behavior.

Final cleanup removed the extra trailing blank EOF lines from the sender service and timer units; `git diff --check` passes.

Final hardening added a sender unit assertion for the systemd-provisioned shared capture state directory and all-or-nothing `AppendBatch` rollback with a second-event capacity regression. Focused package/cmd tests, targeted vet, trimmed builds, and `git diff --check` pass.

The rollback snapshot is batch-local: it reads only affected summary/event-ID metadata and tracks candidate files, never traversing or copying historical encrypted parts. Sender/capture WorkingDirectory and package paths now use `/var/lib/interaction-capture`, matching `StateDirectory=interaction-capture`.
