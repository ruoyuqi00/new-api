# Interaction Package Relay Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run metadata-deidentified interaction capture on the current business-server baseline, seal it into encrypted delivery packages, transfer packages to an independent relay, and upload only manually selected complete batches to B2.

**Architecture:** Port the existing capture implementation selectively onto the current production baseline, preserving request/response text exactly while removing structural identity and network fields. Add a package sealer and mTLS sender on business servers. Add a standalone relay receiver with per-source state and a manual B2 uploader; the relay never decrypts package contents and business servers never receive B2 configuration.

**Tech Stack:** Go 1.25.1, `net/http`, Gin middleware, `filippo.io/age`, `github.com/klauspost/compress/zstd`, AWS SDK v2 S3 client for the B2-compatible endpoint, repository JSON wrappers in `common/json.go`, systemd, and Testify.

**Spec:** `docs/superpowers/specs/2026-11-15-interaction-package-relay-design.md`

## Global Constraints

- Preserve request and response text exactly after normal protocol decoding; do not replace IP literals inside body text.
- Persist no request IDs, upstream IDs, user ownership fields, client/proxy/forwarded IP fields, authorization/cookie values, credentials, channel IDs, absolute paths, hostnames, or arbitrary context.
- Business servers only know the relay protocol and source-specific credential; B2 endpoint, bucket, prefix, and keys exist only on the relay.
- B2 upload is manual and explicit; package receipt never starts an upload.
- Source identity comes from authenticated mTLS certificate mapping; never trust a client-supplied source ID.
- Package receipt is streaming and atomic: `.partial` files are never eligible for upload.
- Duplicate same source/batch/hash is idempotent; same batch with another hash is rejected.
- Failed uploads remain available; successful batches delete only their own relay temporary files and business-side package/receipt/transfer-log files.
- Business JSON uses `common.Marshal`, `common.Unmarshal`, or `common.DecodeJson`; no direct JSON marshal/unmarshal in business logic.
- No secret, real source mapping, business address, body, or generated package enters Git, tests, docs, logs, or command arguments.
- All tests use synthetic encrypted packages and a local S3-compatible HTTP stub; no real business package is uploaded during implementation.

---

### Task 1: Port capture protocol with structural-only de-identification

**Files:**
- Create: `pkg/interactioncapture/types.go`, `request_text.go`, `response_text.go`, `redact.go`, `limits.go`
- Test: `pkg/interactioncapture/text_test.go`, `redact_test.go`, `limits_test.go`
- Create: `cmd/interaction-capture/main.go`
- Test: `cmd/interaction-capture/main_test.go`

**Interfaces:**
- Produces `Event`, `Summary`, `ExtractRequestText`, `ExtractResponseText`, `ValidateEvent`, `CanonicalEndpoint`, and `LoadWindow`.
- `Event` contains only event ID, timestamp, origin/upstream model names, canonical endpoint, request/response text, status, byte counters, token counters, and no IP-redaction counter.

- [ ] **Step 1: Copy only the protocol tests and types from commit `ab0b0065d` into the current baseline, changing expected body behavior.** Add table cases for OpenAI Chat/Responses, Claude, Gemini, embeddings, rerank, buffered JSON, and SSE. Include a sentinel IPv4/IPv6 inside request and response text and assert it is preserved exactly; assert forbidden headers, IDs, metadata, and binary payloads are absent.
- [ ] **Step 2: Run the focused tests to record the expected missing implementation failures.**

  ```powershell
  go test ./pkg/interactioncapture ./cmd/interaction-capture -run 'Test(Redact|Extract|Validate|Window)' -count=1
  ```

  Expected: package/function missing failures before implementation.
- [ ] **Step 3: Implement extraction using explicit allowlists.** Read only typed request fields and client-visible response text. Preserve role order, instructions, prompts, textual tool names/arguments, exact model names, and assembled stream deltas. Return typed errors for unsupported media/binary payloads and never copy headers, IDs, or arbitrary context.
- [ ] **Step 4: Replace the previous IP-redaction helper with a structural validation helper.** `RedactIPLiterals` is removed from the persisted path. `ValidateEvent` rejects forbidden structural fields and untrusted model/endpoint values; it does not inspect or rewrite `RequestText` or `ResponseText`.
- [ ] **Step 5: Run the focused tests and commit the protocol unit.**

  ```powershell
  go test ./pkg/interactioncapture ./cmd/interaction-capture -run 'Test(Redact|Extract|Validate|Window)' -count=1
  git add pkg/interactioncapture cmd/interaction-capture
  git commit -m "feat: add metadata-deidentified capture protocol"
  ```

