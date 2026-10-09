# 品牌 UI 自适应性能生产热切换

2026-10-09，Asia/Shanghai。用户验收本地 `http://127.0.0.1:13044/` 并批准热切换。

## 发布内容和标识

- 源码提交：`70bcab081`，分支 `codex/brand-adaptive-performance-20261009`。
- 运行版本：`70bcab081-brand-adaptive-performance-20261009`。
- 镜像：`yuapi:production-brand-performance-20261009-70bcab081`。
- 镜像 ID：`sha256:440f31bdd88d360ae0d93a7b2b78447994404ca4931e7d87016a1f9ed6b23547`。
- Linux 二进制 SHA-256：`3879e9d28bddfa75b7c2ccc9eea8da6d59718e0e021c888b641f71db9956fa5a`。
- 源码归档 SHA-256：`3280e4a737c50e9c9a80181c5353dce54c5ce00d561593b6ca060e2c534ff323`。
- 新主实例：`yuapi-production-brand-performance-70bcab081`，内网端口 `127.0.0.1:13072`，启动时间 `2026-10-09T04:37:26.702538022Z`。
- 主前端资源：`index.e6730bdad9.js`，SHA-256 `cdb4319edb3ab4a0c5ec1faf807af8b452b5ec86010b1a2909c49bcf6ff73a69`，与用户验收产物一致。

相对原生产 `15f9b987c` 无 Go 后端源代码差异，仅前端自适应效果、测试及文档变化。复用原生产镜像运行环境，构建替换含新 UI 的应用二进制，保留项目与第三方许可证。将原生产 15 个旧的哈希静态资源补入新产物，旧页面仍可继续获取先前引用的资源；新 index 不引用这些旧文件。

本机没有启动 Docker；服务器仅构建和启动本次 YuAPI 镜像/实例，没有执行全项目 Compose 或启动其他服务。数据库、渠道、分组、映射、价格和支付配置未修改。

## 切换与验证

发布前重新通过 29 个前端逻辑/品牌测试、类型检查、变更文件 lint/format 和桌面/手机 4 项浏览器回归；生产构建及 Linux 应用构建成功。

先核对原主实例的镜像、版本、网络、健康状态、零重启和 Caddy 两个路由，保存环境、容器/镜像、价格及 Caddy 快照。启动关闭后台任务的 slave 候选 `yuapi-brand-performance-candidate-70bcab081`，内网端口 13070，验证实际嵌入资源及二进制 SHA-256、普通页面与受保护接口鉴权。健康后热加载 Caddy 至候选，再启动正式 master 并热加载至最终主实例。

`api.yuaiapi.com`、`yuaiapi.com`、`vip.yuaiapi.com` 均返回新版本；持久化 Caddy 与运行时配置均指向新主实例。反向还原本次 upstream 名称后，Caddy 与原配置逐字一致。38 个其他容器的 ID、启动时间、重启次数和运行状态快照完全一致，包含 Sub2API、TokenPay 及其依赖；价格/前端选择配置快照完全一致。

正式主实例健康、零重启，后台任务指定执行节点为它本身，启动日志确认执行器运行。切换后约六分钟检查未发现本站 Caddy 502/503/504、应用 panic/fatal/schema 错误。

实际生产 HTTPS 由禁用 GPU 的 Chromium 验收桌面和手机：自动静态回退、首页显示、视觉效果菜单、流畅偏好持久化和登录页开关通过；新资源 SHA-256 一致，可见背景模糊和 WebGL 画布均为零，没有页面未捕获异常。该结果不能代替真实 Mac/Safari 复测。

## 排空与回滚

候选已达到连续三次零连接并停止，保留容器与镜像用于恢复。原主实例 `yuapi-production-quality-monitor-15f9b987c` 在切换后只保留存量长连接；最后检查仍有 8 条，未强制中断。

服务器后台 `finish-drain.sh` 持续检查原实例，达到连续三次零连接后才停止它，重新执行受保护容器、价格、路由、健康与错误核验，再写入 `drain-finished`。运行日志与完成标记是最终排空结果的依据。

- 发布目录：`/opt/newapi/releases/brand-performance-20261009-70bcab081/`。
- 私有备份：`/opt/newapi/backups/20261009-brand-performance-70bcab081/`。
- 排空过程：备份目录中的 `drain-background.log`。
- 完成标记：备份目录中的 `drain-finished`。
- 恢复：发布目录执行 `bash hot-switch.sh rollback`。脚本先写入回滚标记并按已保存 PID 与工作目录/命令核对停止排空辅助进程，再启动原主实例并切回其两个路由；排空脚本在停止容器前再次检查路由及回滚标记，避免恢复中的旧主实例被停止。
- 不恢复数据库快照、不覆盖实时余额与消费数据；本次无迁移或数据修正。

上线入口：`https://yuaiapi.com/`。默认自动，用户可在顶部“视觉效果”切换完整/流畅，偏好保存在当前浏览器。
