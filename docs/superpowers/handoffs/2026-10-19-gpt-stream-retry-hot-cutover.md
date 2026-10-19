# GPT Responses early stream retry — production cutover

The user approved hot switching after checking that the UI is correct. Cutover completed at Beijing 2026-10-19 19:48:34 (UTC 11:48:34).

## Release

- Application source: `4d97d422dbd9c1406ec8d6516c239c2cdb4d6d50`.
- Runtime version: `4d97d422d-gpt-stream-retry-20261019`.
- Final container: `yuapi-production-gpt-stream-retry-4d97d422d`, private port `127.0.0.1:13104`.
- Image: `yuapi:production-gpt-stream-retry-20261019-4d97d422d`.
- Image ID: `sha256:e1eee215b00edb342ad98c2387d4aac6b3efe7cc1d10616b871d771f48e32223`.
- Binary SHA-256: `03966de5ffe2e729a05b400fc5f7f92fe790e283998eb988529f28e8ab310b42`.
- Release archive SHA-256: `0954c5e67b2838e5d517d5e9fd89a493513acb7d6a1016f668ad683fee548e77`.
- Retained frontend entry: `/static/js/index.d51e3d4925.js`, SHA-256 `6eb7800f84644a6cec9374476d73e6063ee55f0d593065bd929fbed9c072bf64`.

Behavior and full backend regression evidence are recorded in [the implementation handoff](2026-10-19-gpt-stream-retry.md). This release only changes backend relay behavior. It does not modify prices, channel/group configuration, user balances, historical logs or frontend code.

## Checks

- All 427 embedded Default/Classic frontend files matched the previous production release archive byte for byte; frontend Git diff against `a9de057a7` was empty.
- Linux binary built from the clean committed worktree. Uploaded archive, source archive and binary hashes were verified before image creation. The image reuses the previous local YuAPI image without pulling dependencies.
- Candidate `yuapi-gpt-stream-retry-candidate-4d97d422d` used private port 13102, slave mode, and disabled task execution. Health, routes, authentication boundaries, read-only monitoring APIs and resource hashes passed before switching.
- Real Chromium checks passed against both the candidate and production HTTPS: desktop/mobile, dark/light, accepted resource hashes, homepage/sign-in, automatic reduced effects with GPU disabled, persisted smooth preference, no WebGL/visible backdrop blur in smooth mode, and zero uncaught page errors. Screenshots were visually inspected.
- Final instance was healthy before direct old-to-final routing. `yuaiapi.com`, `api.yuaiapi.com` and `vip.yuaiapi.com` return the new version. Final instance is healthy with zero restarts, task runner started, and no fatal/schema startup errors.
- Caddy runtime configuration comparison allowed only the two YuAPI upstream changes. Other routes and client-IP policy matched. All 33 non-target container IDs/start times/restarts/states, pricing snapshots and monitor-plan snapshots matched.
- No local Docker services were started. No Sub2API, TokenPay, database or unrelated project services were started/restarted. No production test user/key or paid model-generation probe was created.

## Initial live observation

The bounded log window beginning at cutover recorded 1,674 settled requests and 135 requests encountering eligible early stream failures. Of those failures, 28 recovered and settled successfully, with no repeated settlement in those recovered request IDs; 103 had a final error and 4 were still pending. No fatal errors appeared. These are runtime observations, not a complete billing audit or a long-term success-rate measurement.

Of the final errors, 99 reached routing with no other available fallback channel (97 after one failed upstream attempt, 2 after two); these occurred mainly in `超级福利GPT组` and `福利gpt-bt车`. Three had another upstream/transport error and one ended with the early-stream failure after recovery was exhausted or disabled. Automatic recovery cannot select a channel that is not configured/available. No fallback channels or group policies were changed during deployment.

## Drain, backup and rollback

- Release: `/opt/newapi/releases/gpt-stream-retry-20261019-4d97d422d/`.
- Private backup: `/opt/newapi/backups/20261019-gpt-stream-retry-4d97d422d/`.
- Evidence: `D:/newapi-710-yuapi/tmp/gpt-stream-retry-cutover-20261019/`.
- Caddy file: `/opt/edge/Caddyfile`; reload copy: `/opt/edge/caddy_config/gpt-stream-retry-active-20261019.Caddyfile`.
- Rollback: run `bash hot-switch.sh rollback` from the release directory.

The previous container `yuapi-production-gemini-estimate-a9de057a7` and image remain available for rollback. The candidate drained and stopped. At the final initial inspection the previous production instance still had 13 accepted connections. `finish-drain.sh` continues in the background and stops each replaced instance only after three consecutive zero-connection checks and a final locked check; there is no fixed-time forced shutdown. Check `drain-background.log` and `drain-finished` in the backup directory for final retirement status.

Rollback cancels the drain helper, takes the same stop lock, restores/starts the old application, validates and restores only its original proxy configuration, then safely drains the new instances. It does not restore database snapshots or undo current user activity.
