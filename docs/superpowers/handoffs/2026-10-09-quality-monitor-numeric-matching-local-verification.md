# Quality monitor numeric matching — local verification

Date: 2026-10-09 (Asia/Shanghai)

## Observed production behavior

Read-only inspection found the configured candy question used `exact` matching against `21`. Complete prose answers therefore failed that rule even when their conclusion was 21. Some replies concluded 29, so merely finding the substring 21 would incorrectly pass other answers. The inspected probe tasks succeeded; their calls were not API failures. A manual run also returned HTTP 409 while a scheduled run was active.

The inspected plan was unpublished. Ordinary-user visibility still requires publication and access to the selected group. This change does not publish plans, grant private-group access, rewrite historical results, or edit production configuration.

## Implemented behavior

- Add `numeric` matching for one signed integer or decimal reference. Compare an explicit final numeric conclusion using decimal equality while retaining the full answer.
- Request a separate `final_answer: NUMBER` line on numeric probes. The reference answer is never included in the upstream request; probe instructions survive channel parameter overrides.
- Accept strict plain numbers and recognized standalone conclusions/boxed answers. Ignore quoted/code examples and hypothetical or intermediate numbers. Conflicting, ambiguous, malformed, missing or truncated numeric conclusions remain `ungraded`.
- Preserve existing `exact`, `contains` and `manual` semantics.
- Label matching failures separately from API invocation failures. Treat HTTP 409 as an already-running notice and disable duplicate run buttons while a task is active.
- Poll the admin-only `/api/quality-monitor/latest-run` from the page so switching tabs does not stop completion updates. Refresh results for active-to-terminal transitions and new completed tasks, including the first scheduled run completing between idle polls.
- Keep public result filtering/redaction and site-funded probe accounting unchanged. All added copy is translated in six locales.

## Verification

- `go test -p 2 ./controller ./service ./model ./router` passed.
- `bun test src/features/quality-monitor`: 12 passed.
- Frontend typecheck, changed-file oxlint/oxfmt, production build and `git diff --check` passed.
- `PLAYWRIGHT_BASE_URL=http://127.0.0.1:13045 bunx playwright test e2e/quality-monitor.spec.ts --workers 1`: desktop and mobile passed. The previous preview first reproduced the stale-results failure. Coverage includes first scheduled completion between polls, tab switching, completion refresh, full answer display, numeric form and HTTP 409 notice.
- Local real adapter/server flow persisted passed/failed/ungraded answers and verified unchanged user quota, used quota and request count. Ordinary users saw no unpublished results; published results omitted channel IDs, internal errors, actual upstream model and estimated quota.
- Local real browser checks passed on desktop/mobile in light/dark themes, with screenshots visually inspected. No horizontal page overflow was found.

## Local review

Preview: `http://127.0.0.1:13045/quality-monitor`.

Isolated SQLite and fixture upstream artifacts are under `D:/newapi-710-yuapi/tmp/quality-monitor-answer-fix-20261009`. They use loopback ports 13045 and 13047, with production DSNs and Redis cleared. No Docker services, Sub2API, payment service or production data were changed for this fix.

After deployment approval, edit the numeric question's matching rule to `numeric` and keep its reference as `21`. Existing production exact plans and historical grades are not automatically migrated. Publication remains a separate admin choice. This parser grades supported explicit numeric conclusions; it does not semantically grade arbitrary prose or recalculate the question's reference.

The local code includes the previously verified adaptive brand performance baseline. This numeric matching fix has not been hot-switched to production.
