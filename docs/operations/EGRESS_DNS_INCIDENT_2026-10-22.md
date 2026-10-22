# 2026-10-22 DNS 与部分出站连接故障

**后续状态：用户确认服务器商故障后，约 23:31 已在验证新建连接及真实生成后重新切到诊断新版。API 保持橙云，公网生成 3.60 秒成功；VIP 公网生成 5.65 秒成功。以下“当前运行状态”保留事故处理时记录，最新部署状态以[重新启用记录](RESPONSES_TERMINAL_HOT_SWITCH_2026-10-22.md)为准。**

## 当前运行状态

已回退到 `yuapi-production-continuation-508e1d7c3`，版本 `508e1d7c3-continuation-20261022`。原实例 healthy、零重启；`yuapi-production-outcome-e19d56b93` 完成连接排空和 330 秒安静期后安全停止。发布排空助手已停止，`rollback-requested` 标记保留，未继续清理旧实例。

本次不重新上线诊断新版。健康接口正常不能代表上游模型请求正常，原发布核验缺少实际调用链路的验证。

## 已确认的证据

- 旧实例日志在北京时间 22:20 已出现大量 `lookup ... on 127.0.0.11:53 ... i/o timeout`，早于约 22:25 的新版切流。22:20 只是本次样本中观察到的时间，不能据此断定故障最初发生时间。
- 旧版与新版均出现 DNS 超时；回退后问题仍在。
- 主机原来通过 Unbound 转发到 `8.8.8.8`、`1.1.1.1`。这两个解析器的 UDP/TCP DNS 查询均超时，多个公共 DNS 地址及加密 DNS 连接也不可达；本地解析曾返回 SERVFAIL。
- `74.82.42.42`、`64.6.64.6` 对同一上游域名的查询成功，返回相同 A 记录。
- 在 22:39 前恢复主机 DNS 转发后，应用容器重新能够解析域名。之后的旧版日志样本中 DNS 超时为零。
- DNS 恢复后的三分钟数据库样本有 181 笔 GPT 消耗记录，其中 177 笔输出大于 1 token 且未标记为估算。这证明已有实际模型输出，不代表所有模型或所有请求均已恢复。
- 仍然存在部分 HTTPS 出站连接超时。服务器到 GitHub、百度能成功请求；到 `1.1.1.1:443`、`162.251.162.49:443` 及另一个上游域名、OpenAI 域名的测试无法建立 TCP 连接。
- 网卡抓包观察到上述失败目标的 SYN 已发出，没有观察到对应 SYN-ACK；同次 GitHub 对照测试握手和 HTTPS 成功。失败可在宿主机独立复现，排除只在 YuAPI 业务代码内出现的故障。
- 主机 INPUT/OUTPUT 默认接受，没有发现阻断这些出站连接的主机防火墙规则；conntrack 为约 1,628/1,048,576，无表耗尽证据。
- TCP 路由探测的失败目标在机房内部三跳之后不再响应；路由器不响应探测本身不能证明故障位置，因此不据此认定具体丢包节点或认定攻击。

当前能够确认部分目标的网络路径异常，尚不能确定是机房策略、出口路由、回程路径还是目标侧丢弃。没有修改渠道、定价或手动调整用户余额。初始排查只读；后续使用站长账号的现有 Key 进行最小真实生成验证，结果见下文。

## 公网真实生成与临时缓解

后续检查区分域名入口、实际模型调用和上游新建连接，不能再用 `/api/status` 的 HTTP200 代表生成恢复。

