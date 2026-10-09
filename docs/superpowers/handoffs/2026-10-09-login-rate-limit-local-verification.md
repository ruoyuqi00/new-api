# Login 429 correction — local verification

Date: 2026-10-09, Asia/Shanghai. User approved implementation and explicitly requested no production hot switch yet.

## Observed cause

Production `yuapi-production-brand-performance-70bcab081` recorded `/api/user/login` HTTP 429 at 18:18:18 and 18:20:25. Both recorded client IPs were Cloudflare edge addresses, verified against the official Cloudflare IP list. Requests to `/api/token/batch/keys` from the same edges were repeatedly limited beforehand.

Caddy had no server-level trusted proxy configuration and overwrote upstream X-Forwarded-For/X-Real-IP with its TCP peer, the Cloudflare edge. The application's default critical limiter also shared one IP bucket across login, session refresh, registration and key reads, with 20 requests per 1,200 seconds. Other visitors and unrelated operations could therefore exhaust a user's login allowance. No production request body, password or API key was copied for this diagnosis.

## Local change

- Critical operations use separate method + registered route-template + IP buckets. Parameters and query strings cannot create new budgets. Credential submission retains the existing critical limit.
- Session refresh/logout use a separate IP budget: `SESSION_RATE_LIMIT=120`, `SESSION_RATE_LIMIT_DURATION=60` by default.
- Authenticated token-key reads share a per-user budget across single and batch key endpoints: `TOKEN_KEY_RATE_LIMIT=60`, `TOKEN_KEY_RATE_LIMIT_DURATION=60` by default. Changing IP does not reset it; another user sharing the same IP retains their own budget.
- New budget values are clamped to at least one. Existing `CRITICAL_RATE_LIMIT_ENABLE` still controls these limits. Global API/web limits remain unchanged.
- Limited responses include `code=RATE_LIMITED`, remaining `retry_after`, and `Retry-After`. Frontend copy explains the remaining seconds/minutes in all six languages. Account-specific session issuance errors retain their existing guidance.

## Prepared proxy correction

`scripts/production/prepare_yuapi_client_ip.py` prepares new JSON and Caddyfile outputs; it does not apply or reload anything. It requires the exact two YuAPI proxy routes and known YuAPI host set. Missing, duplicate, mixed-project and wrong-site targets fail closed. Outputs must be new paths separate from input snapshots.

Only those two proxy handlers are wrapped. Their default IP remains the TCP peer. CF-Connecting-IP is used only if that peer belongs to the official Cloudflare IPv4/IPv6 ranges and the header is one valid IPv4/IPv6 address. Direct requests cannot spoof identity by setting CF-Connecting-IP, X-Forwarded-For or X-Real-IP. Invalid/missing/multiple-IP values fall back to the peer. Shared Caddy server trust settings and other projects' routes are untouched.

The embedded Cloudflare CIDR list is the official API snapshot from 2026-10-09 (`https://api.cloudflare.com/client/v4/ips`); refresh and revalidate it if Cloudflare changes its published networks.

Reviewed local artifacts: `D:/newapi-710-yuapi/tmp/login-rate-limit-20261009/caddy-reviewed.json`, `Caddyfile.reviewed`, and `caddy-reviewed-adapted.json`. `verify-proxy-preparation.mjs` confirmed the live JSON differs only at the two YuAPI proxies, generated persistent Caddyfile and JSON use equivalent policies, and other site routes remain unchanged.

For a later approved release, take fresh live JSON and persistent Caddyfile snapshots; regenerate candidates with the then-current YuAPI upstream. Validate the full configuration in the deployed Caddy 2.11.4 environment, compare normalized policies and all protected routes, retain a rollback copy, and persist the reviewed Caddyfile alongside the runtime reload. Apply the app and proxy corrections together. Do not just disable rate limits or globally trust arbitrary CF headers. No Redis flush, session deletion, database restore or balance correction is needed.

## Verification

- The original cross-endpoint interference was reproduced by failing Redis/memory regression tests; those tests passed after the change.
- `go test -p 2 ./common ./middleware ./router ./controller ./service` passed. Coverage includes route-template isolation, retained credential caps, real router refresh/login separation, authenticated per-user key reads and changing-IP resistance.
- Real Caddy 2.11.4 integration tests passed shared-edge/distinct-visitor IPv4/IPv6, IPv4-mapped IPv6, direct spoof rejection, malformed/missing header fallback, policy idempotence and rejection of unrelated/mixed-site targets. Run with `CADDY_BINARY` set: `python -m unittest discover -s scripts/production/tests -p test_yuapi_client_ip.py -v`.
- 30 frontend authentication/monitor tests passed; typecheck, changed-file oxlint/oxfmt, production frontend build and application build passed.
- Desktop/mobile browser tests passed rate-limited login displaying the wait, preserving inputs and successfully retrying. Existing monitor desktop/mobile regression remained passing. The real isolated monitor adapter/UI checks also passed with rate limiting enabled.

Local preview remains `http://127.0.0.1:13045/quality-monitor` (sign-in at `/sign-in`) using isolated SQLite, fixture upstream and cleared production DSNs/Redis. Only the identified local preview executable was restarted. No Docker services were started. Production proxy, containers, databases, Sub2API and payment service were not modified; this fix is not live yet.
