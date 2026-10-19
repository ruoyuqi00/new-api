# GPT Responses early stream retry

User approved targeted automatic retries for GPT stream failures on 2026-10-19. Implementation is commit `4d97d422d` in `codex/gpt-stream-retry-20261019`, based on production commit `a9de057a7`. After the user's hot-switch approval and UI verification, this change entered production at Beijing 2026-10-19 19:48:34. See [production cutover evidence](2026-10-19-gpt-stream-retry-hot-cutover.md).

## Observed failure

The gateway synthesized `response.incomplete` with `incomplete_details.reason=max_output_tokens` whenever authoritative terminal usage was missing. This included actual upstream `server_error`, EOF, and even a genuine `response.completed` with empty usage. The adapter returned no relay error, so these cases bypassed the controller's retry loop. Today’s read-only audit and two tiny upstream probes are saved separately in `/opt/newapi/backups/gpt-max-output-audit-20261019`.

## Behavior

- Apply to GPT `/v1/responses` streams regardless of group multiplier or group name.
- Withhold startup events and provider turn-state headers until useful output is ready. Buffer at most 64 startup events and 256 KiB; exceeding the bound publishes the buffered events and disables replay for that attempt.
- The first configured post-header keepalive publishes the current attempt's startup metadata and turn-state headers before committing HTTP headers, then resumes normal comments. This also closes that attempt's transparent-retry window. If a pre-header keepalive already committed the HTTP response, keep the existing stream behavior and disable transparent replay for that attempt.
- Publish a terminal stop under the scanner's write lock and recheck stop/cancellation under that lock before a keepalive. A simultaneously ready ping cannot publish the discarded attempt's IDs after failure is recognized. Extend the write deadline before publishing buffered startup events.
- For replayable requests, an EOF, idle timeout, read failure, or known retryable terminal failure before publication returns `upstream_stream_retry` to the existing controller loop. Permit at most two additional attempts after this recovery mode begins, including subsequent ordinary HTTP failures, subject to the global retry setting. Exclude the failed channel, including its provider account pool.
- Discard the fully stopped unpublished attempt’s response-chain, recovery, timing and upstream request-ID state. Keep the original billing reservation for the next attempt. Do not create a consumption charge for discarded attempts.
- Settle successful requests once. If all attempts fail without publication, release the original reservation through the existing refund path. Return JSON before a response has started, or an SSE error if keepalive comments already started the stream.
- Preserve genuine completed output/tool calls even when usage is missing; attach explicitly estimated cached-input usage and retain the existing estimated billing policy. Missing usage alone does not change success into failure.
- Preserve real upstream output-limit/content-filter reasons. Generic EOF and server errors no longer acquire a fabricated output-limit reason.
- Do not replay published text, reasoning, tool calls, or unknown event types. Do not replay canceled clients, response chains, provider conversations/background jobs, or provider built-in tools. Inspect effective JSON after parameter overrides. Raw passthrough on disk is conservatively excluded when its effective fields cannot be inspected without materializing the request.

Frontend, prices, group/channel configuration, database schema, Gemini native settlement and unrelated services are unchanged. Local implementation did not start Docker services; the authorized production cutover started only the two specified YuAPI candidate/final instances.

## Regression evidence

New tests exercise actual handlers and the controller against local HTTP upstream fixtures. They cover failure-to-success with exactly one consumption record, three distinct failed attempts with a restored user/token reservation (including mixed HTTP/stream failures), suppression of failed response IDs/turn-state headers, preservation of successful output and settlement without authoritative usage even if terminal writing fails, genuine error reasons, and prevention of tool replay and retries after client cancellation. A deterministic scanner test catches a keepalive publishing a failed attempt after its handler stops. Test setup uses explicit SQLite fixtures, distinct channel IDs to isolate global cooldown state, and billing settings. These tests made the original behavior fail before implementation.

Final validation on 2026-10-19 passed:

```text
go test -p 2 ./relay/helper ./controller ./relay/channel/openai -run 'TestStreamScannerHandlerDoesNotPublishKeepaliveAfterHandlerStop|TestRelayGPTStreamRetriesOtherChannelsWithSingleUserSettlement|TestGPTResponses' -count=1
go test -p 2 ./...
git diff --check
```

An earlier full run hit an intermittent pre-existing middleware rate-limit fixture failure (`sync: unlock of unlocked mutex`, while tests replace an active global limiter). The final full run passed without changes to that code. Race-detector execution is unavailable locally because Windows CGO is disabled and no C compiler is installed; the keepalive regression uses explicit synchronization rather than timing assertions.

For a later deployment, verify the final commit and the recorded check results. Reuse the existing production frontend and the project’s hot-switch procedure; retain an immediately previous rollback image and safely drain active streams. Do not start unrelated containers.
