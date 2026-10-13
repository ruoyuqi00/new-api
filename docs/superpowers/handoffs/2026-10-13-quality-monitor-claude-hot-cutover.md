# Claude 5.5 分组降智监测 — 生产热切换

2026-10-13，Asia/Shanghai。用户验收本地监测扩展后明确批准“可以热切换了”。

## 发布标识

- 源码提交：`d79b28b04`，分支 `codex/quality-monitor-claude-20261013`。
- 运行版本：`d79b28b04-claude-monitor-20261013`。
- 正式容器：`yuapi-production-claude-monitor-d79b28b04`，私有端口 `127.0.0.1:13084`。
- 正式容器启动：北京时间 2026-10-13 14:03:10，切流约 14:03:18。
- 镜像：`yuapi:production-claude-monitor-20261013-d79b28b04`。
- 镜像 ID：`sha256:5bfceeb74d0aacd157dca0a5e2469fee9c278f10e22c068964bdd5da54ef4ff8`。
- Linux 二进制 SHA-256：`3b6f91bf9cbbad1260c19e1c341f12c64df1b93fffca36ac4eb93db6e7f6be4f`。
- 源码及嵌入资源归档 SHA-256：`5e35ded059119466d5d44c28ffa4a95abe4dee0d9f023290d46bd9769de3989f`。
- 前端主资源：`/static/js/index.caf9e7e902.js`，SHA-256 `a67dcda51697ca054767081a82e0ab500aeaa77f7fe3d3abb052e3a2c70a46e0`。

## 线上行为

降智监测保留原有 `gpt-6-astra`、`gpt-6.1-sol`，新增 `claude-opus-5-5`、`claude-sonnet-5-5`、`claude-haiku-5-5`。管理员可在“降智监测 → 监测计划”选择分组、模型、题目、间隔和思考强度，立即运行或启用计划。Claude 使用原生 Messages 请求；结果可按对应模型筛选。

本次不自动建立或开启 Claude 生产计划，没有主动提交真实模型生成。已有 GPT 计划保持原分组、模型、题目、发布与启用配置。具体本地行为和测试见 `2026-10-13-quality-monitor-claude-local-verification.md`。

## 切换及检查

发布前重新运行 service/controller/model/Claude/middleware/router/types 回归，全部通过。保留旧前端资源的 26 个缺失文件，再构建 Linux 程序；候选验证确认旧主页的 7 个 JS/CSS 资源逐项哈希相同，避免用户已打开页面的旧资源加载失败。

核对旧容器 `yuapi-production-error-privacy-da1127a7c` 的镜像 ID、健康、零重启、运行版本、网络和两个 YuAPI Caddy 路由。上一发布已排空；新端口空闲，磁盘剩余约 194GB。镜像复用现有 YuAPI 运行环境，只替换应用及许可证文件，不联网下载基础镜像。

上传哈希校验、Bash/Python 语法检查和独立只读部署脚本复核通过，无 P1/P2。私有备份保存容器环境、代理配置、镜像信息、价格和现有监测计划配置哈希。

先启动候选 `yuapi-claude-monitor-candidate-d79b28b04`，端口 13082，slave 且后台任务关闭。候选健康、资源哈希一致，页面正常，未认证监测和管理接口返回 401。使用所有者已有管理凭据仅在服务器进程内存进行 GET 检查：五项模型选项正确，16 个分组含至少一种 Claude 原生能力，已有 GPT 计划可读取，Claude 模型结果筛选接口可用。没有建立测试用户或密钥，凭据没有写入工具输出或发布证据。

之后 Caddy 热加载至候选，启动正式 master，再热加载至正式实例。`api.yuaiapi.com`、`yuaiapi.com`、`vip.yuaiapi.com` 的状态接口均返回新版本；正式实例健康、零重启，系统任务执行器启动正常，启动窗口无 fatal/panic/数据库结构错误。主站和 API 域名的已认证监测接口检查通过。VIP 保持原有 API 白名单，监测后台接口返回原策略的 404，不开放后台。

Caddy 运行配置核验只改变两个 YuAPI upstream，真实 IP 政策、其他路由和配置保持一致。44 个其他容器的 ID、启动时间、重启次数和状态快照一致；价格配置和原监测计划配置哈希一致。没有操作 Sub2API、支付项目或本机 Docker。

真实生产 HTTPS 浏览器桌面和手机检查通过：新/旧资源哈希正确，品牌首页及登录页正常，禁用 GPU 自动降级和流畅模式持久化正常，没有未捕获页面异常。

## 排空与恢复

旧主实例与候选继续处理已有连接，后台 `finish-drain.sh` 在各容器连续三次零连接并再次持锁复核后停止；没有按经过时间强停。旧容器及镜像保留供回滚。最终排空状态以备份中的 `drain-finished` 和 `drain-background.log` 为准。

- 发布目录：`/opt/newapi/releases/claude-monitor-20261013-d79b28b04/`。
- 私有备份：`/opt/newapi/backups/20261013-claude-monitor-d79b28b04/`。
- 正式 Caddy 文件：`/opt/edge/Caddyfile`；热加载副本：`/opt/edge/caddy_config/claude-monitor-active-20261013.Caddyfile`。
- 恢复：在发布目录运行 `bash hot-switch.sh rollback`。
- 本机发布证据：`D:/newapi-710-yuapi/tmp/quality-monitor-claude-cutover-20261013/`。

恢复脚本先设置排空取消标记，核验并终止本次 helper，等待共用停止锁后恢复旧实例及完整代理配置，再安全排空本次新实例。只操作本次三个指定 YuAPI 容器，不恢复数据库快照，不覆盖实时余额或消费数据。
