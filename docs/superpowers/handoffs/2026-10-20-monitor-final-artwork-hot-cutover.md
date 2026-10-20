# 降智监测仅展示最终作品：生产热切换

状态：热切换完成。北京时间 2026-10-20 23:49 已验证新流量切至新版；候选实例于 23:54:12、旧版于 2026-10-21 00:00:27 安全停止；00:07:28 完成最终线上核验。

## 发布身份

- 应用提交：`83edf6ea9`；版本 `83edf6ea9-monitor-final-artwork-20261020`。
- 正式容器：`yuapi-production-monitor-final-artwork-83edf6ea9`；回环端口 `13148`。
- 镜像：`yuapi:production-monitor-final-artwork-20261020-83edf6ea9`。
- 镜像 ID：`sha256:7cdcbaa53f57582bd49463a6e6d5014daeec0003a75736a1bca0a5a1379721ef`。
- 上一版：`yuapi-production-gpt-retry-budget-2de245a9f`，保留用于回滚。
- 发布目录：`/opt/newapi/releases/monitor-final-artwork-20261020-83edf6ea9/`。
- 备份目录：`/opt/newapi/backups/20261020-monitor-final-artwork-83edf6ea9/`。
- 本地发布资产：`D:/newapi-710-yuapi/tmp/monitor-final-artwork-cutover-20261020/`。

## 行为与保护范围

实现及测试见[功能交接](2026-10-20-monitor-final-artwork.md)。HTML/SVG 类探测只展示选中的最终完整作品；模型未返回源码时显示缺少完整作品的占位提示。原始回复仍按原样存储，管理员源码/复制只含最终选中源码。

本次无数据库结构变更。价格、品牌主题和 GPT 重试配置保持原样（额外重试 5 次、窗口 120 秒；原全局 RetryTimes 为 3）。发布未改写监测计划；切换期间发生的一次后台问题编辑已保留，见下方审计说明。没有提交付费测试或创建生产账号、密钥。

只热替换两处 YuAPI Caddy 上游。结构比较验证其他路由和客户端 IP 策略不变；50 个其他容器的身份、启动时间、重启次数和运行状态保持一致。

## 验证与静态资源

- 发布构建、27 个发布文件及发布包哈希核验通过；独立发布脚本审查无 P1/P2。
- 二进制 SHA256：`0ba625767c416aae1e2b6024a8cace80df1d698d015868a168de86dd8a61ad75`。
- 发布包 SHA256：`cc1d2ec283c63dfd2edeb26d924dab25b25996441ba134fbe1755b441fb1137d`。
- 新版内嵌 462 个前端文件；458 个原有非首页文件保留原哈希，供旧页面继续加载。
- 新入口 `/static/js/index.8a8591b7ed.js`；SHA256 `53e9aaa4c8fab9a993bcb7ae73c1e8b8b4d63b7654aec99ce87fd32b8889a4d0`。
- 旧入口 `/static/js/index.f7819f92a0.js` 保留；SHA256 `7e6063398405db5bae67b0ddcb8211cf9f0d034251593e2152c053018c25247d`。
- 候选及正式实例的受保护接口、管理读取、公开数据隔离、历史分组范围和监测计划读取核验通过。
- 三个公开域名 `yuaiapi.com`、`api.yuaiapi.com`、`vip.yuaiapi.com` 返回新版本；主站 HTML 和新旧入口资源哈希核验通过。
- 切换前保留 153 条结果、9 个范围，每个范围最多 20 条；原始回复备份与候选启动后比较一致。
- 最终共 156 条结果、9 个范围，每个范围最多 20 条；与备份合并计算的最新 20 条 ID 精确一致，已有回复原文未改变。
- 正式实例为 master，任务执行开启，健康、重启次数零；启动及迁移致命错误零。旧版和候选均已退出，容器和镜像保留用于恢复。

## 切换期间的后台编辑

计划 3 的问题内容于北京时间 2026-10-20 23:49:45 经后台 `PUT /api/quality-monitor/plans/3` 保存成功，随后发起一次手动探测。原静态快照检查因此停止收尾确认；应用服务及实例排空均正常完成。

通过 SQL 备份重算原指纹、后台保存日志和当前数据库逐字段比较，确认只有该计划的 `questions_json` 变化，计划 1 及其他计划配置字段未变。审计门限定为该字段和本次确认的前后指纹；没有扩大允许变更范围，也没有还原或改写计划。

原始快照、发布文件及发布清单均保持原样。独立收尾脚本针对精确已审计的当前计划快照执行全部原检查，保留价格、其他容器、上游路由、版本、资源及权限验证；最终报告明确记录 `monitor-plans_unchanged=false` 并附后台编辑审计。

证据位于备份目录：`plan-change-audit.json`、`monitor-plans.before`、`monitor-plans.admin-updated`、`final-report.json`、`drain-finished`。辅助脚本为发布目录中的 `audit-admin-plan-edit.py` 与 `finalize-with-admin-edit.py`；原始发布包哈希未变。

## 排空与回滚

独立排空进程继续承接旧请求结束后的结算。入站连接持续为零达 330 秒后，取得任务表围栏，确认没有运行任务、任务锁或新入站连接才停止对应实例。重新出现连接会重置静默窗口；旧请求不被强制中断。

回滚入口：发布目录中的 `bash hot-switch.sh rollback`。仅恢复 YuAPI 流量，不恢复数据库、不覆盖用户新数据。旧版已停止时，以保留镜像启动 master 回退实例（回环端口 `13150`），并开启原有任务执行。
