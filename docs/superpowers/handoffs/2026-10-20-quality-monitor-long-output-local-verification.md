# 降智监测 64800 token 与长 SVG — 本地验证

用户要求将监测计划输出上限提高至 64800 token。基线为 `dcd101dc7`，分支 `codex/quality-monitor-long-output-20261020`，沿用隔离工作树 `D:/newapi-710-yuapi/tmp/worktrees/image-api-resolution-routing-20260907`。本次尚未发布生产。

## 变更

- 前端数字输入、Zod 和后端计划校验统一允许 128–64800 token；保留整数限制，64801 被拒绝。六语言验证文案同步。
- GPT 原样发送计划的 `max_output_tokens`，Claude 原样发送 `max_tokens`；原有监测请求冻结参数逻辑继续保护预算不被渠道覆盖。已有计划和新计划的默认预算未修改。
- 控制器和服务两处答案截断预算由 65535 字节扩大至 2 MiB，按有效 UTF-8 边界截断；真实上游输出截断标识继续保留。上游 JSON 信封限额由 2 MiB 提高到 8 MiB，以容纳思考和 JSON 转义。
- 移除答案字段的显式小容量 TEXT 标记，GORM 使用 MySQL LONGTEXT、PostgreSQL/SQLite TEXT。测试覆盖 SQLite 存取及 MySQL/PostgreSQL DDL 类型选择，尚未连接外部 MySQL/PostgreSQL 执行迁移。
- SVG 隔离预览及其他页面样式保持现状。该变更提高可配置预算与完整答案容量，不会恢复历史空答案或已截断内容，不替用户开启/发布计划。
- 续接要求：每个计划按分组、模型和题目分别保留最近20次结果（按结果ID，包含失败与跳过），与渠道无关。结果入库事务同步清理，暂停全部计划后仍由后台任务分批清理历史超额数据，每批最多500行。取消30天过滤，低频计划的最近20次仍可读取；超额答案、SVG和复核数据会实际删除。上线清理前保留监测表备份，清理不涉及计费、余额或调用日志。

## 验证

回归先在旧实现复现：8193/64800 预算被拒绝、长 SVG 丢失闭合标签、MySQL 字段容量不足；随后修复并验证。

- `go test -p 2 ./service ./controller ./model -run QualityMonitor -count=1` 通过，覆盖计划上限、完整长 SVG 存取、UTF-8 截断、Claude 实际请求及不扣费约束。
- 18 项前端监测测试通过；`bun run typecheck`、受影响文件 lint、生产构建通过。
- 全项目格式命令发现 38 个无关既存文件的格式问题，检查器已自动还原文件。四个受影响 TS/TSX 文件另用保持版权头的临时副本完成格式验证，无问题；未格式化无关代码。
- 初始全量 Go 回归碰到既存 `TestRelayTimingUsesFinalAttemptWithoutChangingBilling` 的 `frt=-1000` 断言失败。用 Go overlay 加载所有已改 Go 文件的基线版本，在未修改 HEAD/index 的情况下复现同样失败；此耗时断言与本次监测路径无关。该测试单独运行通过；`go test -p 2 ./... -skip TestRelayTimingUsesFinalAttemptWithoutChangingBilling` 的 40 个有测试包全部通过。保留该失败，不声称无条件全量通过。

实际本地 HTTP 流程创建暂停、未发布的示例计划，设置64800，分别调用仅监听本机的模拟 GPT 和 Claude 上游。上游事件确认两个端点收到64800；两个175044字节 SVG 完整进入结果 API，未标记截断，用户余额、已用额度及请求次数未变化。

独立只读代码复核未发现 Critical、Important 或 Minor 问题；未在外部 MySQL/PostgreSQL 执行迁移的验证边界仍保留。

Chromium 验证桌面/手机 × 深色/浅色四种组合：64800 可保存、重载仍保留；64801 被输入控件拒绝；长 SVG 在无脚本 sandbox iframe 中可见；手机无横向溢出；未捕获页面错误。截图均已打开核对。

## 本地预览及部署边界

20次保留规则追加验证：先在旧实现观察到按30天误删、超额数据未删、下一题开始时仍有21条等回归失败；修复后监测Go测试全部通过，18项Bun测试、typecheck、受影响文件lint/保留版权头格式检查、生产构建通过。全量Go回归沿用上文已确认的单项既存耗时测试排除，全部包通过。独立只读复核未发现问题；新版浏览器桌面/手机×深浅色再次验证64800保存、SVG渲染通过。

- 页面：`http://127.0.0.1:13057/quality-monitor`。
- 版本：`local-quality-monitor-long-output-20261020`。
- 进程最初 PID：应用38644、模拟上游2448，后续操作前须重新确认路径和命令行。
- 本地账户 `monitoradmin`；演示密码保存在任务目录 `seed.mjs`，仅用于独立 SQLite。
- 任务资料、独立 `preview.db`、启动器、模拟上游、浏览器验证、日志及截图：`D:/newapi-710-yuapi/tmp/quality-monitor-long-output-20261020/`。

上线前需保留已验收品牌资产和旧静态资源，备份并扩容生产 `quality_monitor_results.answer`，校验新列后才能接收长答案。原计划预算需要管理员自行编辑（例如设置64800）；实际模型可能有更低的输出能力及超时限制。此轮未启动 Docker、未访问或修改生产配置/数据库/容器，未操作 Sub2API 或支付项目。
