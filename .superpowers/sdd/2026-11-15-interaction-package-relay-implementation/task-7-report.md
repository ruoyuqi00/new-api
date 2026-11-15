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
