# Prompt routing and customer preference limits — production cutover

The user authorized switching after the other UI themes, including light and dark modes, were checked. Production switched at Beijing 2026-10-20 10:42:31 (UTC 02:42:31).

## Release and behavior

- Source: `03e82ba96`, following `10285d6d9`, based on production `de8eb09cc` / `4d97d422d`.
- Runtime: `03e82ba96-prompt-routing-20261020`.
- Container: `yuapi-production-prompt-routing-03e82ba96`, private port `127.0.0.1:13108`.
- Image: `yuapi:production-prompt-routing-20261020-03e82ba96`.
- Image ID: `sha256:2f9b5d90626744c432227e1200c0980f31fcb1aee95fbec9890f9af79f49694f`.
- Binary SHA-256: `ff75241bd9dedf4658f07c393308067a9bd361dceb16e5256a9108da1491bb3a`.
- Final release archive SHA-256: `31b81d314528ff73639906c808921f831aefc9d45fe7e30a926e4ff4c2ffc093`.
- Frontend entry: `/static/js/index.5dac1ca345.js`, SHA-256 `0765bef081426cc7df8ef4909ab0dd3a11616e26003431af8d9c1a894e2e3e93`.

The new administrator page is `/system-settings/models/prompt-routing`. The global switch is **off**, saved rules are **empty**, and no production rule was enabled or created during deployment. The owner configures and enables it explicitly. The feature changes preferred channel selection only; request bodies, model names, prices and billing modes remain unchanged. See [feature instructions](../../prompt-routing.md) for identity fallback, per-rule limits, retry counting and normal-routing behavior after exhaustion.

## UI and implementation checks

- Tested the new settings page, saved-rule card, rule editor, global switch and request-cap field across all ten registered color presets, in both light and dark modes: Default, Anthropic, Simple Large-font, Underground, Rose Garden, Lake View, Sunset Glow, Forest Whisper, Ocean Breeze and Lavender Dream.
- Each preset/mode also passed mobile dialog scrolling and viewport checks. The N field and bottom action were reachable, with no document horizontal overflow. Sampled editor/input text had sufficient contrast on opaque backgrounds. Screenshots and a contact sheet were visually inspected; no page exceptions occurred.
- This matrix concerns the currently deployed Default frontend's ten presets. The separate legacy Classic bundle was preserved byte for byte; no Classic feature port is claimed.
- Before release, all 40 Go packages with tests passed (`go test -p 2 ./... -json`, zero failures), as did frontend typecheck, affected-file lint/format, 31 schema/draft/identity tests and production build. No application-source changes followed those checks.
- The production Linux binary was built with `-p 2`. All 288 old Default assets were retained; 445 Default/Classic files are embedded in the release. Existing open clients can still load their previous hashed chunks.
- Real Chromium checks passed against the private candidate and public production HTTPS: desktop/mobile, light/dark, actual entry hashes, homepage/sign-in, automatic reduced effects with GPU disabled, persisted smooth preference, zero WebGL canvases/visible backdrop filters in smooth mode and no uncaught page errors. Screenshots were inspected.

Local evidence: `D:/newapi-710-yuapi/tmp/prompt-routing-20261020/` (feature tests and theme matrix) and `D:/newapi-710-yuapi/tmp/prompt-routing-cutover-20261020/` (release and production UI checks).

## Database, proxy and production checks

The candidate stayed in slave mode with scheduled jobs disabled. A release-only migration helper called GORM `AutoMigrate` solely for `PromptRoutingUsage`, without starting recurring jobs or migrating existing tables. Production MySQL verification confirmed the five columns and unique `(owner_user_id, rule_id, subject_hash)` scope. The final master also started successfully; no fatal/schema startup errors appeared. Read-only owner API verification confirmed the switch off, no rules, an empty usage table and 212 channel options containing only the five intended nonsensitive fields. Anonymous settings APIs were protected. No paid generation or live routing-rule probe was submitted.

`api.yuaiapi.com`, `yuaiapi.com` and `vip.yuaiapi.com` returned the new version. The final instance was healthy with zero restarts and its task runner started. Existing monitor options, group capabilities, plan filters and review fields passed read-only checks. All 35 non-target containers retained their IDs, start times, restart counts and states; pricing/frontend options and monitor-plan snapshots matched.

The existing Caddyfile's newly adapted JSON differed from the live configuration in unrelated route wrapping and generated group labels. The deployment therefore preserved **the live JSON configuration** and replaced only the two verified YuAPI upstreams. A complete recursive comparison confirmed all other routes and client-IP policies remained identical. `/opt/edge/Caddyfile` was updated only for those same two target names. Caddy was reloaded without restarting its container. No Sub2API, TokenPay, database, local Docker or unrelated project services were started/restarted.

The final uploaded archive includes the corrected JSON-preserving hot-switch/rollback scripts. The initial installer stopped at its proxy comparison before any traffic change; its diagnostic output is not a production failure or a reason to rerun the installer.

## Backup, drain and rollback

- Release: `/opt/newapi/releases/prompt-routing-20261020-03e82ba96/`.
- Private backup: `/opt/newapi/backups/20261020-prompt-routing-03e82ba96/`.
- Live reload copy: `/opt/edge/caddy_config/prompt-routing-active-20261020.json`.
- Previous container/image: `yuapi-production-gpt-stream-retry-4d97d422d` / `yuapi:production-gpt-stream-retry-20261019-4d97d422d`.
- Rollback: from the release directory run `bash hot-switch.sh rollback`.

The candidate drained and stopped. At the 10:45 initial verification the old production instance had five remaining accepted connections. `finish-drain.sh` runs independently and stops replaced instances only after three zero-connection observations plus a final locked check; it does not forcefully terminate streams at a fixed deadline. Check `drain-background.log` and `drain-finished` in the backup directory for completion. Old containers/images remain available for rollback.

Rollback cancels retirement under the shared stop lock, ensures the old application is healthy, restores the original live JSON and Caddyfile, verifies public versions and drains the new instances. It does not restore database snapshots or reverse user activity; the additive usage table can remain for compatibility.
