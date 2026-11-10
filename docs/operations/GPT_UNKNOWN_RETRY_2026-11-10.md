# GPT unknown 自动重试补强

用户要求遇到 GPT 未知未完成响应时自动重试。生产基线为 `66d4e13ef-claude-timeout-tag-20261109`，改动在隔离分支 `codex/gpt-unknown-retry-20261110` 完成。之前一小时的 GPT 抽样发现 33 条失败/未完成消费记录，其中 14 条已识别为上下文超限，却通过估算终态路径被改写成缺少具体原因的 incomplete。

## 最终行为

- GPT Responses 尚未发布有效正文、推理、工具调用或会话状态时，明确的 `unknown_error`，以及已有诊断能识别的限流、过载、超时和服务器错误，进入现有请求级重试流程。
- 优先选择同分组、同模型的其他可用渠道。沿用线上配置：最多额外重试 5 次，共 6 次派发，首次可重试失败后 120 秒内允许启动新尝试。该窗口不会截断已接受的正常响应。
- 永久参数错误、上下文超限、会话状态失效、认证或额度错误不进入这次扩展的流终态重试。未识别的任意私有错误代码也不会被直接当成可重试错误；不能仅凭客户端显示 unknown 就无条件重放。
- 已发布输出、已发出工具调用、已有 `previous_response_id` / provider conversation、上游执行工具、已发布 provider turn state 继续受现有重放保护。
- GPT 上游的 `response.failed` / `error` 保留失败终态，即使缺少可信 usage，也不会因此改写成泛化的 incomplete。对外仅输出固定的安全错误代码和本地提示；上游私有文案、地址、密钥及扩展错误字段不会透传。
- 正常完成、真实 `response.incomplete`、用量估算和计费规则仍各走其对应路径。失败事件保留语义与是否存在可信用量分别处理。

## 验证

新增回归先在旧实现失败，再通过最小修改验证通过。覆盖明确 unknown、限流、超时、api_error、错误类型优先于未知代码、上下文超限保留具体错误、过期响应链、私有代码脱敏、输出/工具/会话/上游工具后的禁止重放。

Controller 本地 HTTP 与数据库夹具验证：unknown、限流、超时在输出前切换渠道；成功只产生一条最终消费记录、钱包与 token 只扣一次；重试耗尽遵守预算并返还未受理请求的预扣。所有请求均由本地夹具完成，没有付费生产探测。

```text
go test ./relay/channel/openai ./relay/common ./relay/helper ./controller ./service -count=1
go test ./relay/channel/openai -run TestGPTResponses -count=1
git diff --check
```

以上检查通过，独立只读审查无重要遗留问题。发布产物从隔离分支构建并核对现网两个前端主题的文件清单。线上切换、排空和最终健康状态另存到任务发布报告，不以本地测试代替线上验证。
