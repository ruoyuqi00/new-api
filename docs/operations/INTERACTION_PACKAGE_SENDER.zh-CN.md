# 业务服务器：采集、身份字段剥离与成品包交付

本文只说明业务服务器如何准备数据并交给中转接收服务。最终存储目标及其凭据由中转管理员管理，业务服务器不需要配置。

## 数据边界

保存请求、模型回复中的文本字段，以及模型名、规范化接口名、时间、状态、字节数和可取得的 Token 统计。按协议顺序提取文本、合并流式片段，不复制整个原始 HTTP 请求或响应。

结构性身份字段必须通过允许清单剥离，禁止直接序列化请求上下文、数据库记录或消费日志。禁止写入：

- 原始请求 ID、上游请求 ID、任务 ID、Session；
- 用户 ID、用户名、用户归属、分组、渠道 ID；
- 客户端/代理/转发/上游 IP 字段、业务主机名、真实绝对路径；
- Authorization、Cookie、转发头、密钥、访问令牌和任意上下文元数据；
- 图片、音频、视频、文件或其他二进制载荷。

**正文文本不改写，包括里面出现的 IP、姓名、邮箱、地址或秘密。结构性字段剥离不是正文匿名化。** 数据仍属敏感内容，必须加密，不能出现在统计、清单、回执和运行日志中。事件的 `event_id` 由采集器随机生成，不能复制业务请求 ID。

## 每台机器的独立材料

管理员为每台业务服务器下发随机、持久的 `source_id`，以及本来源独立的传包客户端证书/私钥、中转地址和服务端 CA。不能用 IP、域名、主机名或这些值的哈希当来源编号，也不能复用其他来源的私钥。

中转机按客户端证书确定来源，不信任客户端随意填写的来源字段。来源与真实机器的对应关系只保存在受保护的运维清单中。

本机网关与采集器使用另一套独立 TLS 材料。采集器只取得 age 加密公钥；**解密私钥和 CA 私钥由管理员离线保管，不能下发给业务运行进程或中转机。** 解密私钥丢失后无法恢复正文。

## 账户、目录和服务

采集器与发送端共用专用账户 `interaction-capture`，便于读取和清理成品包。目录权限 `0700`、数据文件 `0600`；环境文件由 root 持有、权限 `0600`，通过 systemd `EnvironmentFile` 加载。TLS 私钥只允许对应进程读取。

提供的单元为：

```text
scripts/interaction-capture.service
scripts/interaction-package-sender.service
scripts/interaction-package-sender.timer
```

两个服务使用 systemd 创建的 `/var/lib/interaction-capture`。网关统计放在单独的 `/var/lib/capture-stats`，必须由实际网关运行账户可写。网关只挂载本地采集器 CA 和自己的客户端证书/私钥；容器挂载这些文件时使用只读权限。

## 采集器环境文件

将下面模板保存为 `/etc/new-api/interaction-capture.env` 并替换尖括号内容。起止时间必须带时区、间隔不超过 24 小时。新一轮观察使用新目录和新批次前缀，不能混入旧数据。

```ini
INTERACTION_CAPTURE_START_AT=<START_RFC3339>
INTERACTION_CAPTURE_END_AT=<END_RFC3339>
INTERACTION_CAPTURE_TIMEZONE=Asia/Shanghai
INTERACTION_CAPTURE_LISTEN=<PRIVATE_LISTEN_ADDRESS>:9443
INTERACTION_CAPTURE_ROOT_DIR=/var/lib/interaction-capture/store
INTERACTION_CAPTURE_RECIPIENT=<AGE_PUBLIC_RECIPIENT>
INTERACTION_CAPTURE_CLIENT_CA_FILE=/etc/new-api/interaction-capture/collector-ca.pem
INTERACTION_CAPTURE_SERVER_CERT_FILE=/etc/new-api/interaction-capture/collector-server.pem
INTERACTION_CAPTURE_SERVER_KEY_FILE=/etc/new-api/interaction-capture/collector-server.key
INTERACTION_CAPTURE_MAX_DISK_BYTES=21474836480
INTERACTION_CAPTURE_MIN_FREE_BYTES=2147483648
INTERACTION_PACKAGE_SOURCE_ID=<SOURCE_ID>
INTERACTION_PACKAGE_BATCH_ID=<RANDOM_RUN_PREFIX>
INTERACTION_PACKAGE_DIR=/var/lib/interaction-capture/packages
INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES=1073741824
```

按实际磁盘调整总量上限和最低剩余空间；总量还要为封包暂存预留余量。达到限制时保留已有数据、拒绝新增采集，不删除旧包，不影响正常业务回复。

