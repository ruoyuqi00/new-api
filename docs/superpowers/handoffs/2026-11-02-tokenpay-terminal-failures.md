# USDT terminal-failure rollout — 2026-11-02

The operator had manually handled failed USDT payments and requested that old invoices stop blocking new ones, failed callbacks stop automatically, and delayed callbacks never grant another balance credit.

## Source and validation

- YuAPI source: `3001442de1a0d8a76ab05925a37247eb8e1f9ab0`, branch `codex/tokenpay-terminal-failure-20261102`.
- TokenPay source: `ca3c99264907fdeb617a46f249ceac8eec14f022`, same branch name in the separate TokenPay repository.
- `go test ./model ./service ./controller -count=1` passed. The SHKeeper history fixture now explicitly initializes the TokenPay table used by shared history expiration.
- All 59 TokenPay tests passed, including single callback attempt, timeout/restart/concurrency protection, interrupted legacy attempts, expired exact-amount reservations, and rejection of expired EVM recovery. The old scanner failed the expired-invoice regression before the fixed scanner passed it.
- Independent source and deployment review found no remaining important issues. The drain supervisor deliberately has no deadline that could kill the process holding the scheduler fence.

## Production data

Thirteen stale invoices were closed: IDs 8, 11, 13, 15, 18, 20, 21, 22, 23, 24, 27, 30, 32. Their associated top-ups are failed and provider notifications are disabled. Previously closed invoices remain closed. No balance grant was made.

The verified historical set contains 32 YuAPI invoices: 15 successful invoices with one credit each and 17 failed invoices with no credit. Provider notifications are disabled for every failed invoice with a provider ID. The admin history and three available affected-user order endpoints agree, the authenticated provider query works, and the webhook rejects an invalid signature on its configured public hostname. There are no expired unfinished invoices.

Do not rerun `tmp/tokenpay-close-stale-20261102.py` or grant these users more money. Its original records, encrypted SQLite backup and audit verification are under `/opt/tokenpay/backups/terminal-failure-20261102/`.

## Live release and draining

The release is live for new traffic with version `3001442de-tokenpay-terminal-20261102` and TokenPay image `tokenpay-yuapi:terminal-failure-20261102-ca3c992`. The Go image is `yuapi:tokenpay-terminal-20261102-3001442de`. Existing frontend assets, payment configuration and unrelated containers are preserved.

At handoff, the live upstream is `yuapi-tokenpay-terminal-candidate-3001442de`, a slave with task execution disabled. The previous `yuapi-production-daily-recharge-de1063cca` remains alive for one long-running stream and continues existing background tasks. Payment behavior already uses the fixed binary and provider; the remaining work is instance retirement and scheduler handoff.

A detached, single-worker-locked server process completes this automatically after the stream ends: wait for all old inbound connections to close plus the configured 330-second usage-drain grace, acquire the scheduler fence, stop the old master, start `yuapi-production-tokenpay-terminal-3001442de` as master, switch only the two YuAPI proxy upstreams, drain the candidate, and verify history, privacy, groups, recharge totals, versions and unrelated containers. It never sends a payment callback, creates a payment order or grants balance.

- Release and scripts: `/opt/newapi/releases/tokenpay-terminal-20261102-3001442de/`.
- Private snapshots and database dump: `/opt/newapi/backups/20261102-tokenpay-terminal-3001442de/`.
- Worker state: `finish-worker.json`, `finish.log`, `deployment-error`, and `deployment-complete` in that backup directory.
- Verified live payment behavior: `tokenpay.live-verification.json`; full cutover result, when completed: `result.json`.
- TokenPay rollback container: `tokenpay-yuapi-rollback-d907ef0-20261102`. Preserve current financial data during any rollback.

Do not start a second master while the old master is still running. If the completion marker is absent, inspect the worker log and drain log before taking action. Do not terminate the process holding the scheduler fence during a submitted stop. Historical failed invoices must never be reopened or have notification counts reset. A callback timeout can follow a committed credit, so manual funding always requires checking the YuAPI ledger first.
