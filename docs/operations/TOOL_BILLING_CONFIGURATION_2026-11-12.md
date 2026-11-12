# GPT / Claude tool billing and administrator settings

This update completes tool usage accounting on the existing GPT/Claude relay paths. It is based on the behavior reviewed in upstream new-api change `acb347a197ff0e22f651be9813b4a1a867342941`; unrelated upstream changes are not merged.

## Administrator configuration

The default theme exposes tool prices under **System Settings → Billing → Model Pricing → Tool prices**. The classic theme has the corresponding tool-price tab in its ratio settings. Both themes read defaults from the backend rather than maintaining separate price tables.

Prices are USD per 1,000 billable units, converted to the site's virtual quota with the effective group ratio. Ordinary hosted tools use reported request/call counts. `x_search_posts` counts fetched posts, and `x_search_profiles` counts fetched profiles. A configured `code_execution` rate applies to reported executions, not container duration.

The existing option `tool_price_setting.prices` stores operator overrides. Tool-specific prices and longest model-prefix overrides are supported; numeric zero explicitly disables the matching surcharge. For example:

```json
{"web_search:claude-opus*":0,"tool_search:claude-sonnet*":1.5}
```

The configuration editor distinguishes inherited prices and overrides. Deleting an override restores inheritance; saving `{}` restores backend defaults. Blank/duplicate identifiers, duplicate JSON properties, malformed model prefixes, negative prices, and nonnumeric/nonfinite values are rejected before persistence. Image generation retains its separate model/resolution pricing, so `image_generation` cannot be configured in this editor.

The root-only read endpoint is `GET /api/option/tool-prices`, returning `defaults`, `overrides`, `effective`, and `unit`. Writes use the existing root-only `PUT /api/option/` endpoint. Price changes replace the override map and publish an immutable lookup snapshot. Other application nodes follow the existing option synchronization process.

## Accounting behavior

- Actual tool output is counted once by call ID; declarations alone do not incur a charge. Upstream cumulative counters replace inferred counts, including explicit zero. Counts are bounded at 10,000 per tool/request, and retries discard the prior attempt's accounting state.
- Native and converted OpenAI Responses, native Chat Completions, and Claude Messages share the request-level counters. Azure and xAI vendor-reported usage is recognized on their supported response paths.
- Ordinary function/custom tools remain free of an independent surcharge unless an operator explicitly prices their name. A client function named after a reserved hosted tool cannot impersonate that tool for billing.
- Claude search, fetch, tool-search, and execution usage can be accounted independently of token usage. New `tool_search`, `web_fetch`, and `code_execution` defaults are zero. They do not automatically acquire an arbitrary execution or container fee.
- Generic tool fees are added once to token, fixed, and expression billing. Token-specific multipliers do not multiply the tool fee. Channel 2695's existing token adjustment remains specific to tokens; tool counts are not scaled and no multiplier header is added.
- Missing Claude token usage continues to refund the model charge while retaining independently confirmed executed-tool fees. The existing image and stream reservation policies remain covered by regression tests.
- Consume logs include `tool_surcharges: [{name,count,price}]`. Both themes display the generic details when present and retain legacy search-field support for historical logs.

## Validation and release evidence

Tests use local HTTP/SQLite fixtures to check JSON/SSE accounting, settings updates, reserved names, explicit zero, failed/incomplete streams, retry isolation, and one wallet/token/channel debit with one consume log. Browser fixtures exercise both themes without contacting production model providers. Production verification uses existing read-only admin/log interfaces and passive consumption records; no billable model probes are issued.

Build, browser, test, manifest, and cutover evidence is stored under `D:/newapi-710-yuapi/tmp/tool-billing-release-20261112`. The source is based on production revision `32352092cca8c386013f43d4a975e3452dc34173`; old static resources are retained for pages already open during hot cutover.