采集器只监听本机或私有容器网络，必须校验客户端证书，不接入公共访问日志。窗口结束后留最多 30 分钟收尾，再生成成品包；过期重启不会延长观察时间。

## 网关接入

每个承载请求的网关实例都要配置。这里的 URL 指向**本地采集器**，不是中转机：

```ini
DEBUG=false
ENABLE_PPROF=false
INTERACTION_CAPTURE_ENABLED=true
INTERACTION_CAPTURE_START_AT=<SAME_START_RFC3339>
INTERACTION_CAPTURE_END_AT=<SAME_END_RFC3339>
INTERACTION_CAPTURE_URL=https://interaction-capture.internal:9443
INTERACTION_CAPTURE_SERVER_CA_FILE=<COLLECTOR_CA_FILE>
INTERACTION_CAPTURE_CLIENT_CERT_FILE=<GATEWAY_CLIENT_CERT_FILE>
INTERACTION_CAPTURE_CLIENT_KEY_FILE=<GATEWAY_CLIENT_KEY_FILE>
INTERACTION_CAPTURE_STATS_FILE=/var/lib/capture-stats/gateway.json
INTERACTION_CAPTURE_QUEUE_BYTES=67108864
```

主机名必须解析到实际私有监听地址，并存在于服务端证书 SAN 中。不能跳过证书验证。队列满、响应超限、不支持的协议及传送失败会记入统计，正常业务继续。

## 成品包与发送端

窗口结束后，把完整加密分片封成独立批次。每包默认最多约 512 MiB 密文内容、5,000 个分片，并严格受最终文件大小限制。每个批次有独立随机编号：

```text
<batch_id>.tar.zst.age
<batch_id>.manifest.json
```

清单包含格式版本、来源、批次、采集窗口、包名、实际密文字节数/SHA-256及分片列表。不能包含正文、业务地址、真实绝对路径或来源映射。不要手改清单或覆盖已完成包。

发送端环境文件 `/etc/new-api/interaction-package-sender.env`：

```ini
INTERACTION_PACKAGE_SOURCE_ID=<SOURCE_ID>
INTERACTION_PACKAGE_DIR=/var/lib/interaction-capture/packages
INTERACTION_PACKAGE_RELAY_URL=https://<RELAY_HOST>:8443
INTERACTION_PACKAGE_CA_FILE=/etc/new-api/interaction-package-sender/relay-ca.pem
INTERACTION_PACKAGE_CLIENT_CERT_FILE=/etc/new-api/interaction-package-sender/client.pem
INTERACTION_PACKAGE_CLIENT_KEY_FILE=/etc/new-api/interaction-package-sender/client.key
INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES=1073741824
```

安装二进制至 `/usr/local/bin`、单元至 `/etc/systemd/system`，准备好账户、目录、证书及环境文件后运行：

```sh
systemctl daemon-reload
systemctl enable --now interaction-capture.service
systemctl enable --now interaction-package-sender.timer
```

发送端先核对本地大小/SHA-256，再通过 mTLS 流式发送。中转机收到完整包后等待管理员指令。本机不发送逐条事件到中转机，不配置最终存储目标。

## 中转协议、重试与清理

| 操作 | 方法与路径 | 含义 |
| --- | --- | --- |
| 提交清单 | `POST /v1/packages` | 完整清单；同批次同校验和可重试 |
| 发送密文 | `PUT /v1/packages/<batch_id>/content` | 原样文件，携带 `Content-Length`、`X-Content-SHA256` |
| 查询状态 | `GET /v1/packages/<batch_id>` | 仅允许查询本来源批次 |

`accepted` 表示可以发送，`ready` 表示中转接收并校验完成；**只有 `confirmed` 才表示最终交付成功**。回执必须绑定来源、批次、密文 SHA-256 和大小。

校验和冲突返回 `409`，不能覆盖；容量或并发限制返回 `429`。超时、断线和临时错误保留本地包，后续重试。不能靠修改批次编号绕过错误。

确认成功后，发送端按批清理交付包、清单、成功回执和传输日志；中断后可以恢复清理。失败或未确认批次保留，不能清空共享目录。原始加密分片仍位于观察目录，管理员确认本轮全部交付后，再按明确来源、窗口和分片清单清理这些副本。

本地打包日志用于保证重启后不会重复加密。若出现 `published package artifact missing`，先让管理员核对受认证批次状态，不要改名强制重传。

## 一天统计

合并所有网关进程统计并核对在途、待发送、丢弃/失败计数及采集端总量。存在漏部署、容量拒绝、掉线未收尾或任何丢弃时，只能报告“已保存部分的精确体积”，不能宣称全天完整采集。
