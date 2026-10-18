# 降智监测人工复核与 SVG 预览 — 生产热切换

2026-10-18，Asia/Shanghai。用户验收本地界面后授权「可以热切换了」。

## 发布标识

- 源码提交：`80d54dcf1`，分支 `codex/quality-monitor-review-20261018`。
- 运行版本：`80d54dcf1-quality-review-20261018`。
- 正式实例：`yuapi-production-quality-review-80d54dcf1`，私有端口 `127.0.0.1:13092`。
- 正式实例启动：北京时间 2026-10-18 17:39:09，切流约 17:39:19。
- 镜像：`yuapi:production-quality-review-20261018-80d54dcf1`。
- 镜像 ID：`sha256:df0846b20ba933df5e382360923b85676bcca27738b0f104d4d4e798c675e8d3`。
- Linux 二进制 SHA-256：`c14ed2b888452edcd2b3c4fedd6305251abc68d0ea7eb462daf0888a02b7a7a2`。
- 源码及嵌入资源归档 SHA-256：`313255da9bf70847199a36aa2964761ee49e0a1ee644f5d451ba53f8881f5cc1`。
- 发布包 SHA-256：`a0df4f6631335beb80128712a497b6ea25a8eda7f3139c57e9b7e423525b9388`。
- 前端入口：`/static/js/index.0b6e3e856c.js`，SHA-256：`1168f20d53fc5550de38788b02e1e86c5a66b3c3de1ebee67f82c8b93741e5ec`。

## 生效功能

管理员可在结果卡片点击「复核答案」，保存人工判定和私有备注，或恢复自动判定。原答案及自动判定保留，用户界面和统计优先显示人工判定，普通用户不能修改或查看私有备注。

完整 SVG 和原生 SVG/CSS 动画可按需隔离预览，支持嵌套 SVG，保留原文。脚本和外部资源禁用。单计划执行时仅该计划显示探测中，其他计划暂时禁用立即探测；卡片可直接查看该计划结果。

详细行为见 [功能说明](../../quality-monitor-review-20261018.md)。

## 验证与发布过程

- 发布前重新通过 Go controller/service/model 的 QualityMonitor 测试及 router 编译、前端类型检查、相关文件 lint、16 项前端单元测试及桌面/手机共 4 项 Playwright 流程。
- 前端生产构建通过；本地生产构建验证了桌面/手机深浅色、实际后端复核保存/恢复、计划筛选和账户额度不变。
- 保留旧线上 `/static/js/index.caf9e7e902.js` 及相关静态资源，旧入口哈希正确，Classic 资源沿用线上基线。
- 包、程序、源码归档上传后均校验 SHA-256；Bash/Python/JS 语法检查和部署脚本只读复核通过。
- 候选实例 `yuapi-quality-review-candidate-80d54dcf1` 监听 13090，为 slave 且任务执行器关闭。已有监测计划、结果查询、计划筛选、资源哈希及未认证接口保护通过检查。
- 正式 master 在旧实例仍接流量时启动，确认健康、四个新增复核字段已存在、只读监测接口及配置快照核对通过后，才直接将旧实例流量切到正式新实例。没有让未迁移的 slave 接收线上复核请求。
- `api.yuaiapi.com`、`yuaiapi.com`、`vip.yuaiapi.com` 的状态接口均返回新版本。
- 切流后复核：正式实例健康、零重启；启动日志无 fatal/panic/结构迁移错误，任务执行器正常启动。Caddy 全量配置比较仅两条 YuAPI upstream 变化，真实 IP 规则及其他项目路由保持一致。
- 候选和线上 HTTPS 均通过桌面/手机真实浏览器检查：资源哈希、首页与登录页、无 GPU 自动降级及流畅模式偏好保持正常，未捕获页面错误为零；截图已视觉核对。
- 27 个非本次目标容器的 ID、启动时间、重启次数和状态保持一致。未启动本机 Docker，未操作 Sub2API、支付及其他项目服务。
- 没有创建生产测试用户/密钥、发起收费模型请求或修改生产复核判定；只读接口检查复用已有管理凭据于进程内存，不记录凭据。

## 发布期间的后台配置变化

初次快照于北京时间 17:34:53 保存，随后后台管理员 ID 1 在 17:34:59 更新 `GroupRatio`。仅「Claude-max-0注入不可蒸馏」从 1.6 调整到 1.8。管理审计确认该操作，发布代码与基线的价格配置逻辑无差异。

保留该实时配置。初始快照另存 `pricing.initial-before`，用最新配置更新发布比较快照并保存 `pricing.live-admin-update.json`，未写入或回滚数据库价格。后续所有价格配置与计划配置比较通过。

## 备份、排空与恢复

- 发布目录：`/opt/newapi/releases/quality-review-20261018-80d54dcf1/`。
- 私有备份：`/opt/newapi/backups/20261018-quality-review-80d54dcf1/`，包括原实例环境和镜像信息、代理文件、价格及计划配置快照，以及迁移前两张监测表的事务一致性导出 `monitor-tables.before.sql.gz`。
- 正式 Caddy 文件：`/opt/edge/Caddyfile`。
- 热加载副本：`/opt/edge/caddy_config/quality-review-active-20261018.Caddyfile`。
- 恢复：在发布目录运行 `bash hot-switch.sh rollback`。
- 本机证据：`D:/newapi-710-yuapi/tmp/quality-monitor-review-cutover-20261018/`。

北京时间 17:40:02 已启动后台排空；旧实例当时有 153 条存量连接，候选为零连接。每个实例连续三次零连接，并在共用停止锁内再次确认后才停止；不按固定时长强停。最终状态见备份目录 `drain-background.log`、`drain-finished`。

旧实例 `yuapi-production-attempt-timing-7b6329fe3` 及镜像保留用于回退。恢复先取消排空，使用共用停止锁恢复旧实例与原代理，再安全排空本次实例。保留新增字段，不恢复数据库快照，不覆盖实时余额、消费、复核或后台配置。
