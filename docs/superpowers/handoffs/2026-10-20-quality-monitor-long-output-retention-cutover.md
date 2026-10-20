# 降智监测长答案与最近20次保留规则 — 热切换记录

2026-10-20 北京时间12:52，新版完成切流；12:57完成旧实例退出后的独立线上复核。

## 线上版本与范围

- 应用提交：`ac3b82b85`，包含前置长答案提交`f263b9d94`。
- 版本：`ac3b82b85-quality-retention-20261020`。
- 运行容器：`yuapi-production-quality-retention-ac3b82b85`，私有端口13112，healthy、0次重启。
- 镜像：`yuapi:production-quality-retention-20261020-ac3b82b85`，ID `sha256:078e648d429a3f082ff78ca5dad7bb941846247284374c784c74aeb3d90a4888`。
- Linux二进制SHA256：`21c9226d94ecfc070949290df08eb656cba3de34abf1de609d774d9adcdc09e4`。
- 前端入口：`/static/js/index.c3957d09b9.js`，SHA256 `6a2107cfe6d78fa482267fbd8108825e6db681414c90373c893976e1287379d1`。

前后端允许配置128–64800输出token。GPT发送`max_output_tokens`，Claude发送`max_tokens`。答案存储上限2MiB，JSON响应信封8MiB；MySQL答案列已扩大为LONGTEXT，历史答案扩容前后逐条校验一致。现有三个计划的配置未修改，原预算仍为2048，管理员需要自行调整输出预算和超时。

每个计划按`(plan_id, group, model, question_id)`分别保留ID最新的20次结果，所有状态都计数，与渠道无关。新结果在同一事务内清理超额记录；历史积压由后台任务每批最多500行处理，全部计划暂停后仍会清理。取消30天过滤，低频计划的最近20次仍能查看。清理实际删除旧答案、SVG与对应复核信息，不操作余额、消费日志和价格。

## 备份与实际清理

服务器发布目录：`/opt/newapi/releases/quality-retention-20261020-ac3b82b85/`。

服务器备份目录：`/opt/newapi/backups/20261020-quality-retention-ac3b82b85/`。

`monitor-tables.before.sql.gz`保留监测计划和结果的事务一致备份，gzip及SHA256验证通过。清理前1357条，删除1233条，保留124条、7个独立组合，每组合最多20条。清理前后的元数据验证确认保留的是准确的最新20个ID，所有保留答案的SHA256和字节数不变。旧节点在切换过渡期追加的超额记录已被新版后台自动清理，最终复核仍为124条、每组合最多20条。

备份需要管理员受控恢复，不能直接整表覆盖当前新结果。删除释放的InnoDB页可被后续数据复用，不代表数据库文件立即向操作系统缩小。

## 切流与安全退出

Caddy使用实时JSON作为基准，只替换两个YuAPI上游；没有从Caddyfile重新适配全部站点。三个域名`yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com`版本及健康检查通过，完整运行配置比较确认其他路由、客户端IP策略未变化。

候选实例先以slave运行，后台任务关闭；管理接口、鉴权、普通用户字段隐藏通过后，经候选实例桥接到新master。保留306个已验收Default静态资产及全部Classic资产，共447个嵌入文件。

旧`yuapi-production-prompt-routing-03e82ba96`和新候选实例均等已有流式连接归零后安全退出。退出前通过同一个MySQL会话短暂锁定`system_task_locks`、`system_tasks`，确认该节点无运行任务、无拥有的租约及无HTTP连接，阻止检查和停机之间又领取付费探测；确认进程退出后才释放锁。只涉及后台任务表，未锁消费和余额表。

另发现此前遗留的同项目`yuapi-production-attempt-timing-7b6329fe3`仍以master运行，能领取共享监测任务并执行旧的64KiB截断和30天清理，影响新规则可靠性。确认没有Caddy路由、没有运行容器引用、没有HTTP连接后，也通过同一安全退出机制停止。它的容器配置和镜像信息另存`older-yuapi*.inspect.json`，镜像和容器保留。保护性比较只允许这一个明确的同项目旧worker从running变为exited，其他受保护容器的ID、启动时间、重启次数及状态逐项不变。Sub2API、支付及其他项目未启动、重启或修改。

排空操作脚本在执行期间更新，旧脚本进程在两个目标均已退出后出现读取错误。随后停止继续使用该进程，使用最终脚本独立执行`post-verify.sh`，全部检查通过；最终发布包已包含补充的安全退出和保护性比较脚本。

## 回滚限制

保留旧正式镜像、容器、配置及代理运行JSON。不能直接启动已停止的旧master：旧代码的AutoMigrate可能把LONGTEXT缩回TEXT。当前回滚脚本在旧容器已退出时使用原镜像另起slave副本，跳过迁移和后台任务，再恢复代理；此副本用于临时承接API流量，需要后续以兼容schema的master恢复后台调度。不要直接重启已停止的6天旧worker。

## 验证

- 回归先在旧实现复现，随后监测Go测试、18项Bun测试、typecheck、触及文件lint及保留版权头格式检查、生产构建通过。
- `go test -p 2 ./... -skip TestRelayTimingUsesFinalAttemptWithoutChangingBilling`通过。排除项为前一轮已在基线复现的无关计时测试，不能据此宣称未排除的全量测试全部通过。
- 本地真实HTTP调用模拟GPT与Claude上游：接收64800预算，完整保存175044字节SVG；每模型第21次结果产生后准确保留20条；账户额度、已用额度和请求次数未变。
- 本地监测页桌面/手机×深浅色验证64800保存、64801拒绝、长SVG预览通过。候选和线上品牌首页/登录页同样四种组合验证，GPU关闭时流畅模式和主题行为正常。
- 线上已有普通管理凭据只读验证：用户只看到分组，不返回渠道ID/名称、上游模型、内部错误、估算金额或私有复核备注。未在生产创建测试用户/密钥、修改计划或提交付费生成。
- 最终镜像/binary/static摘要一致；无fatal或schema错误；价格、计费配置、计划配置快照未变。独立代码和操作脚本复核无未处理阻塞问题。

本地构建、包校验、截图和发布脚本位于`D:/newapi-710-yuapi/tmp/quality-monitor-retention-cutover-20261020/`。源码使用隔离工作树，未覆盖主工作目录中的用户改动。
