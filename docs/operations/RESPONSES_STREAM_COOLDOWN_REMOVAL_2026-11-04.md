# Responses stream cooldown removal — 2026-11-04

The user requested removal of the recently introduced 500 ms cooldown after reporting increased HTTP 503 responses. This release supersedes the stream-cooldown behavior documented in `docs/superpowers/handoffs/2026-11-03-gpt-stream-failure-health.md`.

## Change

Source commit: `07271299b41b8d7380f4da198f5fac05ce7cd445`, based on the production compatibility release and its documentation-only successor `4abd3af610b23660715e65a6520fa0e2359e1293`.

Diagnosed GPT Responses stream failures no longer create or extend channel/provider-account cooldowns. The handler still returns its handled marker so these failures cannot fall through to the ordinary HTTP-error cooldown. Diagnostics, public error redaction, published-stream replay protection, stateless affinity release and provider-stateful affinity preservation remain intact. Ordinary HTTP errors retain their existing configured policies. Unpublished retry cleanup still clears diagnostics before the existing account failure handler runs, preserving account rotation.

No frontend source, database schema, billing, payment or provider configuration changes are included. All 524 frontend files, including both themes and retained immutable assets, match the preceding production release byte for byte.

## Verification

The revised miniredis regression failed against the preceding implementation: stream failures created cooldown keys and extended a nearly expired ordinary deadline from 200 ms to 500 ms. It passes after removal. Real streamed Relay tests verify immediate route availability, no published replay and preserved affinity semantics, including converted Chat streams with usage drain enabled/disabled. A real pooled startup-failure case confirms rotation from a failed account to a healthy account.

Passed:

```text
go test ./controller ./service ./model ./middleware ./relay/... -count=1
go test ./controller -run 'TestResponsesStreamFailureDoesNotCreateOrExtendCooldown|TestRelayPublishedStreamFailureAffectsNextRequestWithoutReplay' -count=1
go test ./controller -run '^TestRelayGPTGatewayRotatesChannelsBeforeRepeatingOrigin/pool_stream_failure_tries_another_account$' -count=1
git diff --check
```

Linux amd64 build passed with Go 1.26.4, `CGO_ENABLED=0`, `GOEXPERIMENT=greenteagc` and `-trimpath`. Executable SHA256: `ef2d99a259d5018f4a5418fdd4814ea7d451b08f27184b39e42e66f467757910`. Independent source and deployment review approved the final code/scripts. Both generated retirement paths enforce continuous zero inbound connections and at least 330 seconds of grace; the scheduler fence remains held until process exit.

## Live observation and rollout

The pre-switch ten-minute read-only observation recorded 11 half-second channel cooldown triggers, 14 cooldown-selection messages and 157 Responses HTTP 503 completions. These observations establish coexistence, not attribution of every 503 to this cooldown.

Release version: `07271299b-remove-stream-cooldown-20261104`.

- Previous master: `yuapi-production-channel-compat-33f5968c3`.
- Temporary slave: `yuapi-remove-stream-cooldown-candidate-07271299b`, loopback 13205.
- New master: `yuapi-production-remove-stream-cooldown-07271299b`, loopback 13206.
- Image: `yuapi:remove-stream-cooldown-20261104-07271299b`, based on the actual previous image.
- Release: `/opt/newapi/releases/remove-stream-cooldown-20261104-07271299b/`.
- Private evidence: `/opt/newapi/backups/20261104-remove-stream-cooldown-07271299b/`.

Candidate checks passed for health, executable/static-resource hashes, HTML entry references, authenticated privacy filtering and group metadata. Exactly two existing YuAPI proxy upstreams were changed. New traffic began using the temporary slave at 00:49 China time. A single completion worker waited for existing requests and settlement grace before both fenced retirements.

Final verification passed at 01:14 China time on November 4. All three public domains (`yuaiapi.com`, `api.yuaiapi.com`, `vip.yuaiapi.com`) report the new version. The new master is healthy with zero restarts and its task runner enabled. The preceding master exited at 01:02:38; the new master started at 01:02:39, so they did not overlap. The temporary slave exited at 01:14:08. Both retirement records confirm zero active tasks, owned scheduler leases and inbound connections while the scheduler fence was held through process exit.

The completion marker is present and the error marker is absent. Final executable/static-resource, privacy, group and proxy checks passed; 36 unrelated containers remained unchanged. All 524 frontend files retain the prior hashes. Verification sent no paid inference probes or balance updates. Local evidence is under `tmp/remove-stream-cooldown-20261104/`, including `production-before.json`, `production-final.json`, `production-after-final.json` and the release manifest/scripts.

Post-switch observations show no half-second cooldown writes on the new version. Other route-unavailable and upstream/adapter errors still produce some 503 responses; this release does not establish that all 503 causes are resolved.
