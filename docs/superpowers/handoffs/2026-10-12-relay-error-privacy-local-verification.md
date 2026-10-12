# 对外 API 错误隐藏内部路由信息

2026-10-12，Asia/Shanghai。用户确认修复对外错误携带内部组名的问题。本次仅本地修改和验证，尚未热切换。

## 原因与范围

生产仍运行 `7fe5c85a8-auth-monitor-20261009`。原渠道分配失败、无可用渠道和重试选路错误在 message 内拼接组名及内部原因；密钥分组权限/弃用检查也直接输出组名。中间件将同一文本用于 HTTP 响应与日志，未经过已有 public-error 投影。

视频等异步任务还有独立的 `TaskError` 出口：渠道选择/锁定渠道失败被转为原始 message，任务查询失败还可能带内部渠道 ID。这些路径不经过主 Relay 的公开错误转换。

## 本地修复

- `types.NewAPIError` 为 `model_not_found`、`get_channel_failed` 和 `channel:*` 默认生成公开错误投影，隐藏内部组名、渠道 ID/名称和详细诊断。普通不可用返回 `The requested model is temporarily unavailable. Please try again later.`；429 返回 `The service is busy. Please try again later.`。保留既有显式 public-error 规则、错误码、HTTP 状态与请求 ID。内部 `Error()` 和内部投影仍可供日志排查。
- 中间件统一从公开投影构造原有 JSON 错误外壳，日志继续记录原始原因。选定渠道 setup 失败保留完整错误对象，避免丢失已有公开错误信息。
- 分组无权限和分组停用分别给出不包含名称的说明，支持后端英文、简体和繁体；仍然返回原来的 403 和空错误码，不放宽任何权限。
- 异步任务最终响应复制 `TaskError` 后隐藏路由/渠道错误 message，覆盖重试、锁定渠道、池并发/租约、任务查询及携带 `NewAPIError` 的错误。原始 Error、Message、Data 和提交状态不修改，任务 code、HTTP 状态、task_id 和 submission_state 继续返回。内部日志保留原始诊断。
- 参数校验、余额不足等客户端可处理的错误继续保留具体说明。已有上游错误公开规则保持有效。

本次不修改前端、价格、计费、渠道、分组设置、数据库结构或生产容器；无需新增 UI 验收页面。

## 验证

先使用真实 SQLite 和 Gin HTTP 请求复现渠道不可用、分组无权限/停用时泄露名称；修复前回归明确失败于响应包含组名。异步任务补充六条真实错误转换到 HTTP 响应的回归，先复现泄露，再验证修复。

回归覆盖公开 OpenAI/Claude 错误、内部诊断保持、分组权限、初次选路、重试数据库失败、池并发、任务查询、源任务凭据，以及普通参数/额度提示。校验 HTTP 状态、错误码、请求 ID、任务追踪数据保持不变。

`go test -p 2 ./common ./types ./middleware ./controller ./service ./router ./relay/...`、本地 `go build -trimpath` 与 `git diff --check` 通过。只读复核发现的异步 Task 出口遗漏已补齐并复核通过，未发现剩余 P1/P2。

本地构建产物：`D:/newapi-710-yuapi/tmp/relay-error-privacy-20261012/new-api.exe`。源码分支：`codex/relay-error-privacy-20261012`，基于 `132e0ce38`；沿用原隔离工作区 `D:/newapi-710-yuapi/tmp/worktrees/image-api-resolution-routing-20260907`。

## 上线说明

此修复尚未上线。生产部署需后续批准，使用新的 YuAPI 镜像按既有候选检查、热加载切流、存量连接排空与回滚流程执行。不需要变更 Caddy、Cloudflare、支付、Sub2API 或其他项目。旧版已写入的历史日志不会被重写。
