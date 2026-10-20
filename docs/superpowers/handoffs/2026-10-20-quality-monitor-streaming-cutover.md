# 降智监测内部流式接收 — 热切换记录

2026-10-20北京时间14:59，新版切流完成。15:05旧版本与候选均已等待流式连接归零、安全退出；随后独立复核通过，新版healthy、零重启、后台调度已启动，无fatal/schema错误。

## 应用与发布

- 提交：`5b8e624a6`，版本`5b8e624a6-quality-stream-20261020`。
- 容器：`yuapi-production-quality-stream-5b8e624a6`，私有端口13118。
- 镜像：`yuapi:production-quality-stream-20261020-5b8e624a6`；ID `sha256:4e447593036e3903491630df9b00e5a263a29701d56d619ebb1e45e8c7cae4ab`。
- Linux binary SHA256：`8548bb0334388a7d885427c1c984b242a42750aa18665411d77528a8b7344cca`。
- 最终发布包SHA256：`0edf225f61aa2da13c1f27fd2a9c68e028833e0775f6aed65f1b2027ae4bea6e`，服务器21个包内文件逐项验证通过。
- 发布目录：`/opt/newapi/releases/quality-stream-20261020-5b8e624a6/`。
- 备份目录：`/opt/newapi/backups/20261020-quality-stream-5b8e624a6/`。
- 本地证据和脚本：`D:/newapi-710-yuapi/tmp/quality-monitor-stream-cutover-20261020/`。

GPT Responses和Claude Messages监测均强制发送`stream:true`，逐事件接收并在明确成功终态后汇总答案，页面继续统一展示最终文本和SVG。首尾usage合并后沿用提供商适配器归一，思考/签名不写入可见答案。内部stream不走面向用户的流式扣费恢复，不写用户消耗记录、不扣用户额度。错误、中断及缺失终态不会自动判成功，max_tokens保留截断标记。协议、容量、取消、兼容JSON等边界见本地验证记录。

这次只替换后端，447个既有前端文件逐项对照前一版摘要完全相同；入口仍为`/static/js/index.c3957d09b9.js`，SHA256仍为`6a2107cfe6d78fa482267fbd8108825e6db681414c90373c893976e1287379d1`。品牌UI、深浅色、移动端及GPU关闭后的降级效果保持已验收版本。

计划预算和timeout设置未擅自调整；“醍醐”计划最后排查快照为64800 token、160秒，后台允许独立设置最长600秒。流式不能保证上游永不报错，也不能绕过管理员所设的总时限。

## 切流保护

沿用原先正式实例`yuapi-production-quality-retention-ac3b82b85`配置，先创建13116端口slave候选，关闭后台任务，验证后桥接到13118正式master。仅修改Caddy实时JSON中两个YuAPI upstream，三个站点域名版本校验成功，其他路由与客户IP策略全量比较不变。

备份监测计划与结果、旧实例/镜像信息、完整Caddy运行JSON、价格及计划配置快照。MySQL答案列已为LONGTEXT，本次扩容helper为no-op。候选与正式验证均有126条结果、7个组合、每组合最多20条；本次没有删除结果，保留答案ID及SHA256不变。价格、计费配置、前端主题及计划配置快照不变。

流量切走后继续等待旧实例与候选的既有流式连接归零，再通过同会话短暂锁定两个后台任务表，确认该节点无任务/租约，阻止检查与停机之间再次领取付费探测。正常退出并保留旧版本用于回滚。受保护40个其他容器逐项比较ID/启动时间/重启次数/状态，不操作Sub2API、支付及其他项目。

最终退役状态：`yuapi-production-quality-retention-ac3b82b85`与`yuapi-quality-stream-candidate-5b8e624a6`均exited、零重启；只保留新正式实例承接流量和监测调度。未中断旧实例存量长连接。

回滚脚本补充复核：从Caddy当时实时JSON修改两个YuAPI upstream，避免以初始备份覆盖后来其他配置；文件侧也只替换已校验来源。若旧实例已退出，临时回滚副本按slave启动以避免旧master迁移带来风险，API可承接请求，后台调度需要后续恢复至兼容master，不能将其当作长期完整回滚完成。

## 验证与边界

- 测试先在旧版本复现`stream:false`和SSE无法处理，修复后监测及普通渠道测试回归通过。
- 全量Go回归排除此前已在基线复现的`TestRelayTimingUsesFinalAttemptWithoutChangingBilling`后通过；不声称未排除的全量测试无条件通过。
- 本地HTTP完整任务确认GPT/Claude上游都收到`stream:true`和64800，175044字节SVG完整保存，保留20次且余额、已用额度及请求数不变。
- 本地监测页、线上候选及正式首页/登录页，桌面/手机×深浅色四组合检查通过；没有前端源码变动。
- 线上使用已有管理员/普通用户管理凭据只读验证，普通用户继续不见渠道和内部诊断字段；未创建生产测试用户/密钥，未人工提交生产付费探测。真实上游稳定性仍需正常业务探测观察。
- 应用代码和最终操作脚本分别完成独立只读复核，无未处理阻塞问题。工作树主目录的用户改动未覆盖。
