# Moon video protocol and base pricing (2026-12-02)

This change extends the deployed gateway baseline `2bd168f2abe97fb01bc4acf1575469495cb91405` for Moon channel 2598. Existing dashboard tier pricing components render the supplied metadata; no frontend rebuild is required.

## Price contract

Prices use the authenticated `/v1/models` undiscounted `billing.list_rates` for Seedance, `billing.base_rates` for H3/PT/fixed models, and published `billing.prices` for Wan, multiplied by 1.20. Existing configured user/group ratios apply after these base prices. Upstream time and account discounts are not passed through as base prices.

| Model | Tier | Base selling price |
| --- | --- | --- |
| seedance-2-0-mini-official | 480p / 720p | 27.6 without video / 16.8 with video, per million video tokens |
| seedance-2-0-fast-official | 480p / 720p | 44.4 / 26.4 per million video tokens |
| seedance-2-0-official | 480p / 720p | 55.2 / 33.6 per million video tokens |
| seedance-2-0-official | 1080p | 61.2 / 37.2 per million video tokens |
| seedance-2-0-official | 4k | 31.2 / 19.2 per million video tokens |
| seedance-2-5-official | 720p | 84 / 50.4 per million video tokens |
| seedance-2-5-official | 1080p | 92.4 / 55.2 per million video tokens |
| minimax-h3 | 480p / 768p / 1080p / 2k / 4k | 0.06 / 0.096 / 0.132 / 0.18 / 0.276 per second |
| wan3.0-video | 480p / 720p / 1080p | 0.228 / 0.276 / 0.30 per billable second |
| wan3.0-video-prime | 480p / 720p / 1080p | 0.24 / 0.30 / 0.36 per billable second |
| seedance2.0-9-3-3-PT | 480p / 720p | 0.408 / 0.504 per second |
| seedance2.5-30-10-10-PT | 480p / 720p | 0.54 / 0.804 per second |
| SD2.5-30-10-10-PT-5.5 | 720p, 4–30 seconds | 6.6 per successful task |
| seedance2.5-30-10-10-6 | 720p, 5–30 seconds | 7.2 per successful task |
| grok-v1.5-video | 720p | 0.72 per successful task (free quote available although not listed in models) |

The current upstream PT 2.5 supports 4–30 seconds and only 480p/720p. Both PT models reject reference videos. Unavailable `seedance2.0-fast-PT` is removed from channel 2598 new-task offerings; historic retrieval remains recognized.

## Task and accounting contract

New Moon requests require `Idempotency-Key` with 1–128 visible ASCII characters. Claims are durable and scoped by local user; semantic JSON ordering/number formatting does not create a second charge. Changed parameters return 409. Upstream keys are namespaced so separate local users cannot collide in the shared Moon account.

Every new request passes the free upstream quote before reservation. Selling prices remain local; upstream costs are not exposed. Token reservation uses the quoted upper token bound; Wan uses quoted billable seconds. Quotes create neither a task nor a reservation.

Only new tasks with `lifecycle=moon_v1` use the new atomic reservation and terminal accounting. Final video token usage replaces estimated reservations, refunding or reserving the difference once. Failure releases reserved funds once. Wallet, token, subscription, usage counters, and the terminal marker share one database transaction; log writes retry using a unique task key.

New Moon tasks reconcile while global `UPDATE_TASK=false`; historic tasks remain excluded. No-ID ambiguous submissions are never queried using the local public ID or blindly resubmitted. Moon currently documents no lookup endpoint by idempotency key; unresolved identities retain funds until the 24-hour result-loss closure. Available results with pending usage or funding remain pending even after 24 hours. Download URLs become public only after successful local settlement.

Moon accounting requires `BATCH_UPDATE_ENABLED=false`, as in the deployed baseline. Enabling legacy batched quota writes rejects new Moon reservations and postpones supplementary debits, preventing competition with unflushed charges. Subscription reservations retain their quota-reset period so a late refund cannot erase unrelated consumption from a new period.

Authenticated downloads support GET/HEAD, Range, HTTP 206/416, and selected-task credentials. Cross-origin redirects strip authorization. Task queries have a bounded timeout and polling attempts advance backoff even on unavailable identities or upstream errors.

## Validation and rollout

Regression coverage includes repeated HTTP submission, conflicting parameters, concurrency, exact JSON numbers, rollback after failed accounting, log database outages, failed generation refunds, actual token deltas, zero authoritative usage, insufficient settlement funds, reset-period refunds, polling fairness, unavailable result identities, pending usage without a URL, free quote privacy, and range downloads. Existing provider package regressions remain part of release validation.

Rollout preserves the deployed frontend assets and interaction-capture mounts. Stage a worker-disabled candidate, verify health and assets, switch Caddy without terminating existing streams, apply complete tier prices and channel models through the management API, drain the old scheduler safely, then switch to the new master. Retain the previous image/container and configuration snapshots for rollback. Production verification uses free quotes and public pricing; paid generation is not part of these checks.
