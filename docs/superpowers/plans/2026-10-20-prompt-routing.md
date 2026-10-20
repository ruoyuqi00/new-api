# Latest User Prompt Routing Implementation Plan

**Goal:** Route the latest user text to administrator-selected compatible channels when a configured rule matches, otherwise preserve normal routing.

**Approved design:** The conversation approved keyword/regular-expression rules scoped to groups and models, ordered by priority, with compatible target channels and normal fallback. The user selected latest-user-message matching. Rule hits must not write normal session affinity; server-side response chains retain their original routing. Admin-only diagnostics must not expose prompt text or rule metadata to users. UI is reviewed locally before deployment.

**Architecture:** Store one validated JSON rules option, cache compiled immutable rules, and select matching channels before ordinary affinity in the existing distributor. The existing controller handles subsequent retries and accounting. Use the existing settings layout and components for rule cards/editor, and backend matching for a draft-rule tester.

**Tech Stack:** Go/Gin/GORM, existing option storage (SQLite/MySQL/PostgreSQL), Go RE2 regex, React/TypeScript/Base UI/Bun/i18next.

## Global constraints

- Default rules are empty; no production changes or deployment in this task.
- Match the latest user message's text only for Chat Completions, Responses, Claude Messages and Gemini generateContent; ignore history/system/tool/image fields. Preserve request body bytes.
- Never widen token group/model access, change the requested model, modify prices, or replay published output. Explicit channel selection, stored Responses chains and conversations bypass prompt routing.
- Highest numeric rule priority wins, stable list order breaks ties. Case-insensitive substring and Go regex are supported. Scope lists and target IDs are explicit and nonempty.
- Validate before persistence; cap rules/pattern sizes; compile only on configuration change. Configuration reads use existing option locking.
- Target must be enabled and support the group, model, protocol and pool capacity. Try rule targets in order, then normal routing. Exclude rejected setup targets. Keep normal affinity cache separate.

## Task 1: Configuration and matcher

Files: `setting/operation_setting/prompt_routing_setting.go`, `model/option.go`, `service/prompt_routing.go`, corresponding Go tests.

- [x] Write deterministic tests for latest-user extraction across four protocols, history/system/tool exclusion, stateful exclusion, rule priority/scope/case/regex, malformed config rejection and body preservation.
- [x] Run `go test -p 2 ./service ./setting/operation_setting -run PromptRouting -count=1` and confirm red.
- [x] Implement `ParsePromptRoutingRules(raw string) ([]PromptRoutingRule,error)`, immutable compiled rule cache, and `MatchPromptRouting(c, model string, groups []string) *PromptRouteMatch`.
- [x] Add model option validation to reject malformed/oversized configuration before DB writes and run targeted tests. Commit the reviewed implementation together after acceptance checks.

## Task 2: Routing and admin contracts

Files: `middleware/distributor.go`, `middleware/prompt_routing.go`, `service/channel_affinity.go`, `service/log_info_generate.go`, `controller/relay.go`, `controller/prompt_routing.go`, `router/api-router.go`, integration tests.

- [x] Write tests that a rule target overrides priority/ordinary affinity, nonmatches retain normal behavior, disabled/foreign/busy targets fall back, body remains intact, and hits cannot poison normal affinity. Also cover pinned requests, cooldown, 32 rejected setup targets and retry-stage recovery.
- [x] Implement selection before ordinary affinity using the same authorization, protocol and pool checks. Keep response-chain recording while skipping the normal affinity key on prompt hits. Normal retries use existing controller policy.
- [x] Add admin-only safe channel/group options and draft matcher endpoints under the existing root-auth option route; draft test uses the production Go matcher and creates no outbound requests.
- [x] Append rule name/actual channel/first successful target/outcome to `admin_info` only. Verify red-to-green routing and API contracts; combine in the reviewed implementation commit.

## Task 3: Brand settings UI and local acceptance

Files: `web/default/src/features/system-settings/models/prompt-routing/*`, models section registry/defaults/types, six locale files, local browser verification script and handoff.

- [x] Add a Prompt Routing settings section using existing brand-aware settings containers, card list, enable/edit/delete actions, explicit group/model/channel controls, and a draft test panel. Persist the complete rule array atomically through existing option update API.
- [x] Use React Query for option data; React Hook Form/Zod for editor validation; Base UI components with labels; translations through `add-missing-keys.mjs` and `bun run i18n:sync`.
- [x] Run backend focused/full tests with `-p 2`, `bun run typecheck`, touched-file lint/format and `bun run build`.
- [x] Use only local fixtures for real browser save/edit/match/no-match/error flows; check desktop/mobile and light/dark screenshots and uncaught errors against the accepted production UI baseline.
- [x] Review final diff and document verification and local preview URL. Commit task files locally; keep production unchanged until separately authorized.

## Acceptance evidence

- Backend final-source `go test -p 2 ./...`: 40 tested packages passed, zero failed events. Captured in task scratch `backend-verified.jsonl`.
- Frontend final-source typecheck and production build passed; 18 deterministic schema/concurrent-draft tests passed; touched-source lint passed. Six locales each include the 57 new keys without altering existing translations.
- Browser with the actual embedded production build: real login, positive/negative matching, edit/save/reload, target channel order, adding a rule, invalid Go regex handling and discard all passed. Channel-name search is verified against the real Base UI dropdown; the shared MultiSelect keeps IDs unchanged.
- Desktop/mobile, light/dark screenshots inspected. Mobile can scroll to the draft tester and to the lower editor fields. No horizontal page overflow or uncaught page errors. Matcher tests leave user quota, used quota and request count unchanged.
- Both new endpoints reject anonymous requests with 401 and authenticated ordinary users with 403. Their option projection excludes channel keys.
- Review regressions fixed: interrupted-stream affinity poisoning, repeated setup-invalid targets blocking fallback, recovery-stage target selection not being marked, and remote refresh overwriting an editor's original rule. Successful rule-target selection is marked only after setup and lease acquisition in all three selection paths.
- Local preview: `http://127.0.0.1:13055/system-settings/models/prompt-routing`, independent SQLite and unreachable local fixture upstreams, scheduled tasks off. Scratch: `D:/newapi-710-yuapi/tmp/prompt-routing-20261020`. No production config, DB, container or unrelated project was changed. No Docker services started.
- Operator guide: `docs/prompt-routing.md`.
