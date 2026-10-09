# 登录限流和监测数值匹配生产热切换

2026-10-09，Asia/Shanghai。用户明确批准“可以热切换了”。

## 发布结果

- 源码提交：`7fe5c85a8`，包含监测修复 `5f78ba14c`；分支 `codex/login-rate-limit-20261009`。
- 运行版本：`7fe5c85a8-auth-monitor-20261009`。
- 镜像：`yuapi:production-auth-monitor-20261009-7fe5c85a8`。
- 镜像 ID：`sha256:a70754a32089e9cc68cd563e64cb8d59b95436a0df12045538bd6b59fd27ae6d`。
- 正式主实例：`yuapi-production-auth-monitor-7fe5c85a8`，私有端口 `127.0.0.1:13076`，启动时间 `2026-10-09T13:46:54.907594503Z`。
- Linux 二进制 SHA-256：`4cbed41df9521022b1b16e465b4b610077ae04b351c37b848f9e4855d988c317`。
- 源码及嵌入资源归档 SHA-256：`4d0e6e7df6eac75ef0c3c5d3cebc73ab9c6470cebd8377bdf5cce891ffccd941`。
- 新主前端：`/static/js/index.4a1d5f0d79.js`，SHA-256 `a25047ed55470a86054ee3454441c4913fe6a6c3652e3f25bf4e1250d157b100`。

已通过 slave 候选健康检查、鉴权和资源核验，Caddy 两步切换至候选、再至正式 master。`api.yuaiapi.com`、`yuaiapi.com`、`vip.yuaiapi.com` 返回新版本，持久化与运行时代理均指向正式实例。

## 已上线行为

登录/注册等敏感操作按方法、注册路由模板和真实 IP 隔离限流；会话刷新使用独立额度，已登录取 key 按用户共享额度。429 包含剩余等待时间，前端保留表单输入并显示等待提示。保留既有账号验证、全局限流和会话密钥。

只有两处 YuAPI 代理新增真实 IP 策略：默认使用 TCP 对端；对端属于官方 Cloudflare 网络且 CF-Connecting-IP 为单个有效地址时，才向应用传递该地址。不修改 Caddy 共享服务器信任规则。直连伪造的 CF/XFF/X-Real-IP 头不能改变身份。

监测新增“数值答案匹配”，读取明确的最终数值，保留完整解释；冲突、缺失或截断的结论保持待判定。保留原精确、包含和人工规则。后台自动刷新运行完成后的结果，409 已运行提示与调用失败分开显示。

品牌自适应性能沿用已验收的 `70bcab081` 基线。新产物额外保留旧哈希资源，包括当前线上 `/static/js/index.e6730bdad9.js`（SHA-256 `cdb4319edb3ab4a0c5ec1faf807af8b452b5ec86010b1a2909c49bcf6ff73a69`），已打开的旧页面可以继续加载资源。补入了 16 个更早资源和 8 个上一生产产物资源，仅复制缺失文件，新页面仍引用新主包。

## 验证证据

切换前，本次会话重新通过 Go `common/middleware/router/controller/service/model` 测试、30 项前端认证/监测测试、类型检查与变更文件 lint、4 项桌面/手机浏览器回归，以及使用真实 Caddy 2.11.4 的代理策略回归。Linux 构建和生产镜像构建成功。最终静态资源补齐后重新构建 Linux 二进制与归档，并核对上传哈希。

脚本经只读复核，修正停止/回滚竞态、完整配置恢复、helper 清理容错及多域名检查失败被覆盖的问题。`bash -n` 通过，故障 stub 验证 public_version 任一域名失败会返回失败。此次未实际执行生产回滚。

候选及正式二进制、新前端哈希与本地发布包相同；受保护接口在内网和公网均返回 401。正式节点 master、系统任务执行器指定本节点并启用，启动日志有执行器启动记录，健康且零重启。

真实公网请求经 Cloudflare 后，应用记录的客户端 IP 与 `/cdn-cgi/trace` 的本机出口 IP 相同。服务器本地直连 Caddy，并同时伪造 CF-Connecting-IP、XFF 和 X-Real-IP，应用记录的是 TCP 对端，未采用伪造值。证据位于备份中的 `client-ip-probe-evidence.txt`。

真实生产 HTTPS 的禁用 GPU Chromium 桌面/手机验证通过：品牌首页、自动降级、视觉效果选择、流畅偏好持久化和登录页菜单正常；可见 WebGL 和背景模糊为零、无未捕获页面异常。生产截图已人工检查。本机证据目录：`D:/newapi-710-yuapi/tmp/auth-monitor-cutover-20261009/`。此结果不能替代真实 Mac/Safari 验证。

40 个其他容器的 ID、启动时间、重启次数、运行状态与切换前快照一致，包含 Sub2API、支付及其依赖。价格/分组倍率/前端选择配置快照一致。Caddy 策略逆向还原两处 YuAPI 变更后，其他路由及服务器配置与原快照一致。本机未启动 Docker，服务器未执行全项目 Compose。

切换后复查未发现应用 panic/fatal、数据库初始化或结构错误；新实例的登录/会话刷新日志没有 5xx。上述结论仅覆盖已检查的上线后窗口。

## 尚需配置及独立待办

切换后只读查询：生产计划 1“gpt降智监测”仍启用、未发布，首题仍使用 `exact`，参考答案 `21`。管理员应在题目编辑中将规则选为“数值答案匹配”，保留参考 `21`，后续才按数字结论判定。本次没有修改生产计划、发布权限、历史结果或制造收费探测。

分组消耗筛选慢仅完成诊断：日志约 1,285 万行，缺少分组/时间组合索引，大范围统计存在慢查询；本次没有该问题的代码或索引修复，不能把此次部署视作已解决。

## 排空与回滚

原主实例 `yuapi-production-brand-performance-70bcab081` 和候选 `yuapi-auth-monitor-candidate-7fe5c85a8` 在切流后继续处理存量连接。后台 `finish-drain.sh` 仅在连续三次零连接后停止对应容器，不按经过时间强停；保留容器和镜像供恢复。

2026-10-09 21:52:18 北京时间复查：原主实例剩 6 条连接，候选剩 3 条，均健康、零重启，正式主实例仍健康、零重启。排空仍进行中；以备份中的 `drain-background.log` 和 `drain-finished` 为最终依据。

- 发布：`/opt/newapi/releases/auth-monitor-20261009-7fe5c85a8/`。
- 私有备份：`/opt/newapi/backups/20261009-auth-monitor-7fe5c85a8/`。
- Caddy 正式文件：`/opt/edge/Caddyfile`；热加载副本：`/opt/edge/caddy_config/auth-monitor-active-20261009.Caddyfile`。
- 恢复命令：在上述发布目录执行 `bash hot-switch.sh rollback`。

回滚先设置旗标，按 PID/工作目录/命令确认自己的排空 helper 后尝试终止。共用 `cutover-stop.lock` 覆盖所有停止操作与旧主实例恢复；已提交的 Docker stop 完成后才能重新启动旧主实例、验证健康并恢复完整 `Caddy.before`，避免回切后被迟到的 stop 停止。即使已临时指向旧实例，也恢复原完整代理策略。随后排空新实例。脚本对已知目标路由和保存过的 Caddy 文件做核验，其他项目不在停止名单中。

回滚不恢复数据库快照、不覆盖实时余额和消费数据。原环境只更改版本及执行节点字段；会话密钥等原值通过私有 env 文件继承。
