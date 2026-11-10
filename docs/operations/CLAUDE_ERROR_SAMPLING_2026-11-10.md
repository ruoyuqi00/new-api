# Claude 错误 JSON 半小时采样

用户要求先监测所有 Claude 模型及关联分组的实际错误，再据样本完善防护。服务器已有超时提示标签过滤继续生效；本次只增加独立的只读采集器，不修改模型路由、账单或线上应用版本。

## 运行方式

- 安装目录：`/opt/newapi/monitors/claude-errors`。
- 定时器：`yuapi-claude-error-sampler.timer`。
- 服务：`yuapi-claude-error-sampler.service`。
- 北京时间每小时 `:02`、`:32` 执行，读取刚结束的完整半小时；预留两分钟等待消费日志持久化。
- 初次安装立即执行一次。系统重启后定时器会恢复；若错过窗口，下次运行记录 `observation_gap`。
- 已验证首次服务运行成功；定时器处于 `enabled/active`，下一次触发为 **2026-11-10 12:02（北京时间）**，随后为 12:32、13:02，依此类推。
- 样本历史保留 14 天；每个错误签名最多保存 3 个脱敏实例。新错误、模型标签不一致、过滤命中、采集上限和窗口缺口写入报告及服务日志。
- 不发起模型请求；不采集请求正文、正常回答或认证头。不向外部应用发送消息。

## 范围与 JSON 字段

每轮重新读取渠道清单，覆盖请求模型含 Claude、响应声明模型含 Claude、Claude 适配器渠道，以及登记了 Claude 模型的渠道和其关联分组。关联分组可能同时提供其他模型，报告将其流量列为 `other_or_unclassified_consumed`，不计入明确的 Claude 消费数。

读取保留的消费/错误记录并解析 `other` JSON，再按网关请求编号关联 Docker 中的渠道错误、流结束错误、HTTP 状态和已有超时标签过滤警告。重试过程中的渠道错误次数与最终消费请求数分别记录，不能用前者除以后者当作请求失败率。

样本包含分组、渠道及其登记分组、请求编号、请求模型、上游声明模型、`error_type`、`error_code`、`recorded_error_status`、`client_http_status`、`stream_status` 和用量来源。

- `recorded_error_status` 是网关记录/适配后的错误状态，未必等于原始上游 HTTP 状态。
- `client_http_status` 来自访问日志。已开始的 SSE 可以保持 HTTP 200，同时出现内部 500 等错误。
- 原始错误 JSON 存在时，仅提取标量错误字段；截断或无法解析的结构化正文直接省略。
- 日志只保存错误文案时，错误类型/代码可以为空；不会补造原始响应 JSON。
- `actual_response_model` 只说明上游响应声明，不认证底层模型身份。

## 首轮完整采集

窗口：**2026-11-10 11:00–11:30（北京时间）**。当前清单有 72 个登记 Claude 模型的渠道，51 个启用。

| 指标 | 数值 |
| --- | ---: |
| 明确的 Claude 消费记录 | 2773 |
| Claude 非客户端断开的流错误 | 19 |
| Claude 客户端断开 | 21 |
| 关联分组其他模型或未分类消费 | 91 |
| 目标超时标签过滤命中 | 0 |
| 请求/响应模型标签异常 | 0 |

读取了 103428 行保留日志，未达到行数或数据库记录上限。关联范围内共有 999 次渠道报错尝试，其中包括重试和混合分组其他模型，不能称作 999 个 Claude 失败请求。

实际 Claude 样本包括：

| 记录状态 | 文案/情况 |
| --- | --- |
| 400 | 图片无法处理；thinking 参数模式不支持 |
| 401 | API Key 无效 |
| 403 | API Key 所属分组已删除 |
| 404 | 分组内没有账号支持请求模型 |
| 429 | 上游限流 |
| 500 | 上游请求失败、权限错误或 JSON 意外结束 |
| 502/503 | 服务暂不可用、源站响应异常、没有可用账号 |
| 524 | 上游代理超时 |

部分请求在其他渠道重试成功，部分已发送 HTTP 200 后出现流内错误。当前保留日志没有完整的原始响应体，表中是网关记录的错误状态和实际错误文案，不是重建出的原始 HTTP 错误包。

## 可见性边界

已知 `[req_…] [deepseek-v4.1-flash]` 固定超时模板由线上 Claude 适配器实时过滤。半小时采集用于发现其他错误和变体，不会检查所有 HTTP 200 正常消息的全文，因此抽样不能证明未知变体零遗漏，也不能阻止上游超时或认证失败。

数据库每轮最多读取 20000 条；每个容器窗口最多读取 250000 行，并设置超时。超过限制会记录 `incomplete_capture`。Docker 使用时间窗口读取，避免 `--tail` 在时间过滤之前截断历史数据；采集同时覆盖窗口内仍有活动的已停止实例。报告声明未验证历史日志保留完整性，无法恢复已经删除的实例或日志。

## 运维查询

最新报告：`/opt/newapi/monitors/claude-errors/reports/latest.json`。

最新包含需处理事项的报告：同目录 `latest-actionable.json`；每窗历史为 `sample-YYYYMMDDTHHMMSSZ.json`。

```sh
systemctl status yuapi-claude-error-sampler.timer
systemctl show yuapi-claude-error-sampler.service -p Result -p ExecMainStatus
journalctl -u yuapi-claude-error-sampler.service -n 20 --no-pager
```

停止后续采样可执行 `systemctl disable --now yuapi-claude-error-sampler.timer`。采样失败会使服务返回非零状态，需同时检查服务状态和报告时间，不能把旧报告当作当前结果。

源码与单元文件在 `docs/operations/scripts/`；13 项确定性验证通过，并完成独立审查。安装时核对服务器脚本 SHA-256 与本地一致：`6c8bf7c2a714064cae19afdc73eb43d548625abdc7ee8e3998de7884f7c65c58`。
