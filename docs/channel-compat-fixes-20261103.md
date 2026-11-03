# Existing channel compatibility repairs — 2026-11-03

The implementation is based on production commit `4df49670e` and its documentation-only successor `07373e134`. The upstream audit is reference material; these changes retain the project's existing adapters, request flow and configuration system.

## Scope

1. Gemini-to-Chat history retains explicit function-call IDs and allocates deterministic, nonconflicting IDs for older histories. Results match pending calls by explicit ID, function name, then original order. Same-name parallel calls retain their order when no ID is available.
2. Gemini conversion preserves explicitly supplied zero parameters and copies up to four stop sequences without indexing past a short list or sharing its storage.
3. Existing Chat, Responses and Claude conversions retain optional function `strict`, including explicit `false`, and schema property order. Gemini retains its existing schema cleanup and omits unsupported function `strict`. Programmatically constructed map schemas remain supported. Chat token estimation retains the existing representation for accounting compatibility.
4. Claude maximum-token maps and Gemini safety maps are validated before persistence or runtime mutation through the existing configuration gates. Explicit Claude zero, empty Gemini thresholds and empty maps remain supported. Invalid legacy values cannot replace valid runtime configuration on database reload. The existing default frontend cards also validate these fields on blur and before saving, with field messages and help text in all six languages. The frontend rejects integers JavaScript cannot represent exactly.
5. Reasoning metadata follows the final request after parameter overrides. Disabled thinking, deleted fields and invalid field types clear stale metadata. Changed budgets without an existing local effort mapping clear the old tier; unrelated overrides preserve converter metadata. Final Claude thinking type follows the project's existing observation rules.

## Preserved behavior

There is no relaykit migration, provider expansion or database schema migration. Account pools, Grok OAuth, media sizing/pricing, stateful Responses routing, the 500 ms stream-failure cooldown, privacy filtering and payment behavior retain the production baseline. Model-update ignore semantics and search/tool billing changes remain outside this repair.

Before the UI follow-up, both frontend themes were copied from the preceding production worktree and verified by SHA256: 354 default assets and 169 classic assets. All 1,712 tracked frontend/workspace source files matched the previous production build workspace before editing. The default frontend is rebuilt for the approved validation changes; all 522 previous static assets other than the replaced default index retain their hashes. The 169 classic assets remain identical. Retaining prior immutable chunks protects already-open browser tabs during hot cutover.

## Validation

Focused deterministic regressions establish the original failures before their repairs. Integrated regression passed:

```text
go test -p 2 ./controller ./model ./service/... ./dto ./setting/model_setting ./relay/...
```

A Linux amd64 build also passed using Go 1.26.4 with `CGO_ENABLED=0` and `GOEXPERIMENT=greenteagc`. No paid upstream probes were performed for these request-conversion and configuration contracts. Runtime deployment status is recorded separately in the release manifest and backup result.

After the final mixed-alias metadata adjustment, `go test -p 2 ./relay/common ./relay ./service -count=1` and the Linux build were repeated successfully. Independent final review found no remaining substantive issues in the approved scope; `git diff --check` passed.

The frontend follow-up passed 46 deterministic validator regressions, typecheck, targeted lint/format checks, six-locale verification and the production build. Four browser interaction cases cover both cards on English desktop and Chinese mobile: invalid saves send no request, valid zero/empty values retain their exact normalized payload, and pages have no uncaught errors or viewport overflow. All browser API responses are local fixtures. Independent review covered the UI change and hot-release scripts. Private candidate checks verify status, executable and static asset hashes, rendered entry references, authenticated privacy filtering and group metadata before changing exactly two existing YuAPI proxy upstreams. Old connections and pending stream usage drain before retirement; the scheduler fence is held through observed process exit, and the new master starts afterward.

## Production delivery

Hot cutover completed and was independently checked at 20:48 China time on 2026-11-03. `yuaiapi.com`, `api.yuaiapi.com` and `vip.yuaiapi.com` all report `33f5968c3-channel-compat-20261103`, built from source commit `33f5968c336b8866671ade2eb6602af45d9c7110`. The new master is healthy with zero restarts. The old master and temporary slave both exited after their connections and stream usage drained. The old master's existing quality-monitor task was allowed to complete before retirement. No two masters ran concurrently during the transition.

The release verifier confirmed 34 unrelated containers unchanged, preserved classic assets and previous immutable default assets, and passed the final public privacy/group checks. Release verification sent no paid inference probes or balance updates. The deployment-complete marker is present and deployment-error is absent. Backup and rollback evidence: `/opt/newapi/backups/20261103-channel-compat-33f5968c3/`; release files: `/opt/newapi/releases/channel-compat-20261103-33f5968c3/`. Runtime executable SHA256: `d06684e9a2f7e3170257aec7ddd55a6964595a14822304d64938ee0d1c917c8c`.
