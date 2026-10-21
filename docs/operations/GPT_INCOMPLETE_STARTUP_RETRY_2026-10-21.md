# GPT 空响应重试补强（2026-10-21）

状态：本地实现和回归验证完成，等待生产热切换；生产设置尚未修改。

## 行为

- GPT `/v1/responses` 在没有向下游发布正文、推理文本、工具调用或上游会话状态时，空流、缺少原因或 `unknown` 的 `response.incomplete` 可以进入原有重试流程。
- 空的 message/reasoning 项和空的文本收尾事件先暂存；失败尝试的 response ID 不进入下游响应链。沿用已有 256 KiB / 64 个启动事件的缓存上限。
- 仅声明 function/custom 客户端工具不会关闭保护。显式 `background:false` 允许重试；后台任务、上游执行工具、已有会话/响应链仍排除。
- 普通 SSE 心跳不再发布暂存的启动事件，心跳之后仍可重试。正文、工具调用、拒绝内容和未知输出类型维持保守处理；客户端取消和 `content_filter` 不重试。
- 共用现有 GPT 重试设置。当前线上设置为额外最多 5 次、120 秒内允许发起重试，预留最后一次尝试其他可用渠道。窗口不会截断已接受的正常响应。

## 账务与响应头边界

- 多次未发布尝试共用一次预扣，成功只结算最终结果一次，用户余额和 Token 额度一致。
- 保留原有未发布请求全部失败时释放预扣的规则；已经受理且用量缺失的其他情况保留现有估算缓存/最少 1 输出 token 兜底，不修改价格、表达式或按次计费方式。
- 上游可能对失败尝试收费，重试可能增加站点成本。
- 首次心跳前若存在 `X-Codex-Turn-State`，仍先发布该状态并关闭透明重试，避免把已交给客户端的会话状态换掉。
- 普通心跳一旦提交 HTTP 响应头，后续成功尝试的可选 `X-Codex-Turn-State` / `X-Reasoning-Included` 头无法再补发。因此该路径只允许携带完整输入、没有上游会话依赖的请求；可能影响上游亲和性或缓存优化，不改变正文和工具事件。

## 验证

- 新增复现测试先失败，修复后通过：unknown 原因、空 reasoning 终态、空收尾事件、custom 工具声明、普通心跳后重试。
- 端到端覆盖 5 次预算与备用渠道、透传请求的 `background:false`/custom 工具、心跳后成功仅扣一次、心跳后重试耗尽只发送一个 SSE 错误并释放预扣。
- 反向用例覆盖正文、推理摘要、function/custom 调用、拒绝、内容过滤、客户端取消、已有响应链及已发布会话头。
- `go test ./relay/channel/openai ./relay/common ./relay/helper ./relay ./controller -count=1`：5 个模块通过。
- `go test ./relay/channel/openai -run TestGPTResponsesIncompleteContentAndFilteringCannotBeReplayed -count=1`：通过。
- 前端入口 `static/js/index.8a8591b7ed.js` SHA256 与生产一致：`53e9aaa4c8fab9a993bcb7ae73c1e8b8b4d63b7654aec99ce87fd32b8889a4d0`。
- 独立只读审查无待修问题。

本次没有启动 Docker 容器、访问付费上游、调整生产渠道、修改重试次数或执行热切换。
