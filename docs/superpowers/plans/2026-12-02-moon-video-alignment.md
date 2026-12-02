# Moon video alignment implementation plan

> **For agentic workers:** Use superpowers:subagent-driven-development to implement the independent tasks below. Track verification before release.

**Goal:** Align channel 2598 with the current Moon protocol and charge its undiscounted base prices multiplied by 1.20.

**Architecture:** Preserve the deployed 2bd168f2a gateway and unrelated providers. Add a versioned Moon task lifecycle, durable user-scoped idempotency, and use existing video tier pricing and dashboard components. Only new Moon tasks enter automatic reconciliation; historic tasks are left unchanged.

**Tech Stack:** Go/Gin/GORM, MySQL/PostgreSQL/SQLite, existing React dashboard.

**Spec:** User attachment `C:/Users/ASUS/.codex/attachments/8e08f3a0-0193-44e4-b9c0-d0a29a568b21/已粘贴的文本.txt` and `D:/newapi-710-yuapi/tmp/moon-video-audit-20261202`. The audit's discounted-price proposal is superseded: use list_rates/base_rates, never discounted rates.

## Global constraints

- Start from deployed commit 2bd168f2abe97fb01bc4acf1575469495cb91405; preserve the dirty root checkout.
- Seedance list_rates ×1.2; H3 base_rates ×1.2; PT/Wan published base prices ×1.2; fixed models 6.6 and 7.2 per task. Existing Moon group ratios are both 1.
- JSON encoding uses common wrappers; additive schema and GORM support all three databases.
- Do not enable global UPDATE_TASK or refund historic tasks. No paid generation without a deliberate validation need.
- Preserve hidden keys, upstream cost privacy, existing branding, and other-provider behavior.

## Task 1: Model capabilities and prices (isolated protocol/pricing worker)

**Files:** common/model.go, setting/operation_setting/video_tier_pricing.go, setting/ratio_setting/model_ratio.go, relay/channel/task/sora/*, corresponding tests.

- [ ] Write deterministic failing regressions: PT2.5 duration 4 accepted, PT reference video rejected, fixed model 30 seconds charged once, release_pending not complete, missing authoritative token usage not billed as complete.
- [ ] Run `go test ./relay/channel/task/sora ./setting/operation_setting ./setting/ratio_setting ./common` and confirm new regressions fail.
- [ ] Add fixed model definitions and base-price tables. For example Mini 720p no-reference rate is `23 * 1.2 = 27.6`, fixed55 rate is `5.5 * 1.2 = 6.6`.
- [ ] Align supported fields/statuses and conservative quote reservation. Keep raw JSON forwarding and unknown fields intact.
- [ ] Re-run relevant tests and provide exact red/green evidence.

## Task 2: New Moon settlement and scoped reconciliation (billing worker)

**Files:** model/task.go, service/task_moon*.go, service/task_billing.go, service/task_polling.go, service/task_submission.go, controller/system_task_handlers.go; corresponding tests.

**Interfaces:** `model.Task.Lifecycle string`, `model.TaskLifecycleMoonV1 = "moon_v1"`. Only taskSubmissionRecord for new Moon requests sets this marker. Main worker integrates submission controller hooks if needed; communicate their exact signatures.

- [ ] Write failing real-database tests for reserved cost vs actual usage, one-time failure refund, one-time concurrent settlement, retry after partial failure, UNKNOWN recovery, and polling isolation with UPDATE_TASK=false.
- [ ] Run new regressions to confirm failures, then implement atomic accounting and terminal state transitions using GORM transactions/CAS.
- [ ] Settle only authoritative completed usage; retain pending/unknown states, do final checks before 24h result-loss closure, never refund an available result with pending usage.
- [ ] Ensure accepted new Moon tasks preserve funds but defer final usage/log accounting until completion. Preserve all legacy/provider contracts.
- [ ] Re-run billing/polling/submission tests.

## Task 3: Durable user-scoped idempotency (idempotency worker)

**Files:** new model/service Moon idempotency files, model/main.go migration registration, relay/relay_task.go hook if required. Do not edit task billing/polling or controller/relay.go.

- [ ] Test same user/key/body reuses task and charge, mismatched body returns409, different users do not collide, concurrent duplicate does not submit upstream, crash never permits duplicate submission.
- [ ] Persist key hash + normalized JSON digest + public task ID with unique user/key constraint; validate1–128 visible ASCII. Namespace upstream keys by local identity so two users cannot collide at the shared upstream account.
- [ ] Expose integration hooks to the main worker; failed pre-write attempts can be safely retried, ambiguous accepted requests remain linked to their durable task.
- [ ] Confirm tests fail before implementation and pass after.

## Task 4: Free quotes and download compatibility (main worker)

**Files:** controller/video_quote.go, controller/video_proxy.go, router/video-router.go and focused tests.

- [ ] Write failing HTTP tests for free quote without task/funding writes, sell-price output, HEAD and Range206/416 handling.
- [ ] Use existing auth/distribution and pricing helpers for quote. Only quote upstream freely; never submit a generation or disclose upstream costs.
- [ ] Limit download changes to Moon. Forward Range/If-Range, preserve206/416 headers, strip authentication on cross-origin redirects, supportHEAD.
- [ ] Run controller/router/relay integration tests.

## Task 5: Integrated verification and release

- [ ] Review combined changes independently, fix material findings and run targeted regression packages plus compile.
- [ ] Re-fetch Moon model/quote data before release and build complete model-tier price payload from published base fields.
- [ ] Snapshot channel2598 and affected options; prepare image and candidate with background work disabled until cutover.
- [ ] Validate candidate health and prices, hot-switch with the established Caddy workflow and retain the old container/image for rollback.
- [ ] Verify new healthy version, channel model list, all pricing tiers, scoped task worker, quote responses and unaffected other-provider endpoints.
- [ ] Record release IDs, checks, rollback and limitations. Leave old tasks unchanged.
