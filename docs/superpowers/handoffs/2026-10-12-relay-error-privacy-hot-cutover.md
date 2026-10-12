# API 错误隐藏内部路由信息 — 生产热切换

2026-10-12，Asia/Shanghai。用户验收本地 `http://127.0.0.1:13046/sign-in?redirect=%2Fkeys` 后明确批准“好像没问题，可以开始了”。

## 已发布标识

- 源码提交：`da1127a7c`，分支 `codex/relay-error-privacy-20261012`。
- 运行版本：`da1127a7c-error-privacy-20261012`。
- 镜像：`yuapi:production-error-privacy-20261012-da1127a7c`。
- 镜像 ID：`sha256:8a3f8f9e825f097760c2d6442fd27ccbfb65cc9f79a95a67172ad216ec8daccc`。
- 正式主实例：`yuapi-production-error-privacy-da1127a7c`，私有端口 `127.0.0.1:13080`，启动时间 `2026-10-12T14:42:33.85442445Z`，即北京时间 22:42:33。
- Linux 二进制 SHA-256：`8f6ee286c9669127e21fc4627823fe3764c91a864620c83bf8102e8a4f42d1bc`。
- 源码及嵌入资源归档 SHA-256：`103cf96c23c789aa8c7bb9c41c68347101a1ffec0c890b2f1923ac46fcb731a5`。
- 前端仍为 `/static/js/index.4a1d5f0d79.js`，SHA-256 `a25047ed55470a86054ee3454441c4913fe6a6c3652e3f25bf4e1250d157b100`，与切换前生产和用户验收预览完全相同。原有旧哈希资源亦随产物保留。

发布行为见 `2026-10-12-relay-error-privacy-local-verification.md`：初次选渠道、重试、渠道设置/凭据、分组权限及异步任务错误对外隐藏内部名称和诊断；保留错误码、HTTP 状态、请求 ID、任务追踪信息与内部原始日志。参数校验和余额不足等提示继续保留。此修复现已上线。

## 切换和验证

发布前重新核对旧实例 `yuapi-production-auth-monitor-7fe5c85a8` 的镜像 ID、运行版本、网络、健康、零重启与两个代理目标。上一发布的排空完成标记存在。新端口 13078/13080 空闲，磁盘剩余约 212GB。

重新通过 `go test -p 2 ./types ./middleware ./controller ./router`，此前本次代码已通过完整 `common/types/middleware/controller/service/router/relay/...` 回归。Linux 应用构建、发布镜像构建成功，上传二进制与源码归档哈希一致。复用旧生产镜像运行环境，只替换应用和许可证文件。

只读复核发布脚本，未发现 P1/P2；保留停止与回滚共用锁、完整配置恢复、多域名显式失败处理和 helper PID 身份核验。脚本语法检查通过。本次未执行生产回滚。

保存私有环境、镜像/容器、Caddy 和价格快照后，先启动 `yuapi-error-privacy-candidate-da1127a7c`（slave，后台任务关闭，私有端口 13078）。候选健康、二进制/前端资源哈希一致，普通页面正常，受保护接口返回 401。

候选实际 HTTP 调用 `/v1/responses` 和 `/v1/messages`，使用所有者已有 root API key 与不存在的诊断模型，在选渠道阶段被拒绝。均返回 503、`model_not_found`、请求 ID，公开响应不含密钥所属组名。没有创建账户或 key，没有提交上游生成请求。密钥仅留在服务器诊断进程内存，未写入日志或发布证据。

随后 Caddy 热加载至候选，启动正式 master，再热加载至正式主实例。`api.yuaiapi.com`、`yuaiapi.com`、`vip.yuaiapi.com` 均返回新版本。正式 master 健康、零重启，任务执行器指定本节点并启用，启动日志有执行器启动记录。

正式实例内网、VIP 公网、Cloudflare 公网分别重做两个端点的实际错误验证，均通过；原 HTTP 状态/错误码和 request ID 保留，组名隐藏。服务器应用日志仍包含与同一 request ID 对应的内部组名及原始诊断。首次 Python 默认 User-Agent 的 Cloudflare 探测收到非 JSON 边缘响应；更换为明确的部署验证 User-Agent 后经 Cloudflare 的相同测试成功，不曾修改边缘规则。

Caddy 持久化文件反向还原本次 upstream 名称后，与切换前文件逐字相同。运行时 JSON 核验仅允许两个 YuAPI upstream 改名，现有 CF 真实 IP 策略、其他站点和服务器配置全部保持；只归一化 Caddy 适配器隐藏自身配置文件路径与日志 skip-host 排序。42 个其他容器的 ID、启动时间、重启次数、状态快照一致，价格/倍率/前端选择配置快照一致。

真实生产 HTTPS 的桌面/手机浏览器验证通过：前端资源哈希、品牌首页、禁用 GPU 自动降级、流畅模式持久化与登录页开关正常，无未捕获页面异常，可见 WebGL/背景模糊为零。切换后检查未发现应用 panic/fatal、数据库初始化/结构错误，登录和刷新未见 5xx。此结论仅覆盖已检查窗口，不代替真实 Mac/Safari 验证。

本机未启动 Docker；服务器没有运行全项目 Compose，未启停 Sub2API、支付或其他项目。没有修改价格、渠道、分组、余额或数据库结构配置。此前分组消耗筛选慢的独立待办仍未修复。

## 排空和恢复

旧主实例与候选继续处理存量连接，后台 `finish-drain.sh` 在各自连续三次零连接后才停止容器，并重新验证生产健康/路由/价格/其他容器；不按经过时间强停。停止后保留旧容器和镜像供回滚。

北京时间 2026-10-12 22:47:21 复查仍在排空：旧主实例 21 条连接，候选 2 条，正式实例健康、零重启；后台 helper 存活，路由/价格/其他容器复核再次通过。以备份中的 `drain-background.log`、`drain-finished` 为最终结果。

- 发布目录：`/opt/newapi/releases/error-privacy-20261012-da1127a7c/`。
- 私有备份：`/opt/newapi/backups/20261012-error-privacy-da1127a7c/`。
- 正式 Caddy 文件：`/opt/edge/Caddyfile`；热加载副本：`/opt/edge/caddy_config/error-privacy-active-20261012.Caddyfile`。
- 恢复：在发布目录执行 `bash hot-switch.sh rollback`。
- 本机验证产物：`D:/newapi-710-yuapi/tmp/relay-error-privacy-cutover-20261012/`。

回滚先设置旗标并核验/终止本次排空 helper，等待共用停止锁，确保已提交的 Docker stop 完成后才重新启动旧实例、验证健康、恢复完整 `Caddy.before` 并确认公网旧版本。然后安全排空新实例。仅操作脚本中三个明确的 YuAPI 容器，不恢复数据库快照，不覆盖实时余额和消费数据。
