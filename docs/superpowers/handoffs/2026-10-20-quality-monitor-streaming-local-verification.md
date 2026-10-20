# 降智监测内部流式接收 — 本地实现与验证

用户确认所有监测都应流式接收。起点为已上线版本`ac3b82b85`，沿用隔离工作树，分支`codex/quality-monitor-streaming-20261020`。

## 问题证据

北京时间2026-10-20，计划3“醍醐”14:25:16发起Claude探测，任务快照确认64800 token、160秒时限。渠道2632在125.074秒返回HTTP502，早于本地160秒截止；该渠道与2624都使用`https://api.aodx.top`。现有证据只能确认上游HTTP失败，无法精确确认是哪层上游网关时限。14:23:33前一次任务仍为2048 token、120秒，14.794秒返回`max_tokens`、无可见正文，与该502是不同问题。

此前监测明确设置`stream:false`，需要等上游非流式完整响应后再处理，长输出更容易遇到上游等待限制。全局首字/响应头300秒策略只保护流式文本请求，不能让上游忽略自己的超时。

## 变更

- GPT Responses和Claude Messages监测均发送`stream:true`；渠道覆盖参数不能改回非流式或篡改计划预算、问题。
- 持续读取原生SSE，收到完整终态后归并为原生JSON，复用既有提供商适配器做用量归一和实际模型捕获。普通渠道测试/用户转发路径保持现状；对只返回JSON的兼容上游保留处理能力。
- GPT以`response.completed`为成功终态，优先用完整快照；兼容上游省略终态正文时保留增量。错误、失败、incomplete及缺失成功终态不能返回成功答案。
- Claude接收message_start、文本块增量、message_delta和message_stop。合并首尾usage字段，保留缓存字段；思考/签名不混进可见答案。max_tokens及存储截断保留标记，自动判题规则不会把截断答案正常通过。
- 收到成功终态立即结束读取，不等连接EOF。上下文取消关闭上游body，可中断正在阻塞的读取。内部收集禁用写向浏览器的保活ping。
- 每SSE事件最多8MiB，整次流最多32MiB，可见答案仍限制2MiB并保持UTF-8边界；最近20次实际清理、用户渠道隐私和不扣用户额度的行为不变。页面在任务完成后统一展示完整答案和SVG。
- 不自动提高所有计划的超时或输出预算；计划配置由后台独立控制。流式降低等待完整响应引起的网关超时风险，不能保证上游永不失败。

## 验证

测试先在旧代码复现stream:false以及SSE被拒绝，再实现。覆盖真实HTTP原生GPT/Claude流、180KB SVG、64800预算冻结、usage估算、不扣余额/不写消耗日志、终态前后协议、断流与错误、UTF-8容量、max_tokens、上下文取消和终态无需等EOF。

`go test -p 2 ./controller ./service ./model -run 'QualityMonitor|ChannelTest' -count=1`通过。全量回归`go test -p 2 ./... -skip TestRelayTimingUsesFinalAttemptWithoutChangingBilling`通过；排除项为前序已基线确认的无关计时测试。未改前端源码或locale，不需要重建另一套UI。

本地独立SQLite完整任务：模拟上游记录GPT和Claude都收到`stream:true`及64800；两份175044字节SVG完整保存，API每模型仍仅20条，用户额度/已用额度/请求数不变。浏览器桌面/手机×深浅色四种组合验证SVG显示和64800保存通过。没有用生产密钥进行付费探测。

独立只读代码复核无Critical/Important问题；Minor指出取消测试应覆盖读取已经开始后取消，已补成管道读取已进入后再取消的回归。

本地预览仍为`http://127.0.0.1:13057/quality-monitor`。源码、测试、诊断脚本与日志分别在工作树及`D:/newapi-710-yuapi/tmp/quality-monitor-retention-cutover-20261020/`、`D:/newapi-710-yuapi/tmp/quality-monitor-long-output-20261020/`。本记录阶段未切换生产，线上仍为`ac3b82b85-quality-retention-20261020`。
