# 流式最终用量与协议结束分离修复

日期：2026-10-29。生产基线：`650182f63e615e0b95795f501de3de80cda089d0`。

后续更新：本文件记录首次修复，已于 14:01 发布。用户反馈上游仍记为 client_gone 后，又复现了协议终止后 HTTP body 提前关闭的问题；当前补修行为、验证及发布状态见 [HTTP 收尾补修报告](STREAM_HTTP_FINISH_FOLLOWUP_2026-10-29.md)。下文“收到终止事件即可结束”不代表已经读到 HTTP EOF。

修复分支：`codex/stream-terminal-lifecycle-20261029`。

## 问题与证据

共享的 `MarkStreamTerminalUsage` 原来在记录最终用量时直接结束 recovery 并取消上游 HTTP context。Claude 在 `message_delta` 提供最终用量，之后还有 `message_stop`。这两个事件分批到达时，后一个事件会因为我们主动取消连接而丢失，下游仍在线，上游却可能记录 `client_gone / context canceled`。

同一方法也用于 OpenAI Chat、旧 Completions、Responses 和 Responses 转 Chat。原有扫描器还可能仅凭“已收到精确用量”把读流错误记为 `done`，掩盖终止事件丢失。

本地 HTTP 回归通过握手确保先处理并转发 `message_delta`，之后服务端才发送 `message_stop`。修复前稳定复现上游被提前取消、下游缺少 `message_stop`；修复后完整转发。测试服务在发送终止事件后保持 HTTP 响应打开，用于验证我们无需等服务端 EOF 才能结束。

## 最终行为

- 连接正常时，最终用量只更新用量状态，不取消上游。Claude 转发 `message_stop` 后结束；Chat 等待 `[DONE]`；Responses 在处理并转发协议终态后结束。
- Responses 转 Claude 在最终用量就绪后补齐转换器等待的终止事件，避免只收到内容而缺少 `message_stop`。
- 已断开的下游继续使用原有有界后台回收：取得最终用量即可结束。最终用量已取得后才发生的断线不占后台回收容量，不把精确用量改成 unknown。
- 后续清理、超时或不完整标记不覆盖已取得的精确用量。未取得最终用量的断线仍受原有容量、时间、字节限制。
- 正常结束后的主动清理不再产生误导性的 scanner error 日志。只有用量、没有协议结束事件的实际读流错误仍记为 scanner_error。

本次不修改定价、余额、缓存统计规则、重试次数或生产渠道配置。

## 检查范围

| 请求路径 | 检查结论 |
| --- | --- |
| Claude 原生 SSE、Claude 转 Chat、Vertex 的 Claude 委托路径 | 使用受影响的共享方法，已修复；原生与转 Chat 均有分帧 HTTP 回归 |
| OpenAI Chat、旧 Completions及兼容该处理器的渠道 | 使用受影响的共享方法，已修复；验证最终事件与精确输入、输出、缓存用量 |
| OpenAI Responses、Responses 转 Chat/Claude | 使用受影响的共享方法，已修复；明确处理协议终态，保留现有失败终态与安全重试逻辑 |
| Chat 转 Responses、Gemini 原生/转 Chat/转 Responses | 未在收到用量时调用该取消逻辑；检查共享扫描器及已有测试，未发现同类提前取消 |
| AWS Bedrock SDK 流 | 复用 Claude 数据解析，但 SDK 请求使用独立 context，在消费循环结束后释放；未发现同类用量触发取消 |
| 图片 SSE、音频 SSE、其他独立扫描器、非流式请求 | 已检索共享最终用量调用及 context 取消入口；未发现同类用量触发取消；相关已有回归随中转测试通过 |

“未发现同类问题”不等于所有网络断流均已消失。用户主动取消、客户端超时、网络或反向代理断开仍可能导致真实 `client_gone`。本修复针对已复现的网关主动提前取消。

## 验证

修改前：

- `go test ./relay/common ./relay/helper ./relay/channel/claude ./relay/channel/openai` 通过基线检查。
- 新增的前台最终用量、协议转发、分帧 HTTP 回归首先在原实现失败，表现为 `context canceled` 或缺少终止事件。
- 仅收到精确用量但读流出错的回归在原实现失败：错误被标为 `done`。

修改后：

- 定向生命周期回归通过。
- `go test ./relay/... ./service/... -count=1 -timeout=180s` 通过，包含真实客户端断线后的用量恢复、回收容量/超时/字节限制、精确及估算结算、各协议和重试回归。
- `go build ./relay/... ./service/...` 通过。
- `git diff --check` 通过。

独立只读代码审查未发现 Critical / Important 问题。根据审查意见，将 Chat、旧 Completions 和 Responses 转 Chat 的生命周期断言加强到下游 `[DONE]` 实际发布时，并补充精确用量后异常清理的结算状态回归。

本机 `CGO_ENABLED=0`，未找到 C 编译器，未运行 race detector。没有调用收费上游进行测试。上述构建为后端相关包构建，不是包含前端静态资产的生产镜像打包。

## 发布状态

截至本次修复交付，只修改隔离工作区并本地验证；未合并到生产分支，未热切换，未修改线上容器或数据。

后续发布需使用本分支基于生产基线的改动，保留现在线上前端资产。发布后应区分真实 client_gone 与本次提前取消，检查 Claude 终止帧、scanner_error 和精确用量结算，不应把所有断线都算作本问题。