### Task 2: Encrypted daily store and delivery package sealer

**Files:**
- Create: `pkg/interactioncapture/store.go`, `manifest.go`, `config.go`, `server.go`
- Create: `pkg/interactionpackage/types.go`, `seal.go`, `manifest.go`
- Test: `pkg/interactioncapture/store_test.go`, `server_test.go`
- Test: `pkg/interactionpackage/seal_test.go`, `manifest_test.go`
- Modify: `go.mod`, `go.sum`

**Interfaces:**
- `interactioncapture.NewStore(StoreConfig)`, `Append`, `Snapshot`, and `Close` write age-encrypted zstd JSONL parts and cumulative summaries.
- `interactionpackage.Seal(SealConfig) (PackageManifest, error)` creates one encrypted `.tar.zst.age` batch archive plus a plaintext metadata-only manifest.
- `PackageManifest` contains schema version, source ID, batch ID, observation window, archive name/size/SHA-256, and part list; it never contains event text or source-to-machine mapping.

- [ ] **Step 1: Write store and sealer tests before implementation.** Cover two events with exact body text, restart part numbering, cumulative summary, UTC date rollover, capacity rejection, interrupted journal recovery, package archive SHA-256, malformed manifest rejection, and forbidden-key scans over all metadata.
- [ ] **Step 2: Run the focused tests and record failures.**

  ```powershell
  go test ./pkg/interactioncapture ./pkg/interactionpackage -run 'Test(Store|Server|Seal|Manifest)' -count=1
  ```

- [ ] **Step 3: Add direct dependencies only for age and zstd if the current module does not already provide them directly.** Do not upgrade unrelated modules; inspect `go mod tidy` diff before keeping it.
- [ ] **Step 4: Implement the encrypted daily store.** Write JSONL through zstd and age, use `0600` files and `0700` directories, allocate sequence numbers with exclusive creation, atomically write manifests/summaries, and update counters only after durable writes. Do not write plaintext fallback files.
- [ ] **Step 5: Implement sealing.** Collect only completed encrypted parts and metadata summaries, write a tar stream into zstd, encrypt the archive with the configured age recipient, compute the ciphertext SHA-256 while writing, and atomically publish the archive and manifest. Refuse symlinks, path traversal, missing parts, date mismatch, and over-limit archives.
- [ ] **Step 6: Run store/sealer tests and commit.**

  ```powershell
  go test ./pkg/interactioncapture ./pkg/interactionpackage -count=1
  git add pkg/interactioncapture pkg/interactionpackage go.mod go.sum
  git commit -m "feat: seal encrypted interaction delivery packages"
  ```

### Task 3: Port gateway middleware and remove payload logging

**Files:**
- Create: `pkg/interactioncapture/client.go`
- Create: `middleware/interaction_capture.go`, `middleware/interaction_capture_test.go`
- Create: `controller/interaction_capture.go`, `controller/interaction_capture_test.go`
- Modify: `router/relay-router.go`, `router/main.go`, `main.go`, `controller/relay.go`
- Modify: `controller/channel-test.go`, `relay/compatible_handler.go`, `relay/responses_handler.go`, `relay/gemini_handler.go`, `relay/image_handler.go`, `relay/rerank_handler.go`, `relay/common_handler/rerank.go`, `relay/helper/stream_scanner.go`, and task/Midjourney handlers where request/response body logging is present
- Test: focused relay/controller regression tests for capture and logging

**Interfaces:**
- `interactioncapture.NewClient`, `Publish`, `Stats`, `Close` provide a bounded asynchronous mTLS publisher.
- `middleware.InteractionCapture`, `CaptureRequest`, and `SetCaptureModels` attach only approved typed fields to the Gin context.

- [ ] **Step 1: Write middleware tests against the current router.** Assert unchanged downstream buffered/SSE bytes, one assembled response, exact body sentinel preservation, model/upstream model capture, publication failure isolation, queue-full drops, and absence of peer IP/header/user ID in events or logs.
- [ ] **Step 2: Run those tests before implementation.**

  ```powershell
  go test ./middleware ./controller -run 'Capture|Interaction' -count=1
  ```

