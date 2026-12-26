# 视频与音频模型更新续接基线

更新时间为 2026-12-26。后续视频模型更新应以线上主实例和本文件记录的版本为准。

## 当前线上基线

- Git 提交为 `050a4c9d9a8d6dbd65c263fee8de3374163d1e08`。
- 线上镜像为 `yuapi:protocol-050a4c9d9`。
- 主网关容器为 `yuapi-main-050a4c9d9`，健康状态正常，重启次数为 0。
- Caddy 当前只把两个网关路由指向主实例。旧实例已停止，临时切换实例已停止并删除。
- `yuapi-host-audit-port-visibility` 是独立的 SSH 和 Fail2ban 审计服务，不能当成旧网关删除。
- `yuaiapi.com`、`api.yuaiapi.com` 和 `vip.yuaiapi.com` 当前都返回 `protocol-050a4c9d9`。
- 主实例环境保持 `UPDATE_TASK=true`、`SYSTEM_TASK_RUNNER_ENABLED=true`、`BATCH_UPDATE_ENABLED=false` 和 `INTERACTION_CAPTURE_ENABLED=false`。
- 当前只有主网关作为在线主实例，系统任务由它执行。线上模型更新任务和异步任务轮询最近均有成功记录。

## 当前视频与音频渠道

线上数据库在本次记录时的重点渠道如下。

| 渠道 | 类型 | 分组 | 当前用途 | 备注 |
| --- | ---: | --- | --- | --- |
| `2747` | `55` | 多模态创作、专享多模态 | 视频模型 | 约 72 个已启用模型，存在 `wan3.0-video-dynamic` 到 `wan3.0-video` 的模型映射 |
| `2758` | `1` | `MUSIC` | 音频与音乐模型 | 11 个已启用模型，直连沧元音频接口 |
| `2598` | `1` | 下游多模态、多模态创作 | 历史多模态渠道 | 当前不是可用视频主渠道，模型能力已关闭，更新前不要把它当作 2747 的替代 |

当前用于公开页面的性能历史定时器已经启用。

- `yuapi-video-history.timer`
- `yuapi-audio-history.timer`

Caddy 通过 `/pricing-video-history.json` 和 `/pricing-audio-history.json` 提供静态历史数据。它们对应 `/config/video-history`，不应改到主网关容器。

## 上游同步方式

### 视频模型

视频模型更新需要同时维护上游模型、参数契约、价格和模型广场，不能只改渠道的 `models` 字段。

1. 先读取线上渠道 2747 的实际模型列表、模型映射、渠道状态和启用能力。
2. 读取上游报价接口 `https://ai.cangyuansuanli.cn/api/pricing`。报价结果只用于生成待审的价格与参数快照，不直接覆盖线上。
3. 对照上游视频接口文档和各模型的参数限制。重点检查 `resolution`、`size`、`duration`、`aspect_ratio`、首尾帧、参考图、参考视频、参考音频、文件和网页输入之间的互斥关系。
4. 更新 Go 侧的 `pkg/cangyuanvideo/cangyuan_prices.json`。`pkg/cangyuanvideo/pricing.go` 会加载并校验模型价格、分辨率层级、时长、参考素材数量和报价表达式。
5. 更新前端模型广场的 `web/default/src/features/pricing/catalog/video-models.json` 和 `video-api.json`。这两个文件负责模型展示、参数控件、字段类型、默认值、可选项和接入示例。
6. 更新三个公开文档 `web/default/public/developer-docs/yucore-api.md`、`yucore-api.zh-TW.md` 和 `yucore-api.en.md`。视频模型表、参数示例、参考素材限制和价格单位必须同步。
7. 更新模型元数据和渠道能力。渠道 2747 的模型、模型映射、模型广场条目、模型 `abilities` 和价格层必须保持一致。删除模型前先确认没有历史任务依赖，优先停用或从新任务列表移除，历史任务仍要能查询。
8. 使用管理后台的渠道上游模型检测接口进行预览。接口是 `POST /api/channel/upstream_updates/detect` 和 `POST /api/channel/upstream_updates/detect_all`。确认新增和移除列表后，再使用 apply 接口。自动同步选项保持关闭，除非已经完成参数和价格审核。
9. 使用免费视频报价或参数校验完成验证。不能用真实付费生成代替完整校验。

历史脚本可以作为方法参考，但不能把旧临时目录当成当前基线。过去的视频目录生成流程包括 `sync-public-video-catalog.py`、`complete-video-api.py`、`publish-model-descriptions.py` 和 `publish-video-billing-details.py`。这些脚本体现了先生成本地快照、校验模型集合、更新参数目录、更新公开文档、再发布静态资源的顺序。

