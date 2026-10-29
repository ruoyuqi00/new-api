# 流式结束生命周期修复热切换

用户授权热切换后，于北京时间 **2026-10-29 14:01:19** 切换入口。

- 生产源码：`4c66dbf3b27fe894b60488cb5580ccb7e9b9eb8b`。
- 线上版本：`4c66dbf3b-stream-lifecycle-20261029`。
- 运行容器：`yuapi-production-stream-lifecycle-4c66dbf3b`，`127.0.0.1:13184 → 3000`。
- 镜像：`yuapi:production-stream-lifecycle-20261029-4c66dbf3b`。
- 旧版/回退容器：`yuapi-production-privacy-650182f63`，`127.0.0.1:13182 → 3000`。
- 发布目录：`/opt/newapi/releases/stream-lifecycle-20261029-4c66dbf3b`。
- 私有备份：`/opt/newapi/backups/20261029-stream-lifecycle-4c66dbf3b`；包含环境凭据，禁止输出或公开。
- 持久配置：`/opt/edge/Caddyfile`；活动配置 JSON：`/opt/edge/caddy_config/stream-lifecycle-active-20261029.json`。

## 验证与切换

切换前重新运行共享 recovery、扫描器、Claude、OpenAI 和 relay 回归，全部通过。构建 Linux amd64 完整可执行文件，内嵌 465 个前端资源与上一版清单逐文件一致；没有重新构建或更换品牌 UI。

收尾执行 `go test -p 2 ./... -timeout=180s` 全量检查：首次暴露一个断线回收测试的同步假设，测试在合法的 Responses 终态后还要求写入冗余 `[DONE]` 成功，可能遇到 `io.ErrClosedPipe`。仅修正该测试夹具：以 `response.completed` 结束，允许回收完成后的管道关闭，同时继续精确断言输入、输出、缓存用量和下游不再写入。该用例连续运行 10 次通过，随后全量检查通过。没有因此修改生产处理代码，线上仍是上述已验证的 `4c66dbf3b` 二进制。

二进制 SHA-256：`50f4ecd9dc9ae703e9bd10c1aa09d39dd470e7c38d503717f8e492218060deda`。

发布包 SHA-256：`74da77951499e62a1e74971577f2f817dfaf647ed4814a3536b83690973847c8`。最初一次候选包的探针脚本与清单不同步，在切换前校验阶段被阻止；重新打包并校验全部 17 个发布文件后才启动候选容器。

候选容器健康检查、版本、二进制和品牌资源校验通过后，Caddy 只切换两处 YuAPI upstream，严格比较运行时配置，没有更改其他路由、IP 策略、DNS 或 Cloudflare 设置。主站、API、VIP 在服务器源站、服务器公网和本地 Windows 公网检查均返回新版本。

普通用户历史记录隐私回归通过：API Key 历史 1,000 条、普通面板历史 25 条均不暴露渠道；管理员仍能查询同一历史请求的真实渠道。后台配置和探测计划的哈希快照、其他服务的容器状态均通过保留检查，没有发起收费探测请求。

生产源码工作树 `D:/newapi-710-yuapi/tmp/worktrees/image-api-resolution-routing-20260907` 已从 `650182f63` 快进到已发布的 `4c66dbf3b`，后续修改应基于此生产线继续。主工作区中的无关修改未参与发布。

## 初步真实流量观察

切换后 172 秒时，新容器应用日志采样记录正常 `done` 1,364 条，`eof` 37 条，`handler_stop` 4 条，真实 `client_gone` 19 条。采样中的 `scanner error: context canceled` 日志为 0，panic 为 0。日志采样最多读取最近 10,000 行，这些计数不是整个发布后时段的累计统计。

2678 渠道在切换后新发起并完成的请求 10 条，其中流式 7 条均为 `done`，7 条均保留 Anthropic 用量并有正数输出。该窗口仅验证初步运行表现，不代表所有网络取消均已消失，也不能据此推算长期故障率。

切换后 414 秒复测：2678 渠道新完成流式请求 61 条，61 条均为 `done` 并保留 Anthropic 用量和正数输出。该统计使用数据库中切换后新发起的请求，不依赖日志采样。

## 旧请求排空与回退

新请求已进入新容器。旧容器继续处理切换前请求，不强制中止流式连接。后台 `finish-drain.py` 等待旧容器入站连接数为零且持续 330 秒（覆盖后台用量回收窗口），再检查调度任务和锁，短暂持有调度表锁后停止空闲旧容器。旧容器和镜像保留用于回退。

`complete-after-drain.py` 在排空完成后执行 `deploy.py final`，再次验证三域名、资源、运行时代理配置、隐私和配置快照；仅此后清理原先更老且已停止的 `yuapi-production-outcome-e19d56b93` 容器。没有删除旧镜像或用户数据。

状态文件位于上述私有备份目录：

- `switched`：入口切换时间。
- `drain.pid` / `drain.log`：后台排空过程。
- `drain-complete`：旧容器已安全停止。
- `completion.pid` / `completion.log`：最终复验过程。
- `completion-verified` / `result.json`：最终复验完成。
- `post-check-*.json`：不含提示词和密钥的流量汇总。

如需回退，先启动并验证旧容器健康，再在本发布目录执行 `python3 deploy.py rollback`。不要直接运行更早发布目录中写死容器名的切换脚本。

## 最终收尾结果

旧容器入站连接为零并持续 333 秒后，确认旧节点活动任务和锁均为零，在调度表锁保护下停止旧容器。`drain-complete`、`completion-verified` 和 `result.json` 均已生成，最终三域名、前端、配置快照和普通用户隐私复验全部通过。

现在只运行 `yuapi-production-stream-lifecycle-4c66dbf3b`；上一版 `yuapi-production-privacy-650182f63` 已停止并保留回退，更早的已停止容器 `yuapi-production-outcome-e19d56b93` 已移除，镜像及原始部署/inspect 备份仍保留，可以重新创建，没有删除用户数据。