- [ ] **Step 3: Port the old capture client and middleware selectively.** Add asynchronous bounded queue admission, mTLS configuration, window checks, per-process stats files, response tee with in-memory limits, and no error/URL/peer-address logging. Remove all body calls to the previous redaction helper so text stays unchanged.
- [ ] **Step 4: Wire current `Relay` and task/media paths.** Set exact origin/upstream models, endpoint, typed request text, final response text, status, and usage counters after validation/relay selection. Do not call `ClientIP`, copy `model.Log`, inspect authorization/cookie headers, or serialize arbitrary Gin context. Realtime WebSocket remains excluded.
- [ ] **Step 5: Replace payload debug logs with fixed endpoint/status/byte-count messages.** Remove request/response body logging in the listed handlers and assert with `rg` that `requestBody:`, `text request body:`, `response body:`, and `stream scanner data:` are absent from capture paths.
- [ ] **Step 6: Run focused tests and commit.**

  ```powershell
  go test ./pkg/interactioncapture ./middleware ./controller ./relay/... -run 'Capture|Interaction|ChannelTest|Stream' -count=1
  rg -n 'requestBody:|text request body:|response body:|stream scanner data:' relay controller
  git add pkg/interactioncapture middleware controller router main.go relay
  git commit -m "feat: capture metadata-deidentified relay interactions"
  ```

### Task 4: Business package sender and receipt cleanup

**Files:**
- Create: `pkg/interactiontransfer/sender.go`, `status.go`, `tls.go`
- Test: `pkg/interactiontransfer/sender_test.go`, `status_test.go`
- Create: `cmd/interaction-package-sender/main.go`
- Test: `cmd/interaction-package-sender/main_test.go`
- Create: `scripts/interaction-package-sender.service`, `scripts/interaction-package-sender.timer`

**Interfaces:**
- `Sender.Submit(ctx, PackagePath) error` performs manifest negotiation and streaming content upload to the relay.
- `Sender.Reconcile(ctx) error` polls only authenticated batch statuses and removes a package, receipt, and transfer log after the relay reports confirmed B2 upload.

- [ ] **Step 1: Write sender tests using an `httptest` relay.** Cover mTLS file loading, source identity not taken from a request header, streaming body SHA/length, accepted/ready/pending states, same-hash idempotence, different-hash rejection, relay outage retention, confirmed-upload cleanup limited to the selected batch, and no B2 configuration accepted by the sender.
- [ ] **Step 2: Run sender tests to capture missing implementation failures.**

  ```powershell
  go test ./pkg/interactiontransfer ./cmd/interaction-package-sender -count=1
  ```

- [ ] **Step 3: Implement the sender.** Read only business-side relay settings, use client mTLS, stream the archive without loading it into memory, send the metadata-only manifest through `common.Marshal`/`common.DecodeJson`, and treat non-2xx responses as retryable or permanent by fixed category. Never log the relay URL, peer address, credentials, manifest body, or package path.
- [ ] **Step 4: Implement reconciliation and cleanup.** Scan only the configured package directory, verify local SHA before sending, poll authenticated status, and delete only the exact package/receipt/transfer-log files associated with a confirmed batch. Keep pending and failed packages.
- [ ] **Step 5: Run tests, build, and commit.**

  ```powershell
  go test ./pkg/interactiontransfer ./cmd/interaction-package-sender -count=1
  go build -trimpath -o bin/interaction-package-sender ./cmd/interaction-package-sender
  git add pkg/interactiontransfer cmd/interaction-package-sender scripts/interaction-package-sender.service scripts/interaction-package-sender.timer
  git commit -m "feat: transfer sealed packages to relay"
  ```

### Task 5: Standalone relay receiver and per-source state

**Files:**
- Create: `pkg/interactionrelay/config.go`, `auth.go`, `state.go`, `receiver.go`, `server.go`, `queue.go`
- Test: `pkg/interactionrelay/auth_test.go`, `receiver_test.go`, `state_test.go`, `server_test.go`
- Create: `cmd/interaction-package-relay/main.go`
- Test: `cmd/interaction-package-relay/main_test.go`

