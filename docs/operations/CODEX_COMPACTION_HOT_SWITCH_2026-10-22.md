# Codex 长上下文保活：生产热切换

## 发布

用户确认后，于北京时间 2026-10-22 09:07–09:08 完成新实例健康检查、只读验证及切流。应用提交 `e6362878e`，版本 `e6362878e-compaction-20261022`。

- 新实例：`yuapi-production-compaction-e6362878e`，回环端口 `13166`。
- 镜像：`yuapi:production-compaction-20261022-e6362878e`。
- 镜像 ID：`sha256:8122212036fab1a3e025cca996a84de94e9b5c46df31e01621d07ea6e46537dc`。
- 回退实例：`yuapi-production-gpt-rotation-2e8fd53ee`。
- 发布目录：`/opt/newapi/releases/compaction-20261022-e6362878e/`。
- 备份目录：`/opt/newapi/backups/20261022-compaction-e6362878e/`。
- Caddy 运行配置：`/opt/edge/caddy_config/compaction-active-20261022.json`。
- 本地材料：`D:/newapi-710-yuapi/tmp/compaction-cutover-20261022/`。

## 验证

`go test ./... -count=1` 全部通过。发布包 SHA256 为 `ecb3a91de4085bf897bb64c4fe0078733909aeb8f6ab54e917cd8f18f1d4ed3a`，Linux 二进制 SHA256 为 `83ef60a765eb373ef5e2d8ec72082597e39cc8fe8166169a4e66868e71aaa043`。服务器验证包内 23 个文件，未重建前端；462 个内嵌资源逐个比对与上一版一致。前端入口仍为 `/static/js/index.8a8591b7ed.js`。

`yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 均核对新版。新实例 healthy、零重启。只替换 Caddy 运行配置内两处 YuAPI 上游，其他路由及客户端 IP 策略通过比较，Caddy 未重启。24 个其他容器的身份、启动时间、重启次数和状态与切流前一致，价格、监测计划、关键词规则和重试配置未修改。

只读探测核对 14 个 GPT 模型能力声明、外部 Key 可见的 13 个 GPT 模型、用户监测隐私、失败监测记录过滤、现有监测计划和 11 个监测范围各最多 20 轮保留规则。未进行额外付费生成。

北京时间 09:08:27 的短时被动观察看到 6 笔重试后成功结算的 GPT 请求，其中 4 笔换过渠道；没有启动致命错误，后台任务调度已启用。这只证明新版承接请求及既有轮换链路正常，不代表已经测出压缩错误率下降。

## 排空与回退

北京时间 09:09:12，旧实例仍在自然排空，入站连接从 94 降至 76；没有强制中断。后台 `finish-drain.sh` 已启动，PID 记录在备份目录 `drain-helper.pid`，输出在 `finish-drain.log`。

脚本等待旧实例入站连接归零及 330 秒连续安静期，再通过任务表围栏确认旧节点运行任务、租约和连接均为零才停止，保留为回退。随后仅删除更早且已经停止的 `yuapi-production-gpt-responses-da086e703` 容器，镜像及数据卷保留，并生成 `final-report.json` 和 `finish-drain-complete`。以上最终排空状态以服务器这些文件为准。

紧急回退入口为发布目录 `bash hot-switch.sh rollback`。回退只切换应用路由，不恢复数据库或覆盖新业务数据；旧实例已停止时，可从原镜像及备份环境恢复。
