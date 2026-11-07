# Unconfirmed text submissions

## Incident and scope

On November 7–8, 2026 (Asia/Shanghai), most `upstream submission status unknown` consumption records came from native non-streaming Gemini `generateContent` calls. A six-hour sample contained 17,302 such records; channel 2486 accounted for 15,968. Runtime evidence showed requests canceled while waiting for response headers, usually around 124–125 seconds. This is consistent with a caller or proxy waiting limit; the evidence does not identify which component initiated cancellation.

The gateway previously settled these ambiguous submissions using estimated tokens, including assumed cache input and a placeholder output token. The gateway did not know whether the upstream had accepted or completed the request.

## Changed behavior

- GPT, Claude, and native Gemini text submissions without a confirmed upstream response settle at zero and release their reservation. They create no consumption record, including with fixed per-call expressions. Runtime failure diagnostics remain available.
- Ambiguous submissions remain ineligible for automatic replay. Refunding a reservation does not establish whether the upstream processed the request.
- The error path returns an error instead of a synthetic estimated terminal response. Already accepted text responses retain their existing settlement rules and trustworthy usage is billed normally.
- `GEMINI_NON_STREAM_RESPONSE_HEADER_TIMEOUT` defaults to 90 seconds and bounds native non-streaming Gemini text response-header waiting. Values at or below zero disable this additional limit. It does not impose a body-reading deadline. Existing streaming limits remain separate. Image/audio generation is excluded using the existing native text classification.

No schema changes, frontend changes, shared cooldown, or retrospective refunds are part of this fix.

## Verification

Controller regression tests use real local HTTP servers and SQLite billing fixtures to check single submission, full wallet/token reservation release, absence of fabricated usage and consumption, safe error messages, and HTTP 504 on the new timeout. A successful Gemini fixture checks exact authoritative token counts and quota. Service tests cover GPT, Claude, native Gemini, fixed per-call pricing, and failed settlement. Transport tests cover the timeout, its disable switch, and media exclusions.

Release artifacts retain the existing production frontend bytes. Deployment uses a slave candidate, verified proxy switch, existing-connection drain and settlement grace, scheduler-fenced stop of the old master, and then creation of the new master. Final release evidence is recorded separately after rollout completes.