### 音频和音乐模型

1. 读取渠道 2758 当前模型清单和 `pkg/cangyuanmusic/catalog.json`。该目录是音频与音乐参数、单位、价格档位和示例的运行时目录。
2. 读取上游音频性能接口 `https://ai.cangyuansuanli.cn/api/perf-metrics/listings`。`web/default/scripts/sync-audio-history.py` 会校验返回格式、模型白名单、最近 24 小时窗口、请求数和成功数，然后使用临时文件原子替换输出。
3. 更新 `pkg/cangyuanmusic/catalog.json` 时必须同步检查 `pkg/cangyuanmusic/catalog.go` 的单位和渠道域名校验。音频模型的价格、时长、格式、音色和输入字段应从同一个目录生成。
4. 更新音频模型广场和相关组件。重点文件包括 `web/default/src/features/pricing/components/music-model.tsx`、`web/default/src/features/pricing/components/audio-recent-performance.tsx`、`web/default/src/features/pricing/lib/music-model.ts` 和使用日志中的音频预览组件。
5. 更新渠道 2758 的模型列表和 abilities。不要只更新性能历史 JSON，否则用户能看到旧模型但实际渠道无法调用。
6. 运行音频历史同步、模型页面检查和公开入口检查。音频历史接口异常或数据过期时应保留上一份有效文件，不能写入空目录。

## 通用模型发现接口

`controller/channel_upstream_update.go` 负责渠道级上游模型发现。它会按渠道类型选择不同的路径。

- 普通 OpenAI 兼容渠道使用 `/v1/models`。
- Gemini 使用模型列表接口并移除 `models/` 前缀。
- Ollama、Codex、xAI 和 Advanced Custom 使用各自的发现路径。
- 绑定账号池时，会先对所有启用账号做发现，再取共同模型集合，避免把只有单个账号可用的模型加入渠道。
- 检测只记录新增和移除，默认不会自动修改渠道。审核参数和价格后再 apply。

视频和音频渠道的直接上游目录属于业务目录同步，不能完全依赖通用 `/v1/models`。通用发现结果必须和视频参数目录、音频 catalog、公开模型广场、渠道 abilities 交叉验证。

## 本地验证顺序

1. 从线上主实例确认当前版本、渠道和 Caddy 路由。
2. 拉取上游报价、模型清单和性能历史，保存原始响应的哈希和时间戳。
3. 生成候选 `video-models.json`、`video-api.json`、`catalog.json`、价格快照和三份文档。
4. 检查每个公开模型都存在对应的渠道模型、参数和价格。检查删除候选没有未完成任务依赖。
5. 运行 Go 测试、视频价格测试、音频 catalog 测试、`bun run typecheck`、`bun run build:check` 和 `bun run docs:check`。
6. 在本地启动完整前端，检查模型广场、创建视频参数、参考素材限制、音频参数和浅色/深色页面。
7. 只做免费报价、模型列表和参数校验。不要用真实视频或音乐生成做线上验证。

## 后续热切换要求

1. 在当前线上版本上创建独立候选镜像，保留 `/data`、上传目录、审计目录和音频/视频历史目录。
2. 先以 `NODE_TYPE=slave`、`UPDATE_TASK=false`、`SYSTEM_TASK_RUNNER_ENABLED=false` 启动候选实例。
3. 直连候选实例检查 `/api/status`、登录页面、模型广场、视频文档、音频历史、`/v1/video/quote`、模型列表和未授权接口。
4. 生成并校验 Caddy JSON，再热切换到候选实例。不要重启 Caddy，也不要强制终止旧连接。
5. 观察旧实例连接、反向代理请求数和系统任务。旧实例没有活动请求后再停止。
6. 以唯一的 `master` 节点名启动最终主实例，确认只有一个任务调度器，再把 Caddy 从候选实例切到最终主实例。
7. 等候选实例请求排空后停止并删除候选容器。主实例必须通过公网、Caddy、静态资源、模型广场和任务调度检查。
8. 保留旧镜像、Caddy 配置快照、数据库配置快照和渠道变更前快照，确认稳定后再决定是否清理。

## 当前清理记录

- 已保留当前主实例和独立主机审计实例。
- 已保留最近一次回滚用的旧网关容器和镜像，避免新窗口开始前失去回滚路径。
- 旧的干净本地 worktree 可以清理。仍有未提交视频资料的 `cangyuan-video-2747` 和 `moon-video-alignment-20261202` 不删除，它们是当前视频更新的历史参考资料。
- 本文档以线上 `protocol-050a4c9d9` 为基线。未来窗口不要以旧的 `4756d8134`、`3061db051` 或更早发布包作为代码基线。
