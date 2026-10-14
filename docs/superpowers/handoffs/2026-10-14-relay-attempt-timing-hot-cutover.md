# 渠道重试耗时口径修正 — 生产热切换

2026-10-14，Asia/Shanghai。用户在本地验证完成后授权：“如果 UI 没问题就可以进行热切换了”。

## 发布标识

- 源码提交：`7b6329fe3`，分支 `codex/relay-attempt-timing-20261014`。
- 运行版本：`7b6329fe3-attempt-timing-20261014`。
- 正式容器：`yuapi-production-attempt-timing-7b6329fe3`，私有端口 `127.0.0.1:13088`。
- 正式实例启动：北京时间 2026-10-14 09:41:25，切流约 09:41:33。
- 镜像：`yuapi:production-attempt-timing-20261014-7b6329fe3`。
- 镜像 ID：`sha256:7e7348d266253cf8386d032255c8eee9ba6b0457326bd25c60bfbceaca1b3ceb`。
- Linux 二进制 SHA-256：`4888352353edd73b298c88da84cbdbae6e16622a49f944a155ab2abcb2a78491`。
- 源码及嵌入资源归档 SHA-256：`11b7f9b354f1e6c63ba08b553e8ec473a034a6d5490e2ebff2193e8fe5727fed`。
- 前端主资源 `/static/js/index.caf9e7e902.js`，SHA-256：`a67dcda51697ca054767081a82e0ab500aeaa77f7fe3d3abb052e3a2c70a46e0`。

## 生效范围

新实例接收的请求，消费日志和性能统计的首字时间、请求耗时使用最终实际请求尝试的起点，排除前序渠道等待及重试时间。不新增等待字段或记录，不重写历史日志。单次请求计时、usage、计费及重试安全规则保持原有行为。

可重试的空 SSE 已经收到首事件时，新尝试能够重新记录首事件；只收到前序事件时不会产生负的有效首字时间或错误生成速度。客户端自身测得的端到端物理等待仍然存在。详细实现与回归结果见 `2026-10-14-relay-attempt-timing-local-verification.md`。

## UI 验证及发布检查

- `git diff d79b28b04 HEAD -- web` 为空，前端源码与前次线上版本一致。直接复用其 `web/default/dist` 和 `web/classic/dist`，保留旧资源。
- 切流前在候选实例通过真实浏览器验证桌面与手机：新旧主资源哈希正确，品牌首页与登录页正常，无 GPU 时自动降级、流畅模式偏好持久化正常，无未捕获页面异常；截图亦经过视觉检查。
- 切流后对生产 HTTPS 再执行同样的桌面及手机验证，全部通过。
- 上传后校验 Linux 程序与源码归档哈希，Bash/Python/JS 语法检查通过；独立只读部署脚本复核无阻断 P1/P2。
- 镜像复用已运行的 YuAPI 基础镜像，没有启动本机 Docker 或其他项目服务。
- 私有备份保存旧实例环境、镜像、代理文件和运行配置，以及价格与现有监测计划的配置快照。
- 候选实例 `yuapi-attempt-timing-candidate-7b6329fe3` 监听 13086，slave 且任务执行器关闭；健康、资源哈希、后台未认证接口 401、已有监测 GET 接口检查通过。
- 正式实例健康、零重启，系统任务执行器启动正常，启动日志未发现 fatal/panic/数据库结构错误。
- `api.yuaiapi.com`、`yuaiapi.com`、`vip.yuaiapi.com` 状态接口均返回新版本。
- Caddy 运行配置全量比较仅两条 YuAPI upstream 变化；真实 IP 规则及其他项目路由一致。
- 46 个其他容器的 ID、启动时间、重启次数和运行状态一致；价格与两项现有监测计划配置一致。Sub2API、支付服务未操作。
- 未建立生产测试用户或密钥，未提交真实模型生成；管理凭据仅在服务器内存用于只读 GET，未写入输出或发布证据。

## 排空与恢复

旧实例 `yuapi-production-claude-monitor-d79b28b04` 与候选继续处理存量连接。后台 `finish-drain.sh` 已启动；每个实例连续三次零连接并持停止锁再次确认后才停止，没有按固定时间强停。旧容器及镜像保留用于回滚。

北京时间 09:46:11 再次完整验证通过，正式实例健康、零重启；候选已零连接排空并停止，旧实例尚有 8 条存量连接，继续安全排空。最终状态以备份目录的 `drain-finished` 和 `drain-background.log` 为准。

- 发布目录：`/opt/newapi/releases/attempt-timing-20261014-7b6329fe3/`。
- 私有备份：`/opt/newapi/backups/20261014-attempt-timing-7b6329fe3/`。
- 正式 Caddy 文件：`/opt/edge/Caddyfile`。
- 热加载副本：`/opt/edge/caddy_config/attempt-timing-active-20261014.Caddyfile`。
- 恢复：在发布目录运行 `bash hot-switch.sh rollback`。
- 本机发布证据：`D:/newapi-710-yuapi/tmp/relay-attempt-timing-cutover-20261014/`。

恢复先取消排空并核验/终止本次 helper，等待共用停止锁后恢复旧实例与旧代理配置，再安全排空本次新实例。只操作本次三个指定 YuAPI 实例；不恢复数据库快照，不覆盖实时余额或消费记录。
