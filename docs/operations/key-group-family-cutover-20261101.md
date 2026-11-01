# Key 分组模型系列分类热切换

## 发布

- 用户于 2026-11-01 授权热切换。
- 代码：`481a7d56d59352bf4a33a6b9a35479409ac17ba3`。
- 版本：`481a7d56d-key-group-family-20261101`。
- 新实例：`yuapi-production-key-groups-481a7d56d`，仅绑定 `127.0.0.1:13190`。
- 回退实例：`yuapi-production-key-balance-b214c17f8`，`127.0.0.1:13188`。
- 发布目录：`/opt/newapi/releases/key-group-family-20261101-481a7d56d`。
- 配置/实例备份：`/opt/newapi/backups/20261101-key-group-family-481a7d56d`，敏感文件仅 root 可读。
- 发布包 SHA-256：`47cc2c5f292239ff30afaa9fb5d905f474f65d678501a4d01b4c2708bd64b67f`。
- 二进制 SHA-256：`8ab95378a2258d704a5e8da268fc3287c65023e99ee7443d57f008f39a899de4`。

2026-11-01 北京时间约 10:03 切流。主站、API、VIP 的源站和公网 `/api/status` 均已校验新版本。Caddy 只替换两处 YuAPI 后端地址，保持其他服务及客户端 IP 策略。数据库架构、渠道配置、监测计划、计费及重试策略未调整。

管理员与普通用户的真实分组 API 均验证 41 个可用分组，Claude/GPT 各 14 个，兼容协议与模型系列互相独立，未返回渠道私密字段。用户历史日志隐私检查通过。公网品牌 UI 使用隔离模拟身份验证了桌面/手机、深色/浅色、GPT/Claude 分类、端点徽标及创建 Key 提交的分组，未写入生产测试 Key 或发起付费模型调用。

保留 470 个此前发布的内容哈希资源，共验证 510 个前端文件，支持已打开的页面继续加载旧资源。部署来源工作区已合并并同步对应产物。此次未包含待发布的 Claude 响应隐私提交 `dca41682d`。

## 旧请求结束后的自动收尾

切换后不立即停止旧实例。`finish-drain.py` 等待旧实例入站连接归零且连续空闲 330 秒，再通过系统任务表锁确认没有运行任务及租约后停止。`complete-after-drain.py` 随后校验三域名、分组/隐私、其他服务与配置，并移除已停止的更早回退容器 `yuapi-production-http-finish-c2281de27`，保留当前新实例和 `b214c17f8` 回退实例。

收尾进程已启动；观察最终状态必须读取备份目录的 `drain-complete`、`completion-verified` 和 `result.json`，不能仅凭启动成功认定旧实例已停止。

```sh
python3 /opt/newapi/diagnostics/key-group-family-post-check-20261101.py
```

## 用户 64 思考签名监测

已部署增量只读诊断脚本，保存文件偏移、相关 request ID、最终状态、脱敏上游错误及渠道链；不读取或保存请求正文、thinking 内容、完整 signature 或密钥。诊断错误记录清理超过七天的数据。脚本需显式执行，本次未创建定时作业；Codex 定时监测工具调用返回当前宿主不可用。

```sh
python3 /opt/newapi/diagnostics/user64-signature-monitor-20261101.py
```

状态目录：`/opt/newapi/diagnostics/user64-signature-monitor-20261101`，`latest.json` 是最近检查汇总，`state.json` 保存增量游标和诊断事件。不要用 `--backfill` 做重复轮询。

截至 10:04 的检查，签名错误仍为 00:23:29–00:51:10 的 34 次，新增为 0，且这 34 次均未看到同一次请求内失败后换渠的记录。不能将暂无新增误称为修复，也不能据此排除更早轮次的来源变化或上游内部账号变化。

23:00–01:30 范围的 214 条 Claude 消费记录中，209 条经 2647，5 条为另一分组的 2623；附近记录中的 Claude 亲和性规则确有生效。缺少失败请求的历史签名指纹及上游内部账号信息，不能将这些成功记录强行关联为同一对话，也无法仅凭当前日志认定签名由客户端或上游哪一方改动。若需继续定位，应先讨论只记录不可逆指纹的定向诊断，再决定是否修改请求处理。
