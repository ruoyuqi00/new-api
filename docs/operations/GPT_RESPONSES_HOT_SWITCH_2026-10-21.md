# GPT Responses 声明、启动重试与监测展示：生产发布记录

## 发布内容

- `14c82c2bd`：GPT 空输出/部分 incomplete 启动故障，在有效回答尚未发布、请求可安全重放时进入现有重试预算。保留正文/工具/拒绝/过滤/状态化会话及取消保护，预扣与最终结算仍只执行一次。心跳提交 HTTP 后，成功上游的可选 turn/reasoning 响应头无法再补写；完整输入才允许这类重试，已发布 turn state 阻止重放。
- `141b913c4`：普通用户的监测共享查询在计数、分页及历史范围发现前排除调用错误和跳过，保留答错、待复核及人工复核结果。管理员仍能查看全部失败诊断，最近 20 轮清理规则保留。
- `da086e703`：仅对已核查的 14 个 GPT 文本别名、OpenAI 兼容 type 1 渠道补充 `openai-response` 声明；Chat 仍为首选。模型自定义端点继续覆盖默认值，compact、Responses 专用模型、媒体、未确认别名及其他供应商沿用原声明。

## 产物和实例

- 应用提交：`da086e703`；版本：`da086e703-gpt-responses-20261021`。构建使用 `-buildvcs=false`，应用版本显式绑定该源码提交，避免嵌套工作树的自动 VCS 元数据误取父目录。
- 正式镜像：`yuapi:production-gpt-responses-20261021-da086e703`。
- 正式镜像 ID：`sha256:e5e030cdbe6929775c9009f4fb032eb45eb48c649bf41ba9027d8e05cf9ccd47`。
- 正式容器：`yuapi-production-gpt-responses-da086e703`，仅回环端口 `13154`。
- 回退容器：`yuapi-production-monitor-final-artwork-83edf6ea9`；前一版镜像 ID：`sha256:7cdcbaa53f57582bd49463a6e6d5014daeec0003a75736a1bca0a5a1379721ef`。
- 服务器发布目录：`/opt/newapi/releases/gpt-responses-20261021-da086e703/`。
- 备份目录：`/opt/newapi/backups/20261021-gpt-responses-da086e703/`。
- Caddy 运行时文件：`/opt/edge/caddy_config/gpt-responses-active-20261021.json`。
- 本地发布材料：主工作区 `tmp/gpt-responses-cutover-20261021/`。
- 二进制 SHA256：`2026661b10f22a71827220d4d8a5e820cd0e6cda119e27f3cf1eb95095f63d14`。
- 源码和内嵌 UI 归档 SHA256：`48220c02687ffe36acc7487d60c000b80cffdac24b172cbf703636cc07a575ab`。
- 发布包 SHA256：`05575852678d7dfbe0e121a17acefebea904e1c67a1d486e798daf2e56761026`。

462 个现有内嵌前端资源与生产基线逐个核对一致，无前端重建。入口仍为 `/static/js/index.8a8591b7ed.js`，SHA256 为 `53e9aaa4c8fab9a993bcb7ae73c1e8b8b4d63b7654aec99ce87fd32b8889a4d0`。发布包内 21 个文件在服务器校验通过。

## 验证与切流

新增端点测试先复现声明缺失，修复后以下回归通过：

```text
go test ./common ./model ./service ./controller -run 'Endpoint|AuditedGPT|GPTResponsesCapabilities|QualityMonitor|Pricing|ListModels' -count=1
```

监测过滤回归与此前 GPT 重试相关的五模块回归均已完成；两项后续代码改动分别经只读复核，无待处理问题。

北京时间 2026-10-21 12:20 开始备份/预检，12:21 前完成切流。仅启动一个新版主项目实例；未创建额外候选实例。新版健康且通过只读探测后，从新读取的 Caddy JSON 中仅替换两处 YuAPI 上游，验证其他站点及客户端 IP 策略保持一致，未重启 Caddy。

切流前后均确认：模型广场 14 个 GPT 模型和已有外部 GPT Key 的 `/v1/models` 返回 Chat + Responses；普通用户监测调用失败隐藏、诊断字段隔离、管理员结果可读；9 个监测范围最多 20 条；重试配置仍为 5 次/120 秒。未创建用户或 Key，未修改计划、价格、映射或重试配置，未额外发起付费生成。

`yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 版本检查均指向新版。正式实例为 master，调度启用，调度启动记录 1 条，零重启，未发现启动致命错误。24 个其他容器的身份、启动时间、重启次数与状态均与切流前快照一致。

## 排空和回退

北京时间 12:43 完成全部排空与最终验证。旧实例的最后两条长流始终在持续输出，因此等待其自然结束；连接归零后再等待 335 秒，覆盖已断开请求的 usage 回收。在同一 MySQL 会话持有任务表围栏，确认旧实例运行任务、租约和入站连接均为 0 后停止，没有强制中断现有请求。

完成排空后，已删除停止的更早实例 `yuapi-production-gpt-retry-budget-2de245a9f`，保留当前 running/healthy/0 次重启实例和上一版 exited 回退实例。该删除不移除镜像或卷。最终再次核验三个域名版本、14 个模型的外部发现、公开监测过滤、20 轮保留规则以及 24 个其他容器和价格/计划快照，均通过。

无数据库结构变更。紧急回退入口为发布目录 `bash hot-switch.sh rollback`，只切换两处 YuAPI 代理，不恢复数据库或覆盖新业务数据。排空完成前可恢复仍运行的旧实例；停止后回退脚本会使用相同旧镜像和备份环境恢复服务及调度。

最终证据已写入备份目录的 `final-report.json` 和 `drain-finished`；完成时间 `2026-10-21T12:43:11+08:00`。本地发布目录也保存了最终报告副本。
