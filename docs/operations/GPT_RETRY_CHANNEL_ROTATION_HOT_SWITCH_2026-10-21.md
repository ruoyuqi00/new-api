# GPT 同分组渠道轮换：生产热切换

## 发布身份

用户确认热切换后，于北京时间 2026-10-21 20:51–20:52 完成预检、备份、新实例健康检查和切流。应用提交 `2e8fd53ee`，版本 `2e8fd53ee-gpt-rotation-20261021`。

- 新实例：`yuapi-production-gpt-rotation-2e8fd53ee`，回环端口 `13160`。
- 镜像：`yuapi:production-gpt-rotation-20261021-2e8fd53ee`。
- 镜像 ID：`sha256:8f7806db4ca31f362239ae41da15debd34da192994c32add5eab72a88e3c571e`。
- 上一版实例：`yuapi-production-gpt-responses-da086e703`，保留作回退。
- 上一版镜像 ID：`sha256:e5e030cdbe6929775c9009f4fb032eb45eb48c649bf41ba9027d8e05cf9ccd47`。
- 发布目录：`/opt/newapi/releases/gpt-rotation-20261021-2e8fd53ee/`。
- 备份目录：`/opt/newapi/backups/20261021-gpt-rotation-2e8fd53ee/`。
- Caddy 运行配置：`/opt/edge/caddy_config/gpt-rotation-active-20261021.json`。
- 本地材料：主工作区 `tmp/gpt-channel-rotation-candidate-20261021/`。

## 产物校验

Linux 二进制 SHA256 为 `9cdda92aeb88c93a482ffeb7381ce6df40e7c1d72200d25cabc24a632edf12fd`；源码及内嵌前端归档 SHA256 为 `d22cf00291484a55aa605351eedd9688b08100f1e1c0de4f1faa634a14df06ff`；发布包 SHA256 为 `c28a50b3405eb9d48488dcca5614cba9385cd3ad378187265148ed9e7864cd76`。服务器校验了包内 24 个文件。

462 个现有前端资源与上一版逐个核对一致，没有重建前端。入口仍为 `/static/js/index.8a8591b7ed.js`，SHA256 为 `53e9aaa4c8fab9a993bcb7ae73c1e8b8b4d63b7654aec99ce87fd32b8889a4d0`。

## 切流验证

仅启动一个新主项目实例，没有运行候选服务或启动其他项目。从当时读取的 Caddy JSON 仅替换两处 YuAPI 上游，校验其他站点和客户端 IP 策略保持一致，通过热加载切流，没有重启 Caddy。

`yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 均返回新版。价格配置、监测计划和 24 个其他容器的身份、启动时间、重启次数及状态与切流前快照一致。后台重试配置仍为 5 次、120 秒，旧通用重试配置仍为 3。14 个 GPT 模型的外部 Chat/Responses 能力声明、现有用户监测权限及 9 个监测范围最多 20 轮保留规则均通过只读检查。

北京时间 20:53:50 的短时观察发现 8 笔带重试链且成功结算的 GPT 请求，其中 4 笔换过渠道，包含 `2606→2444`、`2526→2481`、`2444→2601→2444`、`2628→2635`。新版健康、零重启，未发现启动致命错误。该短窗口只用于确认轮换已实际生效，不用于声称整体错误率下降。未发起额外付费生成。

## 排空及回退

旧实例停止前等待所有入站请求结束，再保留 330 秒安静期，覆盖断流后的 usage 回收。停止时通过任务表围栏确认旧节点运行任务、持有租约及入站连接均为 0，不强制中断请求。

紧急回退入口为发布目录中的 `bash hot-switch.sh rollback`。回退只恢复应用路由，不还原数据库或覆盖新业务数据；旧实例停止后可以使用同一旧镜像和备份环境恢复。

北京时间 21:15:51 完成排空及最终核验。最后一条旧连接期间仍持续输出，因此等待其自然结束；随后完成 335 秒连续安静期。任务表围栏确认旧节点运行任务、持有租约和入站连接均为 0 后才停止，旧实例以退出码 0 停止并保留作回退。

已删除更早且原本停止的 `yuapi-production-monitor-final-artwork-83edf6ea9` 容器，仅保留当前运行实例和上一版停止实例。该操作不删除镜像或数据卷。再次核验三个域名版本、现有外部 GPT Key 的模型发现、用户监测权限、20 轮保留、前端入口校验、价格、计划和 24 个其他容器，全部通过。

最终证据保存在备份目录的 `final-report.json`、`drain-finished`、`finish-drain-complete` 和 `finish-drain.log`。本地主工作区发布材料目录同步保留最终报告与排空日志。
