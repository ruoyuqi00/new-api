# Claude 5.5 分组降智监测：本地验收

2026-10-13，Asia/Shanghai。用户要求在现有降智监测中加入 Claude，主要为 5.5 系列。本次完成本地实现，尚未部署或热切换。

## 实现

监测模型扩展为 `gpt-6-astra`、`gpt-6.1-sol`、`claude-opus-5-5`、`claude-sonnet-5-5`、`claude-haiku-5-5`。三个 Claude 名称来自线上已启用渠道的能力列表，不代表对厂商公开型号的认证。

后台继续使用现有分组、题目、参考答案、间隔、思考强度、输出上限、超时、立即探测和发布控制。最多选五个模型，单轮仍最多 100 次调用，新计划仍暂停且私有。

GPT 使用现有 Responses 适配器；Claude 使用原生 Anthropic Messages 适配器和 `/v1/messages`。分组可用模型根据已启用渠道能力计算；不兼容的渠道不会被监测选中，未覆盖组合保留跳过结果。模型映射仍遵循渠道配置。

Claude 请求发送 `messages`、`max_tokens`、`stream:false`、`thinking.type:adaptive` 和管理员选择的 `output_config.effort`。题目、思考参数和预算在请求发送边界恢复为计划快照，避免渠道参数覆盖改变测试题目或预算。探测移除工具配置，数值题只发送结论格式提示，不发送参考答案。

保存完整文本答案及实际返回模型，思考块不作为判定答案。上游因 `max_tokens` 停止时保留答案并标记截断，数值判定转为人工复核；工具调用、暂停和缺失终态的结果不会当作完整回答判定。原有结果发布权限及管理员内部字段控制保持有效。

## 验证

新增测试先确认旧版拒绝 Claude、错误选中 Responses 渠道，以及 Claude 探测不可运行，再实现并通过回归。

- `go test -p 2 ./service ./controller ./model ./relay/channel/claude -count=1` 通过。
- `go test -p 2 ./middleware ./router ./types -count=1` 通过。
- 前端监测测试 13 项通过；类型检查、所改文件 lint、生产构建通过。
- Playwright 桌面与手机两项通过，验证模型勾选、保存载荷、结果模型筛选的 API 请求、原有探测完成刷新和浅深色画面。
- 隔离本地 HTTP 集成：后台创建三个 Claude 模型的计划，立即探测后三个结果均通过，答案及返回模型正确，用户余额、已用额度和请求次数不变。
- 后端集成测试确认没有消费日志、额度统计或渠道消耗写入；原有 GPT 普通渠道测试的日志行为仍受回归保护。

所有生成测试使用本地模拟上游，没有调用真实生产模型。现有真实上游是否接受这些别名和思考配置，需上线后按管理员选择的分组验证。

独立只读代码复核发现结果页仍固定两项 GPT 筛选的遗漏，已补充失败回归并改为使用后端模型选项；复核后没有剩余 P1/P2 问题。

## 本地预览

- 地址：`http://127.0.0.1:13048/quality-monitor`。
- 版本：`local-claude-monitor-20261013`。
- 独立 SQLite、启动脚本、模拟上游和集成验证脚本：`D:/newapi-710-yuapi/tmp/quality-monitor-claude-20261013/`。
- 模拟上游仅监听 `127.0.0.1:13049`，不持有生产凭据。
- 本地管理用户：`monitoradmin`；密码为本地验证脚本中的固定演示密码，仅用于隔离数据库。
- 计划“本地示例 · Claude 5.5 数值监测”已保存示例结果，暂停定时运行。

分支 `codex/quality-monitor-claude-20261013` 基于 `d1fdca0fd`，沿用已隔离的工作区 `D:/newapi-710-yuapi/tmp/worktrees/image-api-resolution-routing-20260907`。源码修改不在根目录用户工作区。

本机未启动 Docker，没有修改生产容器、代理、渠道、分组、价格或用户数据。Sub2API 和支付项目未操作。发布前需用户验收并授权热切换。