- 公网 DNS：`api.yuaiapi.com` 为 Cloudflare 代理地址，有 Cloudflare 的 IPv6 记录；`vip.yuaiapi.com` 为 `199.231.85.194`，没有 AAAA。此次服务器 DNS 修复没有改动 Cloudflare 域名记录。
- 专享 GPT 的 10 个上游域名新建 TCP 连接均失败；两个主要上游和 API 的 Cloudflare 入口在延长为 12 秒的测试中仍未建立 TCP。
- 旧应用仍保有极少量已建立的上游连接，大量其他连接处于 SYN_SENT。这说明已有成功结算不能证明新建连接正常。继续保留旧应用及其已有连接，避免再次重启失去连接池。
- 北京时间 22:54:47，只在旧应用的网络命名空间把 `net.ipv4.tcp_syn_retries` 从 6 调整为 2，缩短无法建立的连接等待，让现有重试更快继续。宿主机仍为 6，没有重启应用、改动系统持久配置或修改已建立连接。原值位于备份目录 `tcp-syn-retries.before`，时间位于 `tcp-recovery-epoch`。此项是故障期缓解措施，不能修复机房线路，容器重建后不保留；网络恢复后可在该应用命名空间恢复原值。
- 最小生成均使用站长账号现有 Key、`专享GPT-PRO兜底`、`gpt-6.1-sol`，请求只要求输出 OK。Key 仅在验证进程内存中使用，没有打印或写入验证文件。

| 路径 | 实测结果 |
| --- | --- |
| 应用回环端口 | 2.29 秒，`response.completed`，实际输出 5 token |
| 公网 VIP | 3.63 秒，`response.completed`，实际输出 5 token |
| 公网 API，经 Cloudflare | HTTP522，20.32 秒，没有生成输出 |
| API 域名直接连接源站，保留正确 SNI 和证书验证 | 6.32 秒，`response.completed`，实际输出 5 token |

因此另有明确的 API 橙云回源故障。曾提供将 `api` 临时切为仅 DNS 的已验证方案，用户随后明确选择“api就橙云vip正常了就行”：保留 API 橙云，以 VIP 直连可用为当前恢复目标。未改动 Cloudflare，不能声称公网 API 的 522 已解决。VIP 已有端到端生成成功的证据，但不能外推所有分组、渠道或用户网络都正常。继续保留旧应用及现有连接，暂不重新发布。

本地验证脚本：`D:/newapi-710-yuapi/tmp/responses-outcome-cutover-20261022/verify-public-live.mjs`。加 `--direct-api` 仅对 API 域名连接指定源站，仍验证域名证书；默认通过公网 DNS 分别请求 API 和 VIP。不要把带有凭据的进程内存或 SSH 标准输出转储到报告。

## DNS 恢复变更与回退材料

保留 `/etc/unbound/unbound.conf.d/ioflood.conf` 的原有监听、访问控制和服务设置，只把两条转发地址改为已测试可用的 `74.82.42.42`、`64.6.64.6`。通过 `unbound-checkconf` 后 reload，并清除失败缓存。未重启 Docker 或数据库。

原文件备份：`/opt/newapi/backups/20261022-outcome-e19d56b93/ioflood.conf.before-dns-recovery`。

恢复配置：`/opt/newapi/releases/outcome-20261022-e19d56b93/ioflood-recovery.conf`。

恢复时间标记：`/opt/newapi/backups/20261022-outcome-e19d56b93/dns-recovery-epoch`。

原 DNS 目标仍不可达时，不应直接恢复原文件，否则会再次引入解析故障。

## 提交服务器商的排查说明

以下文字可提交服务器商工单；本次未代用户发送工单或其他消息。

> Our server 199.231.85.194 has selective outbound connectivity failures on October 22, 2026, observed around 14:20–14:45 UTC. Outbound DNS to 8.8.8.8 and 1.1.1.1 times out over UDP and TCP. HTTPS TCP connections to 1.1.1.1:443 and 162.251.162.49:443 also time out. Packet capture on ens1f0 shows outgoing SYN packets without corresponding SYN-ACK packets. In the same test, HTTPS to github.com at 140.82.114.4 succeeds. DNS queries to 74.82.42.42 and 64.6.64.6 succeed. The failures reproduce directly on the host, outside Docker and our application. Host INPUT/OUTPUT policies are ACCEPT and conntrack is not exhausted. Please investigate selective egress filtering, DDoS mitigation policies, upstream routing and return paths for this server. Please preserve existing inbound production connectivity during investigation.
