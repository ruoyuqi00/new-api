# API Key 账户余额查询热切换

用户确认界面后授权热切换，于北京时间 **2026-10-29 22:30:05** 切换主站、API、VIP 入口。

- 源码：`b214c17f81ed4659a15888f68d624915fc31b2d9`。
- 线上版本：`b214c17f8-key-account-balance-20261029`。
- 新容器：`yuapi-production-key-balance-b214c17f8`，`127.0.0.1:13188 → 3000`。
- 新镜像：`yuapi:production-key-balance-20261029-b214c17f8`。
- 上一版 / 回退容器：`yuapi-production-http-finish-c2281de27`，`127.0.0.1:13186 → 3000`。
- 发布目录：`/opt/newapi/releases/key-account-balance-20261029-b214c17f8`。
- 私有备份：`/opt/newapi/backups/20261029-key-account-balance-b214c17f8`，包含环境凭据、Key 表备份和容器 inspect，不得输出或公开。
- 持久代理配置：`/opt/edge/Caddyfile`；活动配置：`/opt/edge/caddy_config/key-account-balance-active-20261029.json`。

## 功能与验证

接入方式见 [API Key 账户余额查询](../api-key-account-balance.md)。每把 Key 可控制是否允许查询所属账户钱包的余额和累计消耗。新 Key 默认开启；旧 Key 不自动授权。只读查询遵守 IP 白名单。

本次没有调整余额、定价、渠道或重试策略。没有调用收费模型。

切换前完成后端 controller / middleware / model / service 回归、前端类型检查、表单回归、两套界面生产构建、桌面深浅色及手机交互检查，以及独立代码复核。发布前再次执行功能相关后端回归和 Linux amd64 完整构建。

- 二进制 SHA-256：`b30e55ea2199bad32a774a71db926ce91c49de911b405a33acd2c6221a4d44fe`。
- 发布包 SHA-256：`132edf4338e53741e0fc0f0c3da6756c5d6d80b2f9c606a123772f0327729848`。
- 服务端校验 20 个发布文件后创建候选容器。
- 新包内嵌 507 个静态资源，其中保留 428 个旧版哈希资源，以兼容已打开页面的懒加载。
- 启动前私有备份 `tokens` 表，确认旧数据库不存在 `allow_user_quota_query` 列；启动后确认 MySQL 新列已迁移。
- 候选和公网验证旧 Key 不返回账户余额、新建 Key 默认开启、开启后返回 `user_quota`、关闭后立即停止披露。专用临时验证 Key 均通过 API 删除，没有修改用户余额。
- 候选和公网历史日志隐私验证：Key 历史 1000 条和普通用户面板历史 25 条隐藏渠道；管理员仍能查看真实渠道。
- Caddy 仅替换两处 YuAPI upstream。运行时配置逐项比较，IP 策略和其他服务路由保留。
- 主站、API、VIP 在源站、服务器公网和本地 Windows 公网均返回新版本。新品牌入口和旧页面资源哈希验证通过。
- 配置项、探测计划哈希和其他服务容器状态通过保留检查。
- 本地生产源码工作树已快进至 `b214c17f8`；主工作区的无关修改未参与发布。
- 生产源码工作树的两套前端构建产物已逐文件同步并验证全部 507 个发布资源哈希，避免后续后端发布重新嵌入过时界面。

切换后 221 秒复验：新容器 healthy、restart 0、OOM false；最近最多 10000 行日志的采样未发现 panic 或数据库字段错误，包含正常上游 HTTP EOF 收尾 1333 条。采样计数不是整个发布后时段的累计统计，也不代表上游所有请求均成功。

## 排空和回退

旧容器继续处理切换前请求。后台 `finish-drain.py` 等待旧入站连接数为零并持续 330 秒，再在调度任务表锁保护下确认无活动任务、租约和连接后停止旧容器。`complete-after-drain.py` 随后执行最终复验。

切换后 503 秒交接检查时，旧容器仍有最后 1 个连接，排空任务和最终复验任务继续在服务器后台运行，尚未声称旧容器已停止或历史容器已清理。新容器继续 healthy、restart 0、OOM false，日志采样未发现 panic 或字段错误；无需保持本地 SSH 连接即可完成后续安全收尾。最终完成以 `completion-verified` 和 `result.json` 为准。

只有最终复验通过，才删除更早且已停止的 `yuapi-production-stream-lifecycle-4c66dbf3b` 容器；其镜像和私有 inspect 备份保留，可重建。没有删除用户业务数据。

状态文件在私有备份目录：`switched`、`drain.log`、`drain-complete`、`completion.log`、`completion-verified`、`result.json`。

回退时先启动上一版容器并确认健康，然后在本发布目录执行 `python3 deploy.py rollback`。新增字段是可回退的增量迁移，旧版不使用该字段；不要为回退删除字段或恢复整张 Key 表。