**Interfaces:**
- `Receiver.Prepare(ctx, PackageManifest) (UploadSession, error)` authenticates the source and reserves capacity.
- `UploadSession.WriteContent(ctx, io.Reader, int64) (BatchStatus, error)` streams to `.partial`, verifies exact size/SHA, and atomically marks `ready`.
- `Store.Status(sourceID, batchID) BatchStatus` and `Store.Ready(limit, sourceFilter, batchFilter) []Batch` provide durable recovery and manual selection.

- [ ] **Step 1: Write receiver tests first.** Cover authenticated source-to-certificate mapping, source ID mismatch, path traversal, symlinks, partial-file invisibility, size/SHA mismatch, duplicate same-hash acceptance, duplicate different-hash rejection, per-source capacity/concurrency, restart recovery, cross-source access denial, and fixed response bodies without peer IPs.
- [ ] **Step 2: Run the focused tests before implementation.**

  ```powershell
  go test ./pkg/interactionrelay ./cmd/interaction-package-relay -count=1
  ```

- [ ] **Step 3: Implement certificate fingerprint source binding.** Load a root-owned source configuration mapping certificate fingerprints to random persistent source IDs and limits. Ignore any client source ID that disagrees with the authenticated mapping.
- [ ] **Step 4: Implement the durable file state machine.** Use `state/<source_id>/<batch_id>/record.json`, `incoming/*.partial`, and `ready/` directories with `0700`/`0600` permissions. Persist only source/batch/hash/size/state/timestamps/object keys; do not persist peer addresses, hostnames, headers, or payload.
- [ ] **Step 5: Implement HTTP endpoints.** Provide `POST /v1/packages` for manifest negotiation, `PUT /v1/packages/{batch_id}/content` for streaming bytes, `GET /v1/packages/{batch_id}` for authenticated status, and `GET /healthz` for local health. Enforce request/body limits, exact one-value parsing, no automatic upload, and no access logging.
- [ ] **Step 6: Implement queue and backpressure.** Enforce per-source and global disk/concurrency caps, return explicit capacity errors, and never delete failed packages silently. On startup, recover only complete `ready` records and mark interrupted `.partial` sessions failed for retry.
- [ ] **Step 7: Run tests, build, and commit.**

  ```powershell
  go test ./pkg/interactionrelay ./cmd/interaction-package-relay -count=1
  go build -trimpath -o bin/interaction-package-relay ./cmd/interaction-package-relay
  git add pkg/interactionrelay cmd/interaction-package-relay
  git commit -m "feat: receive and isolate interaction packages"
  ```

### Task 6: Manual B2 uploader with date-prefix objects

**Files:**
- Create: `pkg/interactionrelay/b2.go`, `uploader.go`, `upload_command.go`
- Test: `pkg/interactionrelay/b2_test.go`, `uploader_test.go`, `upload_command_test.go`
- Modify: `go.mod`, `go.sum`

**Interfaces:**
- `B2Uploader.Put(ctx, objectKey string, r io.Reader, size int64, sha256 string) error` uploads one object through the S3-compatible API.
- `Uploader.Upload(ctx, Selection) UploadReport` uploads complete batches only and updates durable minimal state after each confirmed object set.
- CLI command: `interaction-package-relay upload --count N [--source-id ID] [--batch-id ID]`.

- [ ] **Step 1: Write fake-S3 tests.** Assert endpoint/region/bucket/prefix construction, actual upload date in `Asia/Shanghai`, archive and manifest object keys, content length, provider-supported checksum input, no delete/read calls, count selection of complete batches, exact-batch selection, failed-batch retention, and success cleanup/tombstone behavior.
- [ ] **Step 2: Add the AWS SDK v2 S3 module directly and run `go mod tidy`.** Inspect and reject unrelated module changes.
- [ ] **Step 3: Implement `B2Uploader`.** Configure a custom endpoint resolver for the B2 S3 endpoint, use credentials only from the relay secret loader, stream objects, and treat the write response plus supported checksum response as the success boundary. Never attempt object read-back or delete.
- [ ] **Step 4: Implement manual selection and queue order.** `--count N` counts complete batches, not individual files; exact batch IDs override count. Refuse zero/negative counts, incomplete batches, cross-source IDs, and attempts to upload automatically from the receiver.
- [ ] **Step 5: Implement success cleanup.** After every archive and manifest object is confirmed, write object keys and upload timestamp to the minimal tombstone, notify the business sender through status polling, remove only the relay batch temporary files and detailed log, and keep failed batches.
- [ ] **Step 6: Run tests and commit.**

  ```powershell
  go test ./pkg/interactionrelay -run 'Test(B2|Uploader|UploadCommand)' -count=1
  go build -trimpath -o bin/interaction-package-relay ./cmd/interaction-package-relay
  git add pkg/interactionrelay go.mod go.sum
  git commit -m "feat: manually upload selected packages to B2"
  ```

