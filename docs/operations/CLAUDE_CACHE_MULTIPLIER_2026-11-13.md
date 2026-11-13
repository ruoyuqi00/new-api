# Configurable Claude cache token multiplier

The earlier channel2695 token adjustment is replaced by per-channel configuration. The default and classic administrator channel editors expose **Claude cache token multiplier** and **Claude input/output token multiplier** under advanced settings.

The `setting.claude_cache_token_multiplier` field accepts a finite number greater than0 and at most100. Missing/null values default to1. Setting1 disables adjustment. During this release, channel2695 is explicitly configured as1.2 while preserving its other settings. Other channels keep the default unless an administrator configures them. Application behavior no longer depends on channelID2695.

The `setting.claude_input_output_token_multiplier` field uses the same range and default. It independently adjusts ordinary `input_tokens` and `output_tokens`; setting it to1 disables that adjustment. Tool call counts remain unchanged.

Only Claude cache reads and cache writes (including5-minute/1-hour writes and compatible aliases) are multiplied by the cache setting. Counts are rounded up using decimal arithmetic. A complete aggregate cache-write count follows the sum of individually rounded TTL buckets. The input/output setting independently adjusts ordinary input and output counters; thinking details remain structurally consistent and tool usage counts remain as reported. Responses and settlement share the same adjusted snapshot; stream cumulative usage and retry boundaries do not multiply it again. Missing cache fields remain absent.

For example, with cache1.2 and input/output1.5, input100/output50/cache-read200/cache-write20 becomes input150/output75/cache-read240/cache-write24. The settings affect responses handled by the Claude Messages adapter, including its compatibility outputs. They do not apply to native GPT Responses tool usage.

Configuration remains on existing administrator-only channel endpoints. No multiplier header or additional public adjustment marker is returned. Ordinary users receive the resulting usage and virtual-quota totals; original counts and adjustment details remain under administrator-only `admin_info.usage_adjustment` with `scope:"cache"`, `scope:"input_output"`, or the combined scope.

Validation covers invalid settings before persistence, administrator CRUD and cache refresh, default1/reset/clone/unrelated-setting preservation, exact decimal rounding, large counts, JSON/SSE, cache buckets, missing fields, retries, public log privacy and one wallet/token/log settlement. Built-bundle browser fixtures validate both channel editor themes without production model calls.

Release evidence is stored in `D:/newapi-710-yuapi/tmp/claude-cache-multiplier-20261113`; production cutover status is recorded separately. Prior ordinary-input/output scaling logs remain historical records and are not rewritten.
