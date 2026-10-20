# Prompt Routing Customer Limits Implementation Plan

**Goal:** Add an opt-in routing switch and durable per-rule customer call limits without requiring downstream changes.

**Approved design:** The user approved trying automatic identity reuse with a shared YuAPI account budget when no reliable customer identity exists. They require a configurable N across new conversations, targeted backend enablement and an easy off switch. Local UI review remains required before any production switch.

**Architecture:** Extend the existing rules option with stable rule IDs and optional limits. Reserve one durable slot atomically when a usable preferred target is selected; retries share the reservation, and requests that never complete target setup release it. Global and per-rule disabling preserve usage. Ordinary routing continues on exhaustion or storage failure.

**Constraints:** Work only in the existing isolated worktree. No production changes, upstream calls or Docker services. Go/GORM SQLite/MySQL/PostgreSQL compatibility, common JSON wrappers, testify assertions. Reuse existing brand UI and six-locale translation workflow. Counters limit preferential routing, not ordinary channel availability or billing. IDs are opportunistic client claims, not authenticated individual identities.

## Task 1: Configuration and persistent quota

Files: `setting/operation_setting/prompt_routing_setting.go`, `model/prompt_routing_usage.go`, `model/main.go`, associated tests.

- [x] Test and implement global `prompt_routing_setting.enabled` default false; rule `id`, `limit_enabled`, `max_requests` default unlimited, positive N <= 1000000 when enabled; stable unique lowercase ID required for limited rules.
- [x] Test and implement `AcquirePromptRoutingUsage(ownerUserID int, ruleID, subjectHash string, maximum int) (bool,error)` and release on a table with a unique owner/rule/hash key and conditional atomic `used + 1` update.
- [x] Register the table in normal and fast migrations. Verify independent customer/owner/rule budgets, persistence and competing requests.

## Task 2: Routing lifecycle

Files: `service/prompt_routing.go`, new `service/prompt_routing_limit.go`, `middleware/distributor.go`, controller regression tests.

- [x] Read existing safety_identifier/user/metadata.user_id strings as claimed identity; never use conversation/session IDs, IP or user agent. Recognized session-bearing metadata uses its stable account component or falls back to the YuAPI owner. Hash identities; never persist raw values.
- [x] Bypass live matching when the global switch is off. The draft tester remains a pure text/config matcher and does not consume quota.
- [x] Reserve once when NextPromptRoutingChannel has a healthy authorized candidate. Track candidate provenance so ordinary fallback selecting the same channel is not marked as a preferred routing hit after exhaustion.
- [x] Finish setup marks the reservation committed in all three selection paths. Defer release in Distribute when every target fails setup. Repeated retries consume at most one slot per external request. Storage errors bypass preferred routing.
- [x] Verify cross-conversation and cross-key limits, missing-ID shared budgets, disabling/re-enabling, rejected targets refund, and no change to normal affinity/accounting.

## Task 3: Admin UI and local acceptance

Files: existing prompt-routing frontend, models defaults/types/registry, six locale files, operator guide.

- [x] Add an immediately saved master switch (separate from rule drafts), per-rule limit switch/N, stable IDs retained on edits/renames, rule-card summaries. Defaults remain off. Explain account fallback, persistent counters and preference-only limits.
- [x] TDD for changed schema/state contracts, typecheck, touched lint/format, production build.
- [x] Full backend tests with -p 2, read-only review, then rebuild only the isolated local preview and verify master toggle and cap form in desktop/mobile light/dark with actual API persistence.
- [x] Update docs and record final evidence. Do not deploy or enable production rules.

## Verification

- Model/config tests failed before implementation; routing integration explicitly failed on master-off and exhausted allowances before gating was added. Follow-up uppercase-ID contract failed before the cross-database correction.
- Final focused routing, service, model and config tests passed, including one preference count across real relay retries with a single billing settlement. Covers cross-key identity, missing-ID account sharing, persistent limits, ordinary selection of the same target after exhaustion, repeated release safety, storage failure fallback and both Claude account/session encodings.
- Final `go test -p 2 ./... -json`: 40 tested packages passed, zero failed events (`limits-backend-all.jsonl` in task scratch). Functional DB tests use SQLite; MySQL/PostgreSQL query compatibility was reviewed, not tested against live external servers.
- Final frontend typecheck and production build passed; 31 schema/state/identity tests passed, touched-source lint passed. Six locales each gained 14 keys; existing values unchanged; protected-header formatting checked by the UI worker.
- Browser against the actual embedded build passed: real login; master initially off; N=0 blocked; N=3 saved/reloaded; stable ID retained on rename; master toggle updates only its option while a dirty rule draft is preserved; saved disabling survives reload; draft tester works with master off and leaves quota/used_quota/request_count unchanged. Desktop/mobile and light/dark checked, no horizontal overflow or page errors.
- Read-only review identified a MySQL collation difference for mixed-case rule IDs. Config, model acquisition and frontend now reject uppercase IDs consistently; scoped re-review confirmed closure.
- Local preview remains `http://127.0.0.1:13055/system-settings/models/prompt-routing`, version `local-prompt-routing-limits-20261020`, master off. Task artifacts/screenshots are under `D:/newapi-710-yuapi/tmp/prompt-routing-20261020`. Only this task's local preview process was replaced. No Docker, production data/config, unrelated project or external upstream was touched.
