# Quality monitor: final artwork only

Status: deployed with user approval; new production traffic verified at
2026-10-20 23:49 Asia/Shanghai. See the
[production cutover record](2026-10-20-monitor-final-artwork-hot-cutover.md)
for instance identities, verification and drain status.

## Cause and behavior

Production result 1445 (2026-10-20 22:36:06 Asia/Shanghai, channel 2650)
contained explanatory prose and a Claude artifact link, with no HTML/SVG source.
The old UI fell back to displaying this prose as the actual answer.

Artwork questions now request one complete, self-contained source document in
the model's final text response. Claude uses native Messages system instructions;
GPT uses Responses instructions. Original question text, numeric instructions,
streaming, reasoning settings, output budget, routing, and accounting are preserved.

The gallery and details share the same presentation selection: the last complete
HTML document, or the last standalone SVG if no complete HTML exists. Explanation,
drafts, Markdown fences, and artifact links are excluded from the answer display.
An unfinished document no longer absorbs a later complete document. Artwork
questions without complete source show a placeholder, including historical
link-only answers. Ordinary text and numeric answers remain visible.

Administrator source/copy actions contain only the selected artwork. Original
responses remain stored unchanged for grading and audit. Public views keep channel
and diagnostic fields private. Existing iframe isolation, CSP, sanitization and
offscreen animation disposal are unchanged. Six locale files contain the new
placeholder translation.

## Verification

- `go test -p 2 ./controller -run '^TestQualityMonitor' -count=1` passed.
- `bun test src/features/quality-monitor`: 36 passed.
- `bun run typecheck` passed.
- Targeted Oxlint and protected-header formatting passed.
- `bun run build` passed.
- Playwright quality-monitor suite: 8 passed (desktop and Pixel 7).
- New artwork browser cases rerun after using actual persisted theme changes:
  4 passed; light/dark, public/admin, selected HTML rendering, final-source
  clipboard, missing-source placeholders and mobile overflow verified.
- Independent code review found three boundary cases; regression tests and fixes
  were verified. Final review found no remaining P1/P2.

Local-only preview uses example data at
`http://127.0.0.1:13061/preview/admin` and `/preview/user`.
Its helper is `D:/newapi-710-yuapi/tmp/monitor-final-artwork-20261020/server.mjs`.
It blocks relay and write operations. No paid test generation was submitted.
The user subsequently approved the production hot switch, which preserves the
prior GPT retry-budget settings and the existing production configuration.
