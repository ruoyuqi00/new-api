# 监测结果可见性及 GPT 端点排查（2026-10-21）

排查时状态：用户要求暂缓热切换，先完成本项工作。随后用户批准补齐已确认的 Responses 声明，并与监测过滤、GPT 空响应重试 `14c82c2bd` 一起热切换。具体部署结果另行记录。

## 降智监测

用户确认的含义是隐藏调用失败，保留已答错和待复核结果。

- 普通用户的结果查询排除 `error` 和 `skipped`。
- `passed`、`failed`（答错）和 `ungraded`（待复核）保持可见，原人工复核内容不变。
- 过滤位于后端共享查询，在分页、总数计算和历史分组/模型选项发现之前执行，直接调用 API 也无法拿到被排除结果。
- 管理员仍能查看失败、跳过、错误诊断及所有原始答案。本次不删除数据、不更改最近 20 轮保留规则。
- 不修改前端样式、动效、价格或 UI 资源。

验证：新控制器复现用例先失败，修复后通过；`go test ./model ./service ./controller -run QualityMonitor -count=1` 三个模块通过。用例验证用户端两页结果/总数/历史模型范围，答错和待复核保留，管理员仍可见全部 6 个测试结果。

## GPT 全部分组排查范围

北京时间 2026-10-21 11:26–11:58 的只读调查：

- 25 个存在已启用 GPT 文本能力的分组，55 个已启用渠道；渠道均为 OpenAI 兼容类型（type 1）。
- 这些渠道未触发仅对 Advanced Custom（type 58）执行的端点路径过滤，没有发现 YuAPI 将所有 GPT 分组的 `/v1/responses` 禁用的配置或路由。
- 正确路径为 `POST /v1/responses`（复数）。
- 近期 11 个有调用数据的分组存在 Responses 消费记录。HTTP 200/结算并不单独证明每次回答完整，前述流式 incomplete 问题仍需单独处理。

| 分组 | 近期存在 Responses 记录 |
| --- | --- |
| GPT-PLUS混池 | 是 |
| GPT-PLUS混池特惠 | 是 |
| GPT-PRO不降智分组 | 是 |
| GPT-PRO兜底 | 是 |
| GPT-PRO最稳分组 | 本时间窗无样本 |
| GPT-PRO正价 | 本时间窗无样本 |
| GPT-PRO特惠 | 本时间窗无样本 |
| GPT-team快速 | 是 |
| GPT官key直连不降智缓存99 | 本时间窗无样本 |
| default | 本时间窗无样本 |
| gpt-plus/team/k12(混池放心用) | 本时间窗无样本 |
| gpt-pro | 本时间窗无样本 |
| gpt-pro兜底 | 本时间窗无样本 |
| 下游 | 本时间窗无样本 |
| 下游plus-sol | 本时间窗无样本 |
| 下游pro | 本时间窗无样本 |
| 下游新渠道gptpro | 是 |
| 下游求稳GPT-pro | 本时间窗无样本 |
| 专享GPT-PLUS混池 | 是 |
| 专享GPT-PRO兜底 | 是 |
| 专享GPT-PRO正价 | 是 |
| 官KEY-GPT | 本时间窗无样本 |
| 特惠gpt-plus分组 | 本时间窗无样本 |
| 福利gpt-bt车 | 是 |
| 超级福利GPT组 | 是 |

“无样本”不是“不支持”，本次没有对每个分组额外发起付费生成。

## 已找到的问题与解释

### 1. 支持端点声明漏报 Responses

线上 `/api/pricing` 返回的 14 个普通 GPT 文本模型，其 `supported_endpoint_types` 都只有 `["openai"]`，没有 `openai-response`。另 4 个 compact 模型单独声明了 `openai-response-compact`。

GPT 文本模型没有单独的模型元数据端点覆盖，当前声明来自默认代码：

1. `common/endpoint_type.go:GetEndpointTypesByChannelType` 对这类 OpenAI 兼容渠道/模型默认只返回 Chat 类型。
2. `model/pricing.go` 聚合该声明为模型广场的端点能力。
3. `controller/model.go:buildOpenAIModel` 也使用同一能力表填充外部 `/v1/models` 返回值。

因此，读取模型能力的客户端可能判断只能走 Chat，尽管服务器实际路由接受 Responses。该声明问题解释了“后台能用，但客户端认为不支持”的一种可复现配置差异；尚未拿到具体受影响用户请求，不能认定是所有投诉的唯一原因。

建议后续补齐经过确认的 GPT Responses 能力声明，保留 Chat 的原优先顺序；不要把所有供应商和模型一概声明为支持 Responses。本次按用户要求先诊断，未修改端点声明或模型配置。

### 2. 上游模型能力与本地配置不一致

日志中还观察到以下上游响应，都是账号池未提供模型，不是 YuAPI 的 Responses 路由不存在：

- 渠道 2500：`gpt-5.4-mini`，`Model ... is not supported by any configured account in this group`。
- 渠道 2458：`gpt-5.4`，同类上游错误。
- 渠道 2553、2635、2554：`gpt-5.5`，同类上游错误。

这类请求可能经其他渠道重试后成功，不应把每个上游尝试错误都当成用户最终失败。需要按模型/渠道核对上游能力，单纯切换 Chat 或补声明不保证解决。

另外仍有无可用渠道、用户余额不足和流式 incomplete 等独立失败，不能合并称为端点不支持。

## 生产影响

本次只读查询现有模型能力、配置、模型列表和近期日志，未新增 API Key，未发起付费生成，未调整渠道、模型映射、端点、价格、Cloudflare 或 Caddy，未启动容器或热切换。

## 后续获批的能力声明修复

仅为 OpenAI 兼容 type 1 渠道上的以下 14 个已核查文本模型追加 `openai-response`，保留 `openai` 为首选：

`gpt-5.2-pro`、`gpt-5.3-codex-spark`、`gpt-5.4`、`gpt-5.4-mini`、`gpt-5.5`、`gpt-5.6`、`gpt-5.6-luna`、`gpt-5.6-sol`、`gpt-5.6-terra`、`gpt-6`、`gpt-6-astra`、`gpt-6-sol`、`gpt-6-luna`、`gpt-6.1-sol`。

模型广场和外部模型列表共用该能力表。管理员明确设置的模型端点仍覆盖默认值；compact、Responses 专用、图片、视频、未确认别名及其他供应商声明保持原有语义。本项只修正能力发现，不转换请求端点，也不解决上游账号池缺少模型的问题。

验证：新增测试在修复前因缺少 Responses 声明而失败，修复后 `go test ./common ./model ./service ./controller -run 'Endpoint|AuditedGPT|GPTResponsesCapabilities|QualityMonitor|Pricing|ListModels' -count=1` 全部通过。集成用例同时验证模型广场与外部 `/v1/models` 的输出，以及管理员覆盖、其他供应商和媒体/compact 能力边界。只读代码复核无待处理问题。
