# GPT / Claude 工具兼容补齐

针对此前本地复现的工具丢失，补齐当前在用的 Chat Completions→Responses 路线。基线为 `9c5bf3e8e`；生产发布结果另存本次发布证据，不能以本地检查代替上线确认。

## 支持范围

- Chat 的 `custom` 工具声明转换为 Responses 的平铺声明，保留格式/grammar、说明与扩展字段；工具选择同样转换。
- 历史 custom 调用和结果分别转换为 `custom_tool_call` / `custom_tool_call_output`，保留调用 ID、原始文本及顺序。普通 function 历史继续保留，namespace 和未知扩展不再丢失。
- Responses 返回 custom 调用时，Chat JSON/SSE/缓冲流均使用 `type:custom`、`custom.name` 和 `custom.input`，保留空输入、分片和末帧完整输入，不再伪装为 function。
- namespace、MCP、Tool Search 等 Responses 工具声明在原生路线完整传输；绕经内部工具 DTO 时保留其原始顶层结构和显式 false/0。可表示的 custom/function 历史能双向转换；无前置历史的独立 custom 结果需要原生 Responses，避免丢失调用类型。
- 原生 Claude Messages 的工具搜索、延迟加载、MCP 配置、工具引用/服务端工具内容与 Anthropic beta 头保持原生传输。JSON/SSE 夹具验证正文、工具输入和签名不被提供方元数据过滤误删。
- 当原生 Responses 的 usage 无效、需要估算补齐时，仅删除该 usage 字段；保留原始 Tool Search/MCP/custom 等工具数据，避免重新封送简化 DTO 时丢失扩展。

## 转换边界

云端 MCP/Tool Search、程序执行限制等并不等价于普通函数。跨 Claude/Chat 协议没有对应实现时，明确建议使用原生 `/v1/messages` 或 `/v1/responses`，不再静默丢弃工具或生成无名称工具调用。普通函数的 schema、strict、cache_control、tool_choice 和结果继续支持。上游账号/模型本身不支持的云端工具，不能由格式转发自动变成可用。

本次不改变协议路线配置、渠道列表、重试策略或计价规则。发布后的工具请求仍受原有工具执行与会话状态重放保护；渠道 2695 的虚拟 token 调整仍只作用该渠道，也不添加倍率响应头。

## 验证

新增测试先复现声明/历史/响应丢失，再验证修复。覆盖混合 function/custom、schema/grammar、namespace、显式零值、空/null、未知元数据大整数、工具选择、错序流事件和完整末帧输入。

本地 HTTP + SQLite 的真实 Relay 夹具覆盖 JSON 和 SSE：上游收到 Responses 路径及完整 custom 调用/结果；客户端得到 custom 调用；钱包只扣一次，消费日志只有一条。原生 Claude 夹具还覆盖渠道 2695 的既有 1.2 用量规则。

最终回归命令：

```text
go test -p 2 ./dto ./service/relayconvert ./relay/channel/openai ./relay/channel/claude ./relay/helper ./relay/common ./relay ./controller ./service -count=1
git diff --check
```

一次并发全量检查遇到既有的客户端取消恢复时序问题。对应 fixture/handler/helpers 与基线无差异，当前及基线转换器覆盖运行的针对性检查均通过 10 次；最终完整回归的实际输出保存在发布任务目录。

所有验证使用本地夹具或只读生产记录，没有付费模型探测。热切发布保留旧连接自然结束，并核对三个入口、前端 524 项资产、采样器状态与消费记录。
