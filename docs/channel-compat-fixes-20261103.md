# Existing channel compatibility repairs — 2026-11-03

The implementation is based on production commit `4df49670e` and its documentation-only successor `07373e134`. The upstream audit is reference material; these changes retain the project's existing adapters, request flow and configuration system.

## Scope

1. Gemini-to-Chat history retains explicit function-call IDs and allocates deterministic, nonconflicting IDs for older histories. Results match pending calls by explicit ID, function name, then original order. Same-name parallel calls retain their order when no ID is available.
2. Gemini conversion preserves explicitly supplied zero parameters and copies up to four stop sequences without indexing past a short list or sharing its storage.
3. Existing Chat, Responses and Claude conversions retain optional function `strict`, including explicit `false`, and schema property order. Gemini retains its existing schema cleanup and omits unsupported function `strict`. Programmatically constructed map schemas remain supported. Chat token estimation retains the existing representation for accounting compatibility.
4. Claude maximum-token maps and Gemini safety maps are validated before persistence or runtime mutation through the existing configuration gates. Explicit Claude zero, empty Gemini thresholds and empty maps remain supported. Invalid legacy values cannot replace valid runtime configuration on database reload.
5. Reasoning metadata follows the final request after parameter overrides. Disabled thinking, deleted fields and invalid field types clear stale metadata. Changed budgets without an existing local effort mapping clear the old tier; unrelated overrides preserve converter metadata. Final Claude thinking type follows the project's existing observation rules.

## Preserved behavior

There is no relaykit migration, provider expansion, frontend rebuild or database schema migration. Account pools, Grok OAuth, media sizing/pricing, stateful Responses routing, the 500 ms stream-failure cooldown, privacy filtering and payment behavior retain the production baseline. Model-update ignore semantics and search/tool billing changes remain outside this repair.

Both frontend themes are copied from the preceding production worktree and verified by SHA256: 354 default assets and 169 classic assets.

## Validation

Focused deterministic regressions establish the original failures before their repairs. Integrated regression passed:

```text
go test -p 2 ./controller ./model ./service/... ./dto ./setting/model_setting ./relay/...
```

A Linux amd64 build also passed using Go 1.26.4 with `CGO_ENABLED=0` and `GOEXPERIMENT=greenteagc`, retaining both frontend themes. No paid upstream probes were performed for these request-conversion and configuration contracts. This document records local validation, not a production deployment.

After the final mixed-alias metadata adjustment, `go test -p 2 ./relay/common ./relay ./service -count=1` and the Linux build were repeated successfully. Independent final review found no remaining substantive issues in the approved scope; `git diff --check` passed.
