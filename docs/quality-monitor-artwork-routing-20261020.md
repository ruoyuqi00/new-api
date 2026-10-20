# 降智监测：动画预览、实际输出用量与提示词路由

## 范围与状态

仅涉及降智监测；普通 API 请求、价格、余额、用户消耗日志、模型输出上限不变。计划可继续配置 64800 token 上限和 high effort；上限不是实际消耗量。结果仍按计划、分组、模型、题目保留最近 20 条。

此版本以应用提交 `e847de0e8` 发布，2026-10-20 16:33（北京时间）已完成正式流量切换。线上版本为 `e847de0e8-quality-artwork-20261020`；切换后已验证三个域名及真实动画页面。部署细节见同目录 `quality-monitor-artwork-deployment-20261020.md`。

## 行为

- 展开结果即展示完整 HTML/Canvas 或 SVG 动画。普通用户不展示源码；后台源码折叠并可复制。
- 后台只展示上游实际返回的输出 token，不展示内部额度或估算金额。历史记录及上游缺少最终 usage 的结果显示不可用，不以零或本地估算代替。
- 原生 Responses / Claude SSE 和兼容 JSON 的实际用量、来源及路由诊断保存为可空字段；明确的零和缺失值分开处理。Claude `message_start` 的临时输出数不当作最终输出数。
- 监测复用普通请求的最新用户文本匹配与渠道可用性检查。每次探测都匹配规则；局部副本跳过客户次数预留，不写客户计数。目标不可用时回退普通渠道选择。后台能看到匹配及回退情况。
- 普通用户 API 返回仍采用明确字段白名单，不包含渠道、策略规则、内部错误或管理用量字段。

## 动画隔离

生成内容不进入主页面 DOM。HTML 在嵌套、不同源的 sandbox srcdoc 中运行内联脚本；外层 frame-src 阻止生成页面导航到外站，内层 CSP 阻止网络子资源和请求；禁止表单、弹窗、顶层导航与同源权限。SVG 保持禁脚本。嵌入的数据图片、HTML/body 属性、CSS/SMIL 与 Canvas 保留。

DOMPurify 将 `a<6` 一类 JS 比较当作 XML 标记而删除脚本。修复在清理期间以随机标记暂存 HTML script 文本，只在清理后仍存在的 HTML script 标签内恢复，保留原有混合 HTML/SVG 清理规则。可信引导脚本在生成脚本之前禁用 WebRTC 连接构造器。

## 已授权的线上规则修正

用户确认“鹈鹕、svg、html”为任选一词匹配后，通过正式配置接口仅修改规则 `78c69d2f-e306-4bf6-b02e-4419076730a5`：

- match_type 从 contains 改为 regex；pattern 为 `鹈鹕|svg|html`。
- 保留目标渠道 2649、原规则 ID、名称、优先级、分组/模型和客户前 5 次限制。
- 未改变全局 contains 语义，也未提交付费生成请求。
- 修改前备份：`/opt/newapi/backups/20261020-monitor-keyword-rule/073044-before.json`。
- 正式测试接口确认三种关键词分别匹配，不含关键词的“你好”不匹配。

## 验证

- `go test -p 2 ./service ./controller ./model -count=1` 通过；相关 QualityMonitor / ChannelTest / PromptRouting 回归复查通过。
- 前端 25 项监测测试、TypeScript、定向 lint、构建及 git diff 检查通过。新增文案通过脚本覆盖六种语言，i18n sync 无缺失键。
- 本地完整 SSE 夹具：GPT 与 Claude 都使用 stream:true、64800 上限；返回真实 output_tokens=2500。Claude 命中优先级低于普通渠道的指定目标，用户余额/used_quota/request_count 不变。
- Chromium：桌面/手机 × 深/浅色，Canvas 帧持续增加且实际绘制，SVG 可见；默认不挂载源码；后台可展开；无横向溢出。
- 普通用户真实 API 与手机视图验证通过，无管理字段泄露。预览禁止主页面访问、fetch、外部资源和自导航；保留内嵌图片及 body/html 属性。

本地证据与夹具脚本在主工作区 `tmp/quality-monitor-artwork-routing-20261020/`，发布证据在 `tmp/quality-monitor-artwork-cutover-20261020/`。本地夹具、旧预览和 SSH 预览隧道已在切换验证后停止。线上入口为 `https://yuaiapi.com/quality-monitor`。整个发布未启动本地 Docker，未启动或重启其他项目。
