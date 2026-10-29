# 流式 HTTP 收尾补修热切换

本次继续执行同一问题此前的修复和热切换授权。北京时间 **2026-10-29 16:28:12** 切换入口。

- 源码：`c2281de27ed153b8bdb5789dc89c261e18c2a304`。
- 版本：`c2281de27-http-finish-20261029`。
- 运行容器：`yuapi-production-http-finish-c2281de27`，`127.0.0.1:13186 → 3000`。
- 镜像：`yuapi:production-http-finish-20261029-c2281de27`。
- 旧版及回退容器：`yuapi-production-stream-lifecycle-4c66dbf3b`，`127.0.0.1:13184 → 3000`。
- 发布目录：`/opt/newapi/releases/stream-http-finish-20261029-c2281de27`。
- 私有备份：`/opt/newapi/backups/20261029-stream-http-finish-c2281de27`，含环境凭据，不可输出或公开。
- 活动代理配置：`/opt/edge/caddy_config/stream-http-finish-active-20261029.json`；持久配置：`/opt/edge/Caddyfile`。

## 构建及入口验证

后端回归 `go test ./relay/... ./service/... -count=1 -timeout=180s`、完整后端构建 `go build ./...`、差异检查及独立复审通过后，构建 Linux amd64 完整二进制。465 个前端资源逐文件哈希与上一版相同，没有重新构建品牌 UI。

- 二进制 SHA-256：`10161614a0457431191a793cf18de35b62611d02f4a51e7dc8a7342ea1f9b2cb`。
- 发布包 SHA-256：`7051add68860578fcd412fb491b2dc21c609bab919f15d424892e33bf2827170`。
- 服务端核对发布包及 20 个发布文件的哈希后才创建候选。
- 候选 healthy，restart 0，OOM false，版本、二进制和静态资源检查通过。
- 候选及公网历史隐私回归通过：API Key 历史 1000 条、普通面板历史 25 条隐藏内部渠道，管理员仍能查询真实渠道，没有发起收费探测。
- Caddy 只替换两处 YuAPI upstream，严格比较运行时配置，保留其他路由和 IP 策略。主站、API、VIP 的源站、公网及本地 Windows 公网版本检查全部通过。
- 配置和探测计划哈希快照、其他服务容器状态保持一致。DNS、Cloudflare 设置、定价及渠道配置没有调整。
- 本地生产源码工作树由 `497af3d93` 快进至已发布的 `c2281de27`，主工作区无关改动没有参与发布。

## 真实流量核查

切换后 56 秒的日志窗口记录 `http_finish=eof` 384 条，扫描器收尾 `timeout` 2 条，没有 `scanner error: context canceled` 或 panic。该窗口尚无 2678 切换后新发起并完成的请求，不能据此评估该渠道的改善幅度。

切换后 423 秒再次核查，最近最多 10000 行日志中 `http_finish=eof` 1396 条、`timeout` 7 条，相关 scanner 取消错误和 panic 仍为 0。日志窗口已被截断，这些数是采样而非整个切换后时段的累计值。2678 此时依然没有切换后新发起并完成的样本；少量在切换后写入的该渠道日志，其 request ID 对应切换前发起的旧请求，已排除。

切换后 694 秒的最终复验采样中，正常 HTTP EOF 1296 条、收尾 timeout 2 条，相关 scanner 取消错误和 panic 为 0。此时仍没有 2678 切换后新发起并完成的样本，不能宣称该渠道的上游错误率已经下降。后续应对照 16:28:12 之后新发起的请求及上游后台记录判断。

需要区分协议结束、下游是否断线与上游 HTTP EOF。下游在收到终态后关闭连接，仍可能被网关记作 `client_gone`；同时 `http_finish=eof` 表示上游 HTTP 已自然结束。不能把两者混成“上游全部失败”，也不能承诺消除所有网络取消。

## 排空和回退

旧容器继续处理切换前请求。`finish-drain.py` 要求旧入站连接归零并持续 330 秒，之后以任务表锁确认无活动任务或租约，再停止旧容器并保留回退。

`complete-after-drain.py` 在排空后执行 `deploy.py final`，复验三域名、资源、配置快照和隐私；只有最终复验通过才清理更老且已停止的 `yuapi-production-privacy-650182f63` 容器。其镜像与私有 inspect 备份仍保留，可以重建，不删除用户数据。

如需回退，先启动旧容器并确认健康，再在本发布目录执行 `python3 deploy.py rollback`，不要调用写死其他发布容器名的旧脚本。

完成标记位于私有备份目录：`switched`、`drain-complete`、`completion-verified`、`result.json`。

最终结果：旧容器连接为零持续 334 秒后，确认活动任务、所属租约和入站连接均为零，以任务表锁保护停止旧容器，退出码 0。后台最终复验完成，三域名、静态资源、隐私、配置和探测计划快照均通过。更老且已停止的 `yuapi-production-privacy-650182f63` 容器已移除，镜像和私有 inspect 备份保留，可重建；没有删除用户数据。现在仅运行新容器，上一版停止保留回退。
