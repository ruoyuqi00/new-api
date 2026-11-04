# Claude compatible usage and user 225 correction — 2026-11-04

The user authorized a fix preventing Claude requests from receiving GPT estimated-cache/output-placeholder billing, followed by a balance refund for user 225. The refund scope was explicitly narrowed to **November 4, 2026, Asia/Shanghai, user 225 only**. Earlier days and other users are excluded.

## Cause and repair

The old settlement classifier identified GPT text policy from client URL paths such as `/v1/chat/completions`, even when the final upstream adapter and usage semantics were Claude. OpenAI cache validation requires cache counters to be subsets of input; Anthropic reports cache separately from uncached input. Valid cache-heavy Claude usage could therefore be rejected and replaced by local estimated input, all treated as cached, plus a placeholder output of one.

Source commit: `b78ce4afe31bc4302b00af692e5a2f0b4419c826`, based on the production cooldown-removal release and documentation successor `f8a22bdb977a9febc551e01464d6c191f219a776`.

Claude classification now uses final upstream protocol and the existing model-family classifier, so aliases and provider-qualified model names work across Messages, Chat, Responses and compaction compatibility paths. Anthropic validation handles exclusive cache counters using a validation copy and preserves original provider counters for billing expressions. Confirmed output zero and one remain valid. Unconfirmed Claude usage uses the existing native Claude no-charge policy, without fabricated cached input or placeholder output. Shared compatibility normalization and terminal guards cover direct and converted OpenAI adapters. Natural success and failure terminals remain deliverable when usage is absent; unsuccessful streams cannot be replaced by a synthetic GPT success terminal. Existing GPT/Gemini estimation, stream draining, replay protection, pricing configuration, payments and channel compatibility remain unchanged.

No database migration or frontend modification is included. All 524 retained frontend files match the previous production assets exactly.

## Verification

Settlement regressions failed against the previous implementation and passed after repair. They cover actual expression billing with cache input exceeding ordinary input across three client APIs, native/compatible missing-usage refunds, alias/model recognition and bounded counter validation. Adapter regressions cover missing nonstream usage, natural Chat stop/[DONE], real Responses completed/failed/incomplete terminals, and trusted output zero/one. Baseline adapter overlay reproductions fail while repaired handlers pass.

Controller, service, model, relay/adapters and billing-expression suites passed. Two existing unrelated test fixture flakes appeared during broad runs: a retry timing first-event equality produced the existing `-1000` sentinel, and middleware rate-limit tests replaced a global mutex while its cleanup goroutine was active. Targeted timing and the isolated middleware suite passed on fresh verification; neither implementation/test was changed here. Final source/deployment review found no remaining blockers.

Linux amd64 build uses Go 1.26.4, `CGO_ENABLED=0`, `GOEXPERIMENT=greenteagc`, `-trimpath`, `GOWORK=off`, and process-local linked-worktree `GIT_DIR`/`GIT_WORK_TREE`. Go's VCS discovery ignores a linked worktree `.git` file and otherwise stamps the parent checkout. Package resolution was independently checked: all 89 local packages resolve inside the reviewed worktree. The final binary embeds the exact source revision with `vcs.modified=false`.

Executable SHA256: `222278edea56513fc0f4fb93beb25aa49e6fac437919fb727553ad5b0ab31acc`. Archive SHA256: `38c382205192f776a46157813e3e4413b1b086091ae6b65e1750677d08dac1ef`.

## Delivery and financial correction

Release version: `b78ce4afe-claude-usage-20261104`. Release files: `/opt/newapi/releases/claude-usage-20261104-b78ce4afe/`. Deployment evidence: `/opt/newapi/backups/20261104-claude-usage-b78ce4afe/`.

The previous master is `yuapi-production-remove-stream-cooldown-07271299b`; candidate `yuapi-claude-usage-candidate-b78ce4afe` uses loopback 13207; final master `yuapi-production-claude-usage-b78ce4afe` uses 13208. Candidate checks passed for health, executable/static hashes, HTML entry references, authenticated privacy and group metadata. Exactly two existing YuAPI proxy upstreams change. Both retirements require sustained zero inbound connections and at least 330 seconds, then zero owned background tasks/leases while the scheduler fence is held through process exit. The new master starts only after the previous one exits.

The preliminary read-only refund audit found 597 affected wallet charges totaling 23,395,053 internal quota, or **USD 46.790106** at the verified production unit of 500,000 per USD. Only positive consume charges for this user and local day, with Claude identity, estimated source, cache-assumed/estimate-settled markers and output one are eligible. Confirmed upstream output one is excluded. Referenced token/channel coverage has no missing rows.

The one-off refund script was independently reviewed. It freezes a private read-only manifest, requires successful transaction rollback verification before apply, locks/guards exact source charges, credits user balance while correcting associated usage/token/channel/dashboard accounting, marks original charges corrected and records one refund audit. Repeat execution is guarded to credit zero after the first application. It invalidates only user 225 and affected token caches using the application's Redis database. The original upstream usage cannot be reconstructed from the normalized logs, so eligible erroneous estimate charges are refunded in full rather than inventing a historical token-price difference.

Private financial evidence path: `/opt/newapi/backups/20261104-claude-usage-refund-user225/`; audit batch: `user225-claude-usage-refund-20261104`. Final rollout/refund results are appended after actual verification. No paid inference probes are used.

The finalized manifest includes **613** eligible charges totaling **24,785,589 quota / USD 49.571178**. This includes 16 additional same-day charges since the preliminary audit; earlier days and other users remain excluded. Manifest SHA256: `dd553b6a424d2120bbdad40e05c18db73018b1baad4f2e2d26bf500d2e0be628`.

The first rollback rehearsal exposed a legacy MySQL collation mismatch in the audit request-ID comparison. The transaction rolled back and a fresh query confirmed zero refund audit rows. The batch variable was explicitly assigned `utf8mb4_unicode_ci`, matching the existing log columns; subsequent rollback verification passed before apply. The committed refund increased the user's quota from 29,277,883 to 54,063,472 and reduced used quota from 121,976,393 to 97,190,804 inside the same guarded transaction. Targeted user/three token caches were invalidated. A repeated apply credited **zero** and detected all 613 records already refunded, preserving the original apply receipt. Final verification confirmed one refund audit, corrected consume quota zero and dashboard correction -24,785,589.

A post-switch read-only sample of this user's 54 Claude consume records found no remaining positive estimated-placeholder charge. Recent cache-heavy requests retain authoritative `anthropic` usage, including cache counters exceeding ordinary input. No synthetic inference request was sent.

Final independent verification passed at **20:47 China time on November 4**. All three public domains report `b78ce4afe-claude-usage-20261104`; the new master is healthy with zero restarts and its task runner enabled. The old master exited at 20:22:02 and the new one started at 20:22:03, without overlap. The temporary slave exited at 20:47:04. Both retirement records confirm zero inbound connections, active tasks and owned leases while the scheduler fence remained held through process exit. Deployment-complete is present and deployment-error absent. All 38 unrelated containers remain unchanged, as do the retained frontend assets. Final refund verification again confirmed 613 corrected charges, USD 49.571178 returned, one refund audit and the exact matching dashboard correction. Release probes made no balance changes; the separately authorized user-225 correction is documented above.
