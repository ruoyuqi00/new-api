# GPT 502/503 bounded channel retries

## Approved behavior

On 2026-10-20 the user requested three retries on the original GPT channel,
followed by one attempt on another channel, before returning an error.
This implementation is commit `c4f80d291`, based on `56e9a61c1`. With the user's
approval, production traffic switched at Beijing 2026-10-20 19:19; retirement and
final verification completed at 19:41:22. See the
[production cutover record](2026-10-20-gpt-gateway-retry-hot-cutover.md).

- For eligible GPT text requests, the initial 502/503 activates this policy:
  original attempt + up to three original-channel retries + one fallback.
- Original-channel retries wait 250 ms, 500 ms, and 1 s. Cancellation interrupts
  these waits. A successful attempt ends the loop immediately.
- If no fallback exists, the original channel still gets its three retries.
  Disabled, unavailable-account, or full channels can be skipped before dispatch.
- A legacy retry caused by another status does not turn a later fallback into
  a new original channel. Other models/errors retain the existing retry policy.
- Existing status-code configuration, retry disablement, explicit channel pins,
  affinity skip settings, and safety checks remain effective.

## Safety and accounting

Scope: `gpt-*` text requests on `/v1/responses`, `/v1/chat/completions`, and
`/v1/completions`, including Chat to Responses compatibility conversion.
The final outbound JSON is checked after passthrough/overrides/conversion.
Audio/image generation, non-text output modalities, built-in tools/search,
Responses continuation/conversation/background requests, and uninspected
disk-backed passthrough bodies are excluded from the additional retry policy.
Function-tool definitions may participate before any output is published.

Already published responses, accepted streams, ambiguous upstream submissions,
and canceled clients cannot be transparently replayed. The existing unpublished
Responses stream gate may discard an eligible empty failed attempt and return
the synthetic 502 `upstream_stream_retry`; this shares the five-attempt budget.

Each attempt releases and reacquires concurrency/provider leases. Repeating the
original channel does not clear its shared cooldown or enable disabled channels.
Fallback selection follows existing prompt rules, group routing, and priorities.
Prices, groups, and affinity configuration are not changed.

Attempts share the existing billing reservation. A successful logical request
settles once; fully failed unpublished requests refund the reservation. Accepted
or ambiguous submissions retain the existing accounting/recovery behavior.
This does not guarantee that upstream providers charge nothing for failed work.
Retries can add latency and upstream cost, and cannot repair a persistent outage.

## Verification

Passed:

```text
go test -p 2 ./controller ./service ./relay ./relay/common ./relay/channel/openai -count=1 -timeout 180s
go build -p 2 -o <local-artifact>/yuapi-gateway-retry.exe .
go vet -p 2 -unreachable=false ./controller ./service ./relay ./relay/common ./relay/channel/openai
git diff --check
```

Coverage includes origin recovery, exactly one fallback, exhaustion, a single
available channel, unpublished stream failure, non-stream Chat/Responses,
Chat to Responses conversion, memory-cache selection, shared cooldown,
disabled origins, cancellation, safety boundaries, per-attempt concurrency
ownership/release, single settlement/refund, and prompt-rule allowance reuse.
Timing regressions continue to verify that displayed latency belongs to the
successful attempt. Fixtures use only local HTTP servers and SQLite databases.

Default `go vet` reports pre-existing unreachable code at
`controller/yucore_media.go:691`, also present in the base revision. This file is
unchanged. The same affected-package vet check with `-unreachable=false` passed.

Evidence: `D:/newapi-710-yuapi/tmp/gpt-502-503-retry-20261020/final-regression.log`.
Independent review found two eligibility gaps (audio and Chat conversion); both
were reproduced with failing tests and fixed. Final review found no further
actionable issues. No production calls, containers, or configuration changed.
