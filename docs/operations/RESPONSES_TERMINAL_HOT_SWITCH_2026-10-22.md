# Responses 终态诊断：生产热切换

**当前状态：已于北京时间 22:30 回退到 `508e1d7c3-continuation-20261022`；诊断新版已安全停止，暂不重新切流。后续发现并处理的 DNS 故障及仍未解决的部分出站连接问题，见[事故记录](EGRESS_DNS_INCIDENT_2026-10-22.md)。下文保留原发布过程，不代表新版仍在线。**

北京时间 2026-10-22 22:25 前后完成切流。应用提交 `e19d56b93f5c2b8db8727d4468b59647a1b06673`，版本 `e19d56b93-outcome-20261022`。

- 新实例：`yuapi-production-outcome-e19d56b93`，回环端口 `13178`，healthy、零重启。
- 镜像：`yuapi:production-outcome-20261022-e19d56b93`。
- 镜像 ID：`sha256:71ea54aad4ea1d2ed415646499fd671a2c41dc13b738f2a1f1d39bc40061e8df`。
- 排空及回退实例：`yuapi-production-continuation-508e1d7c3`，回环端口 `13172`。
- 发布目录：`/opt/newapi/releases/outcome-20261022-e19d56b93/`。
- 备份目录：`/opt/newapi/backups/20261022-outcome-e19d56b93/`。
- Caddy 运行配置：`/opt/edge/caddy_config/outcome-active-20261022.json`。
- 本地发布材料：`D:/newapi-710-yuapi/tmp/responses-outcome-cutover-20261022/`。

本次发布[终态诊断与日志筛选](RESPONSES_TERMINAL_DIAGNOSTICS_2026-10-22.md)，不更改收费、重试、Chat 转 Responses 配置及已有 1 token 兜底行为。协议终态诊断从新版处理的请求开始记录，历史记录不回填。

## 校验与入口

服务器校验发布包内 25 个文件并构建镜像。发布包 SHA256 为 `90480c9c6fa8aedb86f3dd728f6d893f6ae02986d910e9e484a587c09f7c3f77`，Linux 二进制 SHA256 为 `9c88036fddbdd18da7f5b85b0ceafdbf42514920ff5fbab9347bf7d162df75f4`。

默认前端入口为 `/static/js/index.4f9ea5cc64.js`，SHA256 为 `c682c814e4b1c84609e30fbdb9b300df8e0e890fc42b5f47e1b5e377d29b2920`。保留 66 个旧版引用的资源，共内嵌 465 个资源文件；新旧入口均核对哈希，支持切换前已打开的页面继续加载资源。

候选实例通过健康、页面和鉴权检查后，才启动正式实例并切流。Caddy 只替换两处 YuAPI 上游；24 个其他容器、收费配置、监测计划、原始监测答案及重试预算通过比较。候选实例未承接正式流量，停止前确认没有任务、租约及入站连接，随后已删除。

三个域名 `yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 均通过本机 HTTPS 入口核对新版，并从桌面外部请求确认相同版本。VIP 的外部核验发生过连接和 TLS 超时，随后 IPv4 请求成功；不将这一次成功解释为所有网络入口问题已解决。

主机 DNS 解析超时曾阻断预检，期间尚未创建候选实例或切换正式流量。后续通过已验证证书的本机 HTTPS 入口检查 Caddy 路由，并独立从外部检查域名，没有修改主机 DNS、TLS 或客户端 IP 策略。交互式发布会话导出的 curl 函数仅为三个域名提供本机地址，不影响应用环境。

切流后对排空完成报告的两处探测进行了部署脚本调整，避免报告因主机 DNS 超时失败：能力检查使用回环应用端口，状态检查使用同域名、同证书的本机 HTTPS。调整后的 `final-report.py` SHA256 为 `c392039b6e11ed7f4891ff08efd1d90b71909d74b37604258078d861aabf3691`，与发布包原始脚本的差异仅限这两处只读探测；应用镜像和二进制未变。

验证同时确认监测每个范围最多保留 20 轮、普通用户调用失败记录隐藏、14 个 GPT 模型能力声明及 13 个外部可见 GPT 模型。没有发起付费生成，没有修改渠道或用户数据。切流初期未完成响应筛选接口已可用；抽样未见匹配记录，不据此声称 unknown 故障已消失。

## 排空与回退

后台 `finish-drain.sh` 已启动，进度在备份目录 `finish-drain.log`，进程号在 `drain-helper.pid`。记录此文时旧实例仍在完成存量请求；它不再承接新流量。脚本等待连接归零并持续安静 330 秒，再以任务围栏确认无任务、租约及入站连接后停止，保留作回退。

排空完成后只删除更早且已经停止的 `yuapi-production-compaction-e6362878e` 容器，镜像与数据卷保留。最终清理结果以备份目录 `final-report.json`、`drain-finished`、`finish-drain-complete` 为准。

紧急回退命令为发布目录 `bash hot-switch.sh rollback`；回退仅切换应用路由，不回滚业务数据库。主机 DNS 故障持续时，执行前可沿用上述三个域名的本机 HTTPS 地址核验方式。
