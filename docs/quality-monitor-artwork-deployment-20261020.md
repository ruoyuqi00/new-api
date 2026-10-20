# 降智监测动画与实际输出 token：生产发布记录

## 发布身份

- 应用提交：`e847de0e8`，版本 `e847de0e8-quality-artwork-20261020`。
- 正式容器：`yuapi-production-quality-artwork-e847de0e8`；仅回环端口 `13124`。
- 镜像：`yuapi:production-quality-artwork-20261020-e847de0e8`。
- 正式镜像 ID：`sha256:d2bc07f2ec2e7afdd46cfeec01047ee0740a2b4092592eabf841ebc9711aa05e`。
- 上一版：`yuapi-production-quality-stream-5b8e624a6`，镜像 ID `sha256:4e447593036e3903491630df9b00e5a263a29701d56d619ebb1e45e8c7cae4ab`。
- 发布目录：`/opt/newapi/releases/quality-artwork-20261020-e847de0e8/`。
- 备份目录：`/opt/newapi/backups/20261020-quality-artwork-e847de0e8/`。
- 本地发布产物、脚本、截图及页面验证 JSON：主工作区 `tmp/quality-monitor-artwork-cutover-20261020/`。

## 产物校验

- Linux 二进制 SHA256：`88f9903881a3569ca8e2a46947d293d0470e5fac841b763a971761a23ce67c2b`。
- 发布包 SHA256：`b2cf451791986879704c79bd3bf014e285af8a220fa12b298cc0f7c50e373397`。
- 源码与内嵌资源包 SHA256：`c14a56f1379666fba6be34fe92e2b7418dc820aca5cd7cfd9ee47bab4b0db640`。
- 当前入口脚本：`/static/js/index.3f2bcb0ca0.js`，SHA256 `78fd3fc964d9ddf23578d1497076af2c91bad039a6cda425e3a79ad0a9e846f5`。
- 449 个内嵌前端文件；上一版静态资源保留，避免旧页面加载历史分块时失败。归档内 22 个文件逐一校验通过。

## 切换与验证

北京时间 2026-10-20 16:33 正式切流。新实例先健康并通过鉴权、模型/计划筛选、历史数据与诊断字段检查，再从新读取的 Caddy 运行时 JSON 中仅替换两处 YuAPI 上游。保留客户端 IP 策略及其他站点路由，没有重启 Caddy 容器。

数据库仅针对监测结果新增 15 个可空诊断字段。迁移前备份监测表；迁移后校验 127 条原记录的回答哈希和长度一致，answer 仍为 LONGTEXT。7 个保留范围均不超过 20 条，本次清理删除数为 0。计划 3 的 64800 输出上限、high effort、160 秒超时不变。旧记录的输出用量继续为 null，不从内部额度反推。

三个域名 `yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 均核对新版本。后台及普通用户 API 权限检查通过，普通用户响应不包含渠道、路由诊断或内部管理字段。

候选与正式页面分别验证桌面/手机 × 深/浅色；复用历史结果 1374 展示鹈鹕骑车 HTML 动画，16 处 CSS 动画可运行，源码默认折叠，只显示输出 token。页面验证仅读取真实接口，客户端引导仅使用内存中的已有管理凭据，不创建生产登录会话、用户或 API Key，不发起付费探测。无页面脚本错误及横向溢出。品牌首页、登录页和无 GPU 流畅模式检查也通过。

42 个受保护的其他容器状态、价格配置及监测计划配置均与切换前快照一致。

## 旧实例排空与回滚

候选实例已在零入站连接、零任务、零任务锁条件下停止。旧生产实例等待原有入站连接自然结束，然后在 MySQL 同一会话内锁定任务表，复查没有该实例的运行任务及锁；保持围栏直至 Docker 确认退出。最后一条长请求结束后，北京时间 16:48 完成排空与最终检查。两个旧实例均为 exited，正式实例为 running/healthy/0 次重启。保留停止的容器、旧镜像与备份，没有强杀在途请求。

正式节点为 master，`SYSTEM_TASK_RUNNER_ENABLED=true`，调度启动记录为 1 条；启动或数据库迁移致命错误数为 0。回收了本任务本地预览进程和 SSH 隧道，服务器其他项目容器的身份、启动时间与重启次数快照保持一致。

发布目录的 `hot-switch.sh rollback` 是紧急回滚入口。回滚只修改新读取的运行时 JSON 中两处 YuAPI 上游，不恢复数据库、不覆盖新记录。旧实例尚在运行时可直接恢复流量；旧实例停止后则创建旧镜像的 slave 回退实例，以避免旧 master 的广泛迁移影响新结构。后一种方式只恢复 HTTP，后台计划任务暂停，必须在后续恢复版本中处理，不能视为完整调度恢复。

最终退出和健康检查证据保存在备份目录 `final-report.json`、`post-verify-time`、`drain-finished`。