### Task 7: Operations documentation, service units, and end-to-end verification

**Files:**
- Create: `docs/operations/INTERACTION_PACKAGE_SENDER.md`
- Create: `docs/operations/INTERACTION_PACKAGE_RELAY.md`
- Create: `scripts/interaction-capture.service`
- Create: `scripts/interaction-package-relay.service`
- Modify: `.env.example`
- Create: `pkg/interactionintegration/integration_test.go`

- [ ] **Step 1: Write the business-server sender runbook.** Document structural field exclusion, exact body-preservation semantics, source/batch ID generation, package/manifest layout, mTLS sender configuration, retries, status reconciliation, failure retention, and exact cleanup. Do not mention B2 provider names, endpoint, bucket, prefix, access keys, secret keys, real IPs, hostnames, or source mappings.
- [ ] **Step 2: Write the relay operator runbook.** Document source certificate registration, capacity limits, state inspection without payload, manual `upload --count`/`--batch-id`, Asia/Shanghai date prefixes, checksum limitations, secret-file permissions, successful cleanup, failed retention, and no-read/no-delete B2 permissions. Use placeholders only.
- [ ] **Step 3: Add systemd units.** Run capture/sender/relay under dedicated accounts, use root-owned `0600` environment files, `PrivateTmp=true`, `NoNewPrivileges=true`, bounded restart behavior, explicit output/state paths, and no public access log. Never put a secret in a unit command line.
- [ ] **Step 4: Add an integration test with synthetic packages.** Start a temporary relay receiver and fake S3 server, send a package from two source certificates, assert isolation, duplicate handling, manual count selection, date-prefix keys, failure retention, success tombstones, sender cleanup, no B2 reads/deletes, exact body preservation, and forbidden-key absence from metadata/logs.
- [ ] **Step 5: Run the complete verification set.**

  ```powershell
  go test ./pkg/interactioncapture ./pkg/interactionpackage ./pkg/interactiontransfer ./pkg/interactionrelay ./pkg/interactionintegration ./middleware ./controller ./relay/... -count=1
  go vet ./pkg/interactioncapture ./pkg/interactionpackage ./pkg/interactiontransfer ./pkg/interactionrelay ./cmd/interaction-capture ./cmd/interaction-package-sender ./cmd/interaction-package-relay
  rg -n '0056d69b9239e75000000000a|K005owisEMx0snnfEQC655IGzKgVJx4|AWS_ACCESS|SECRET_ACCESS|Authorization|Cookie|X-Forwarded-For|ClientIP|requestBody:|response body:' docs scripts pkg cmd middleware controller relay
  git diff --check
  ```

- [ ] **Step 6: Build binaries and record results without deploying real data.**

  ```powershell
  go build -trimpath -o bin/interaction-capture ./cmd/interaction-capture
  go build -trimpath -o bin/interaction-package-sender ./cmd/interaction-package-sender
  go build -trimpath -o bin/interaction-package-relay ./cmd/interaction-package-relay
  git add docs/operations scripts .env.example pkg/interactionintegration
  git commit -m "docs: operate interaction package transfer safely"
  ```

- [ ] **Step 7: Preflight deployment.** Deploy the relay binary and synthetic package tests to the independent server without B2 upload, then deploy the current-baseline business binary/configuration with a future bounded window. Confirm the sender can reach the relay and that no production capture starts before the configured window.
- [ ] **Step 8: Start collection only after preflight evidence is recorded.** Generate a new random source ID and source certificate mapping, configure the one-day Asia/Shanghai window, verify health and mTLS, start the collector/sender, and record only aggregate counters and capacity state. Do not issue the B2 upload command.
