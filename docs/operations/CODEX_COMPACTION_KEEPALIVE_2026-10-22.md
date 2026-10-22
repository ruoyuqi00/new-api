# Codex 长上下文保活与安全重试

## 范围

基于当前生产 `2e8fd53ee`，针对携带 `X-Codex-Beta-Features: remote_compaction_v2` 的 GPT 文本流式 `/v1/responses` 增加十秒 SSE 注释保活，覆盖等待响应头及读取响应体两个阶段。全局 Ping 开关、请求体 128 MB 默认限制、重试次数、重试窗口及前端均不修改。

该 Header 表示客户端启用远程压缩能力，不能单独证明某一次请求是无状态压缩。发布前复核撤除了依靠 Header 绕过 `previous_response_id` 及最终请求体检查的做法。普通续接、conversation、background、上游工具等继续使用原有重放保护。不能把 `/v1/responses/compact` 的无状态性质套用到所有携带该 Header 的 `/v1/responses` 请求。

官方参考：[Compaction](https://developers.openai.com/api/docs/guides/compaction)。该指南区分 Responses 中的服务器压缩与独立无状态 compact 端点。

## 行为

- 读取磁盘缓存的透传大请求时，使用独立 Reader 检查重放相关字段，不把 input/instructions 复制进长期保留的检查对象，也不改变转发内容。
- 可安全重放且尚未发布输出的失败仍走既有 GPT 同组渠道轮换和共享预算；客户端取消、提交结果不明确、已发布文本/工具调用不重复发起。
- 响应头前只发出心跳时，仍保持无输出重试资格。如果最终失败且 HTTP 已提交，则返回 SSE error，不在已开始的 SSE 流中追加 JSON 错误响应。
- 后续真实输出仍通过现有流式门控发布，使用现有单次预扣/结算流程。
- 独立 JSON `/v1/responses/compact` 端点没有插入 SSE 注释。

## 回归

新增真实 HTTP / SQLite 用例覆盖远程能力 Header 下的失败换渠道、十秒心跳后的单次结算、响应头前心跳后的最终错误格式、状态续接及最终渠道参数覆盖的保护，以及超过磁盘阈值的透传请求字节一致性与重放保护。

发布前执行 `go test ./... -count=1` 全部通过，`git diff --check` 与修改文件的 gofmt 检查通过。没有进行额外付费生成。

发布只替换 YuAPI 二进制，逐个比对生产现有前端资源；保留上一版实例与发布备份供回退，排空旧实例后停止，不强制中断现有请求。
