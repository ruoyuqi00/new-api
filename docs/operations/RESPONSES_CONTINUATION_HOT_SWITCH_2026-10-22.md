# Responses 失效续接恢复：生产热切换

## 发布

用户授权后，于北京时间 2026-10-22 16:56 前后完成新实例健康检查、只读验证及切流。应用提交 `508e1d7c33f4bd6917b26e15cb967edfe57e51ad`，版本 `508e1d7c3-continuation-20261022`。

- 新实例：`yuapi-production-continuation-508e1d7c3`，回环端口 `13172`。
- 镜像：`yuapi:production-continuation-20261022-508e1d7c3`。
- 镜像 ID：`sha256:d10fd8d2d91eb0b76d056b345dfffb79957c7bf9153a125bd6d95492efc840b2`。
- 回退实例：`yuapi-production-compaction-e6362878e`，原回环端口 `13166`。
- 发布目录：`/opt/newapi/releases/continuation-20261022-508e1d7c3/`。
- 备份目录：`/opt/newapi/backups/20261022-continuation-508e1d7c3/`。
- Caddy 运行配置：`/opt/edge/caddy_config/continuation-active-20261022.json`。
- 本地发布材料：`D:/newapi-710-yuapi/tmp/responses-continuation-cutover-20261022/`。

本次仅发布明确失效的 `previous_response_id` 单次恢复逻辑，行为边界和历史保留限制见 [功能说明](RESPONSES_UNAVAILABLE_PARENT_RECOVERY_2026-10-22.md)。已有的 1 token 兜底、透传渠道、计费设置和品牌 UI 未调整。

## 验证

提交前 `go test ./... -count=1` 全部通过，覆盖 HTTP JSON/SSE、结构化 404、有效 ID 不变、输入和函数工具定义保留、最多一次恢复、只结算一次以及依赖旧状态的请求保护。

发布包 SHA256 为 `64f48bd497dced5bf98437918f6cb436deffc9efa7501509b5c7f03898c77fc6`，Linux 二进制 SHA256 为 `c2c4243affc29ed66ff7398682d82a045b3fc0b7645e9863b3c39e9e05adbb4b`。服务器验证包内 24 个文件。未重建前端，462 个内嵌资源与上一版逐个比对一致，入口仍为 `/static/js/index.8a8591b7ed.js`，SHA256 为 `53e9aaa4c8fab9a993bcb7ae73c1e8b8b4d63b7654aec99ce87fd32b8889a4d0`。

`yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 均核对新版。新实例 healthy、零重启。只替换 Caddy 两处 YuAPI 上游，其他路由及客户端 IP 策略通过比较，Caddy 未重启。24 个其他容器的身份、启动时间、重启次数和状态保持不变；价格、监测计划和重试预算通过快照比较。

切换前后的只读配置核对确认 `global.chat_completions_to_responses_policy` 保持启用，限定 OpenAI 类型及原模型列表，全局透传保持关闭。配置快照为备份目录 `chat-conversion-config.before.json`，比对凭据为 `chat-conversion-config.verified`。

只读探测核对 14 个 GPT 模型能力声明、外部 Key 可见的 13 个 GPT 模型、监测用户隐私及调用失败记录过滤、现有监测计划、11 个监测范围各最多 20 轮保留规则。未进行额外付费生成。

北京时间 16:58 的被动观察确认启动后已有实际 GPT 结算记录，未发现启动致命错误。此时尚未观察到自然流量中的显式失效续接恢复标记，不能据此宣称已测得线上故障率下降。统计脚本仅输出汇总，不导出密钥、提示词或完整响应。

北京时间 16:59:57 的最近 5,000 条日志抽样中，启动后包含 2,555 笔 GPT 结算，其中 52 笔记录 Chat 转 Responses 的转换链；样本包含旧实例的排空流量。新实例仍 healthy、零重启，未发现启动致命错误。

## 排空与回退

切流后旧实例继续处理存量请求。后台 `finish-drain.sh` 已启动，PID 位于备份目录 `drain-helper.pid`，进度位于 `finish-drain.log`。脚本等待旧实例连接归零及 330 秒连续安静期，再用任务表围栏确认无运行任务、租约和入站连接后停止并保留作回退。

完成后只删除更早且已停止的 `yuapi-production-gpt-rotation-2e8fd53ee` 容器，镜像及数据卷保留。最终状态以服务器 `final-report.json`、`drain-finished` 和 `finish-drain-complete` 为准。当前记录时排空仍在执行，未强制中断旧请求。

紧急回退入口为发布目录 `bash hot-switch.sh rollback`。回退仅切换应用路由，不恢复数据库或覆盖新业务数据；旧实例停止时可从原镜像及备份环境创建安全回退实例。
