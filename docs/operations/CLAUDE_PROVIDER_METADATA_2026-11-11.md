# Claude 对外元数据中的提供方标识

用户要求 Claude 返回 JSON 的 model、id、usage、stop_reason 等元数据中也不能出现 Kiro，并沿用此前避免 DeepSeek 错误标签的要求。

本次基于生产版本 `6790790e1-gpt-unknown-retry-20261110` 开发，隔离分支为 `codex/claude-kiro-metadata-20261111`。部署前只读抽查最近一小时，未发现响应声明模型包含 Kiro；历史日志没有保存全部原始 JSON 元数据，不能把该抽查解释为所有字段均无此标识。

## 处理范围

- 所有经过 Claude 适配器的渠道和分组，包含 Claude 原生协议及 OpenAI 兼容转换。
- 对 JSON 对象及 SSE 事件中的元数据进行检查，含 model、id、stop_reason、usage 扩展、metadata、message_delta.delta 的扩展字段；同时识别大小写和 JSON 转义值。
- 若元数据中出现 Kiro 或 DeepSeek，停止转发该异常数据并返回中性的上游错误。内部记录字段路径与原始模型声明，不将异常模型名称改写成 Claude，也不修改 token 数量或伪造结束原因。
- 已收到的权威 usage 保留给现有结算逻辑。拒绝元数据时使用 `upstream_response_metadata_invalid` 内部分类并禁止盲目重放已受理请求；已经开始的 SSE 可能仍为 HTTP 200，随后以安全错误事件结束。
- 固定 `[req_…] [Kiro…]` 超时提示按已有模板规则删除平台标签，保留请求编号和超时正文，支持标签跨 SSE 事件拆分。原 DeepSeek 固定模板规则继续有效。
- 正常回答正文、工具调用内容、签名和思考数据不作全文关键词替换。内容中正常讨论 Kiro 不属于本次元数据处理范围。
- OpenAI 兼容输出的模型与消息编号也接受检查；最后一帧 usage 使用与此前输出一致的、已验证的响应模型，避免输出配置中的提供方别名。

## 监测

现有半小时采样新增 `provider_metadata_rejections` 计数与 `provider_metadata_rejected` 提示。即使异常响应模型同时包含 `kiro` 和 `claude`，也会标记模型名称异常。采样仍只读，保留历史窗口与状态，不发起付费模型调用。

## 验证

新增行为使用本地 HTTP/JSON/SSE 夹具完成，先复现旧行为再验证修复。覆盖原生和兼容响应的 model/id/stop_reason/usage 扩展、JSON 转义和空键、delta 扩展、错误事件、保留权威用量、正文及签名保持一致，以及兼容输出最后一帧的模型别名。

独立审查指出的 delta 扩展漏检与兼容输出最后一帧别名问题均已补齐并添加回归。Python 采样器 14 项验证通过。Go 最终回归及发布状态记录在任务发布报告中，不能以本地实现代替生产生效确认。

## 可见性边界

本次保障的是 Claude 适配器处理的响应 JSON 元数据和已知超时模板。HTTP 响应头、其他提供方适配器及正常正文不属于这项检查的全文范围。响应 model 字段仍然只是上游声明，不能用过滤后的显示认证实际模型身份。
