# 渠道重试耗时口径修正（本地验证）

日期：2026-10-14（北京时间）

后续状态：用户已批准并完成本次生产热切换，发布记录见 `2026-10-14-relay-attempt-timing-hot-cutover.md`。本文保留本地验收时的状态与验证证据。

## 范围与当前状态

- 工作树：`D:/newapi-710-yuapi/tmp/worktrees/image-api-resolution-routing-20260907`
- 分支：`codex/relay-attempt-timing-20261014`
- 基线：`1e3123a70`，已包含前次上线的 Claude 降智监测功能。
- 本次仅本地修改、验证；没有部署、热切换或操作其他项目/容器。

## 用户要求与实现口径

用户要求渠道切换、重试之前的等待不计入用户看到的耗时，也不新增等待时间记录。

- 消费日志的首字时间 `frt`、请求耗时 `use_time`，以及性能统计的首字/总耗时，统一使用最后一次实际请求尝试的起点。
- 首次尝试沿用原起点，保持不发生重试时的现有行为。
- 重试起点在选定渠道、准备计费、复位请求体之后，调用对应 relay handler 之前更新。
- `RetryParam.PrepareForRetry()` 会重置重试计数，所以根据是否已有尝试起点识别后续尝试，不依赖 `RetryIndex > 0`。
- 可重试的空流已经收到过事件时，允许新尝试重新记录首事件；旧尝试的事件不能用于新尝试的首字/生成速度统计。
- 最后一次尝试没有首事件时，日志仍使用既有不可用值 `-1000`，性能统计不产生有效首字样本。
- 不新增数据库字段、等待日志字段、前端字段或页面，不修改历史日志。
- 原始请求时间、请求接受状态、重试安全条件、usage、计费公式与退款逻辑保持现状。
- 实际客户端从发起请求到收到响应的物理等待仍存在；本次修改的是站内日志和性能统计口径。

## 验证内容

- 真实 relay 回归覆盖 GPT Responses、GPT Chat 和 Claude Messages 的流式/非流式重试，以及不重试的请求。
- 额外覆盖 GPT Chat 首次返回仅有 role 的空 SSE 后重试成功的情况，显式使用默认 `STREAM_USAGE_DRAIN_ENABLED=false` 分支。
- 用一小时前的原请求时间复现旧逻辑累计等待导致的 `3600` 秒耗时和约 `3600000` 毫秒首字，无需 sleep。
- 确定性测试：原始起点 01:00:00，最终尝试起点 01:00:20，首事件 01:00:22，完成 01:00:25。最终首字 `2000ms`、总耗时 `5000ms`、生成耗时 `3000ms`。
- 所有真实 relay 用例只生成一条消费日志，并对表达式 `p * 2 + c * 8` 精确结算 quota `18`，用户和密钥余额只扣一次。
- 复核发现的旧首事件回归先红后绿：旧实现首字显示 `-15000ms`，且 setter 不能替换旧事件；修复后两个回归通过。
- 独立只读代码复核完成，无剩余 P1/P2。

## 检查

- 定向回归通过：`go test -p 2 ./controller ./service ./relay/common ./pkg/perf_metrics -run 'TestRelayTimingUsesFinalAttemptWithoutChangingBilling|TestUsageLogFirstResponseTimeUsesFinalAttempt|TestFirstResponseTimeBelongsToCurrentAttempt|TestRelayPerformanceSampleExcludesEarlierAttempts' -count=1`。
- 编译通过：`go build -p 2 -trimpath -o D:/newapi-710-yuapi/tmp/relay-attempt-timing-20261014/new-api.exe .`。
- 最终相关模块测试全部通过：`go test -p 2 ./controller ./service ./relay/... ./pkg/perf_metrics ./types ./middleware ./router -count=1`。
- `git diff --check` 通过。

## 后续上线边界

本次没有热切换授权。后续用户确认热切换时，沿用本工作树的线上 UI 与部署流程，仅替换 YuAPI 实例；不启动 Sub2API、支付服务或无关容器。
