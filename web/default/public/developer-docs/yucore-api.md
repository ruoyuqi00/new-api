# 视频 API 接入

创建 API Key 后，按下面的示例提交视频、查询进度并下载结果。

## 1. 配置

1. 登录主站，进入 [API Key 管理](/keys) 创建 Key。
2. 选择自己可见的多模态分组，例如 `多模态创作` 或 `下游多模态`，并允许要调用的模型。
3. 在客户端填写下面的地址和 API Key。两个地址共用同一套 API Key、模型列表、账户余额和价格；图片、视频使用 VIP 地址。

| 用途 | Base URL |
| --- | --- |
| 主站、模型查询和普通 API | `https://yuaiapi.com/v1` |
| 图片、视频和长任务 | `https://vip.yuaiapi.com/v1` |

以下为 Bash / curl 示例，适用于 macOS、Linux 或 Git Bash。把 Key 替换为自己的。

```bash
export YUAPI_API_KEY="YOUR_API_KEY"
export YUAPI_BASE_URL="https://yuaiapi.com/v1"
export YUAPI_MEDIA_BASE_URL="https://vip.yuaiapi.com/v1"
```

可选：先用 `GET /v1/models` 确认自己的 Key 能调用哪些模型。

```bash
curl "$YUAPI_BASE_URL/models" -H "Authorization: Bearer $YUAPI_API_KEY"
```

## 2. 生成视频

以 `seedance-2.0-mini` 生成 5 秒视频为例，将下面的内容保存为 `video-request.json`：

```json
{
  "model": "seedance-2.0-mini",
  "prompt": "清晨的海边木栈道，镜头缓慢向前推进，真实电影质感",
  "duration": 5,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

调用 `POST /v1/videos`。每个新视频换一个任务编号；同一任务重试使用原任务编号和原参数。

```bash
export VIDEO_REQUEST_KEY="video-order-001"

curl --fail-with-body "$YUAPI_MEDIA_BASE_URL/videos" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $VIDEO_REQUEST_KEY" \
  --data-binary @video-request.json
```

保存响应中的 `id` 或 `task_id`，这是后续查询用的原任务 ID。若错误响应带有 `data.task_id`，也直接查询这个 ID；没有 ID 时使用原编号和原参数重试。

### 2.1 按秒生成，Grok Imagine

同一模型的分辨率决定使用哪一档，示例为 480p、1 秒。

```json
{
  "model": "grok-imagine-video-1.5",
  "prompt": "A red cube on a white table",
  "duration": 1,
  "resolution": "480p"
}
```

### 2.2 按次生成，Omni Fast

Omni Fast 也支持参考图，以下示例生成约 10 秒的 720p 视频。

如果要用参考图，先将本地文件上传到视频服务可直接访问的位置，再将公网 `https://` 链接放进 `reference_image_urls` 数组。将下面的示例地址换成实际图片地址。参考视频和音频使用模型参数表列出的字段及数量上限。

```json
{
  "model": "omni-fast",
  "prompt": "A red cube on a white table",
  "aspect_ratio": "16:9",
  "reference_image_urls": ["https://example.com/reference.jpg"]
}
```

## 3. 查询和下载

将 `TASK_ID` 改为上一步返回的任务 ID，调用 `GET /v1/videos/{task_id}`；建议每 10–15 秒查询一次。

```bash
export TASK_ID="YOUR_TASK_ID"
curl "$YUAPI_MEDIA_BASE_URL/videos/$TASK_ID" \
  -H "Authorization: Bearer $YUAPI_API_KEY"
```

- `queued`、`processing`、`in_progress`、`unknown`：继续查询原任务，暂时不要重新生成。
- `completed`、`succeeded`、`success`：生成完成，可以下载。
- `failed`、`canceled`、`cancelled`：任务失败或取消，检查返回的错误信息。

完成后用 `GET /v1/videos/{task_id}/content` 下载；也支持 `HEAD` 和断点续传。

```bash
curl -L "$YUAPI_MEDIA_BASE_URL/videos/$TASK_ID/content" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  --output result.mp4
```

## 4. 计费与报价

实时价格看[模型广场](/pricing)。需要先估价时，将同一份请求发到 `POST /v1/video/quote`，不会生成视频或扣费：

```bash
curl --fail-with-body "$YUAPI_MEDIA_BASE_URL/video/quote" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  --data-binary @video-request.json
```

报价已包含适用倍率，无需再乘一次。生成时会先预留额度，Token 型号按实际用量结算并多退少补；失败任务释放预留，查询和下载不重复收费。

## 5. 在售型号与计费

按系列找到模型，打开详情的「API」页。参数表列出了必填项、允许值、默认值和素材组合限制，下面附有可复制的请求示例。价格使用模型广场的站内余额单位。

<!-- video-model-catalog:start -->

### Gemini Omni / Omni

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`gemini-omni-1.2-flash`](https://yuaiapi.com/pricing/gemini-omni-1.2-flash) | 360P / 720P / 1080P / 4K (默认 720P) | 3–15 秒 | 提示词，可选 最多 10 参考图, 最多 3 参考视频, 首帧 | `$1.188`/次 |
| [`gf1-gemini-omni-1.2-flash`](https://yuaiapi.com/pricing/gf1-gemini-omni-1.2-flash) | 360P / 720P / 1080P / 4K (默认 720P) | 3–15 秒 | 提示词，可选 最多 10 参考图, 最多 3 参考视频, 首尾帧 | `$1.188`/次 |
| [`gf1-gemini-omni-flash`](https://yuaiapi.com/pricing/gf1-gemini-omni-flash) | 720P / 1080P / 4K (默认 720P) | 3–10 秒 | 提示词，可选 最多 5 参考图, 最多 2 参考视频 | `$1.188`/次 |
| [`omni-fast`](https://yuaiapi.com/pricing/omni-fast) | 固定 720p | 约 10 秒 | 提示词，可选 最多 5 参考图, 首尾帧 | `$0.792`/次 |
| [`omni-fast-no-water`](https://yuaiapi.com/pricing/omni-fast-no-water) | 固定 720p | 约 10 秒 | 提示词，可选 最多 5 参考图, 首尾帧 | `$0.972`/次 |
| [`omni-v2v`](https://yuaiapi.com/pricing/omni-v2v) | 固定 720p | 约 10 秒 | 提示词，可选 最多 5 参考图, 最多 2 参考视频 | `$1.056`/次 |
| [`omni-v2v-no-water`](https://yuaiapi.com/pricing/omni-v2v-no-water) | 固定 720p | 约 10 秒 | 提示词，可选 最多 5 参考图, 最多 2 参考视频 | `$1.2`/次 |

### Grok Imagine

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`grok-imagine-video`](https://yuaiapi.com/pricing/grok-imagine-video) | 480p / 720p / 1080p | 1–15 秒 | 提示词，可选 最多 1 参考图, 最多 1 参考视频 | 480p `$0.096`/秒 · 720p/1080p `$0.132`/秒 |
| [`grok-imagine-video-1.5`](https://yuaiapi.com/pricing/grok-imagine-video-1.5) | 480p / 720p / 1080p | 1–15 秒 | 提示词，可选 最多 7 参考图 | 480p `$0.1392`/秒 · 720p `$0.2016`/秒 · 1080p `$0.384`/秒 |
| [`gv6-grok-imagine-video`](https://yuaiapi.com/pricing/gv6-grok-imagine-video) | 480p / 720p / 1080p | 1–15 秒 | 提示词，可选 最多 1 参考图, 最多 1 参考视频 | 480p `$0.096`/秒 · 720p `$0.144`/秒 · 1080p `$0.192`/秒 |
| [`gv6-grok-imagine-video-1.5`](https://yuaiapi.com/pricing/gv6-grok-imagine-video-1.5) | 480p / 720p / 1080p | 1–15 秒 | 提示词，可选 最多 7 参考图 | 480p `$0.096`/秒 · 720p `$0.144`/秒 · 1080p `$0.192`/秒 |

### Kling

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`kl4-kling-4.0`](https://yuaiapi.com/pricing/kl4-kling-4.0) | 720p | 5 / 6 秒 | 提示词，可选 最多 10 参考图, 首尾帧 · 必填 duration / resolution | `$0.588`/次 |
| [`kl4-kling-4.0-flash`](https://yuaiapi.com/pricing/kl4-kling-4.0-flash) | 720p | 5 / 10 / 11 秒 | 提示词，可选 最多 10 参考图, 首帧 · 必填 duration / resolution | `$0.588`/次 |
| [`kling-4.0-flash`](https://yuaiapi.com/pricing/kling-4.0-flash) | 720p | 4–10 秒 | 提示词，可选 最多 10 参考图, 最多 3 参考音频 | `$1.26`/次 |
| [`kling-4.5`](https://yuaiapi.com/pricing/kling-4.5) | 480p | 4–45 秒 | 6 张参考图或首尾帧 | 4.68/次 |
| [`kling-4.5-s`](https://yuaiapi.com/pricing/kling-4.5-s) | 480p / 1080p | 4–45 秒 | 参考图与首尾帧合计最多 2 张 | 0.264/秒 (480p) / 0.78/秒 (1080p) |

### MAGI

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`MAGI-2`](https://yuaiapi.com/pricing/MAGI-2) | 1080p | 5–30 秒 | 参考图 ≤10、参考视频 ≤3、参考音频 ≤3 | 1080p `$4.68`/次 |
| [`MAGI-2-TE`](https://yuaiapi.com/pricing/MAGI-2-TE) | 1080p | 5–28 秒 | 参考图 ≤10、参考视频 ≤5、参考音频 ≤5 | 1080p `$3.96`/次 |

### MiniMax

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`mm4-minimax-h3`](https://yuaiapi.com/pricing/mm4-minimax-h3) | 2K / 768P (默认 2K) | 5–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 | 2K `$4.56`/次 · 768p `$3.48`/次 |
| [`mm5-minimax-h3`](https://yuaiapi.com/pricing/mm5-minimax-h3) | 768P / 2K | 4–15 秒 | 参考图 ≤9、参考视频 ≤3、参考音频 ≤3、首尾帧 | 768p `$2.28`/次 · 2k `$3.48`/次 |

### Muse

Muse Video 2.0 支持文字、多模态参考或首尾帧生成 4–30 秒视频。较长视频可使用 `muse-video-60s`，最长 60 秒，支持通过 `reference_videos` 续写。例如将 20 秒视频续写至 45 秒，传入 `reference_videos: ["https://example.com/source.mp4"]` 和 `duration: 45`。时长包含源视频。

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`muse-video-2.0`](https://yuaiapi.com/pricing/muse-video-2.0) | 720p / 24 fps | 4–30 秒 | 20 图、5 视频、5 音频，支持续写 | 0.072/秒 |
| [`muse-video-60s`](https://yuaiapi.com/pricing/muse-video-60s) | 720p / 24 fps | 1–60 秒 | 4 图、1 视频、首尾帧及续写 | 2.88/次 |

### PixVerse

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`pixverse-v7-TE-s`](https://yuaiapi.com/pricing/pixverse-v7-TE-s) | 480p / 720p / 1080p / 2K (默认 720p) | 4–60 秒 | 参考图 ≤30、参考音频 ≤5；或单独使用首帧 | 480p `$0.1944`/秒 · 720p `$0.2808`/秒 · 1080p `$0.4752`/秒 · 2K `$0.8208`/秒 |

### Seedance

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`sd11-seedance-2.0`](https://yuaiapi.com/pricing/sd11-seedance-2.0) | 480p / 720p / 1080p | 4–15 秒 | 参考图 ≤9、参考视频 ≤3、参考音频 ≤3、首尾帧 | 480p `$9.48`/次 · 720p `$15.48`/次 · 1080p `$22.68`/次 |
| [`sd11-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd11-seedance-2.0-fast) | 480p / 720p | 4–15 秒 | 参考图 ≤9、参考视频 ≤3、参考音频 ≤3、首尾帧 | 480p `$5.88`/次 · 720p `$10.68`/次 |
| [`sd11-seedance-2.0-mini`](https://yuaiapi.com/pricing/sd11-seedance-2.0-mini) | 480p / 720p | 4–15 秒 | 参考图 ≤9、参考视频 ≤3、参考音频 ≤3、首尾帧 | 480p `$4.68`/次 · 720p `$6.84`/次 |
| [`sd11-seedance-2.5`](https://yuaiapi.com/pricing/sd11-seedance-2.5) | 480p / 720p / 1080p | 4–30 秒 | 参考图 ≤30、参考视频 ≤10、参考音频 ≤10、首尾帧 | 480p `$22.56`/次 · 720p `$34.56`/次 · 1080p `$46.56`/次 |
| [`sd14-seedance-2.0`](https://yuaiapi.com/pricing/sd14-seedance-2.0) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频, 首尾帧 · 必填 duration | 480p `$3.96`/次 · 720p `$6.66`/次 |
| [`sd14-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd14-seedance-2.0-fast) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频, 首尾帧 · 必填 duration | 480p `$2.7`/次 · 720p `$4.5`/次 |
| [`sd14-seedance-2.0-mini`](https://yuaiapi.com/pricing/sd14-seedance-2.0-mini) | 480p / 720p | 4–15 秒 | 参考图 ≤9、参考视频 ≤3、参考音频 ≤3、首尾帧 | 480p `$1.71`/次 · 720p `$2.88`/次 |
| [`sd14-seedance-2.5`](https://yuaiapi.com/pricing/sd14-seedance-2.5) | 480p / 720p / 1080p (默认 720p) | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 · 必填 duration | 480p `$7.74`/次 · 720p `$9.72`/次 · 1080p `$13.68`/次 |
| [`sd14-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd14-seedance-2.5-flash) | 480p / 720p (默认 480p) | 5–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考音频 · 必填 duration | 480p `$7.44`/次 · 720p `$9.18`/次 |
| [`sd14-seedance-2.5-flash-s`](https://yuaiapi.com/pricing/sd14-seedance-2.5-flash-s) | 固定 720p | 5–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考视频, 最多 5 参考音频 · 必填 duration | `$0.342`/秒 |
| [`sd14-seedance-2.5-s`](https://yuaiapi.com/pricing/sd14-seedance-2.5-s) | 480p / 720p / 1080p (默认 720p) | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 · 必填 duration | 480p `$0.414`/秒 · 720p `$0.522`/秒 · 1080p `$0.558`/秒 |
| [`sd16-seedance-2.0`](https://yuaiapi.com/pricing/sd16-seedance-2.0) | 720p | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 · 必填 duration | `$7.8`/次 |
| [`sd16-seedance-2.0-s`](https://yuaiapi.com/pricing/sd16-seedance-2.0-s) | 480p / 720p (默认 720p) | 5–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 · 必填 duration | 480p `$0.45`/秒 · 720p `$0.552`/秒 |
| [`sd16-seedance-2.5`](https://yuaiapi.com/pricing/sd16-seedance-2.5) | 720p | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 · 必填 duration | `$15.3`/次 |
| [`sd17-seedance-2.0`](https://yuaiapi.com/pricing/sd17-seedance-2.0) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 | `$4.5`/次 |
| [`sd17-seedance-2.5`](https://yuaiapi.com/pricing/sd17-seedance-2.5) | 固定 720P | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | `$9`/次 |
| [`sd17-seedance-2.5-s`](https://yuaiapi.com/pricing/sd17-seedance-2.5-s) | 480p / 720p / 1080p / 4K (默认 480p) | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | 480p `$0.45`/秒 · 720p `$0.63`/秒 · 1080p `$1.8`/秒 · 4K `$0.72`/秒 |
| [`sd23-seedance-2.0-mini-s`](https://yuaiapi.com/pricing/sd23-seedance-2.0-mini-s) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考音频 · 必填 duration / aspect_ratio | 480p `$0.144`/秒 · 720p `$0.324`/秒 |
| [`sd23-seedance-2.5`](https://yuaiapi.com/pricing/sd23-seedance-2.5) | 720p | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考音频 · 必填 duration / aspect_ratio | `$14.556`/次 |
| [`sd23-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd23-seedance-2.5-flash) | 720p | 4–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考音频 · 必填 duration / aspect_ratio | `$8.1`/次 |
| [`sd23-seedance-2.5-s`](https://yuaiapi.com/pricing/sd23-seedance-2.5-s) | 720p / 1080p / 4K (默认 720p) | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 · 必填 duration / aspect_ratio | 720p 无参考视频 `$0.576` / 有参考视频 `$1.08`/秒 · 1080p 无参考视频 `$3.6` / 有参考视频 `$7.2`/秒 · 4K 无参考视频 `$4.5` / 有参考视频 `$9`/秒 |
| [`sd26-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd26-seedance-2.5-flash) | 720p | 5–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考视频, 最多 5 参考音频 | `$9`/次 |
| [`sd26-seedance-2.5-s`](https://yuaiapi.com/pricing/sd26-seedance-2.5-s) | 480p / 720p / 1080p (默认 720p) | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频, 首尾帧 | 480p `$0.6`/秒 · 720p `$1.08`/秒 · 1080p `$2.88`/秒 |
| [`sd27-seedance-2.0`](https://yuaiapi.com/pricing/sd27-seedance-2.0) | 720p | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 · 必填 duration | `$4.68`/次 |
| [`sd27-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd27-seedance-2.0-fast) | 720p | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 · 必填 duration | `$1.56`/次 |
| [`sd27-seedance-2.5`](https://yuaiapi.com/pricing/sd27-seedance-2.5) | 720p | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 · 必填 duration | `$7.92`/次 |
| [`sd7-seedance-2.0-1080p`](https://yuaiapi.com/pricing/sd7-seedance-2.0-1080p) | 固定 1080p | 4–15 秒 | 提示词，可选 最多 5 参考图, 最多 3 参考视频, 最多 3 参考音频 | `$8.28`/次 |
| [`sd7-seedance-2.0-720p`](https://yuaiapi.com/pricing/sd7-seedance-2.0-720p) | 固定 720p | 4–15 秒 | 提示词，可选 最多 5 参考图, 最多 3 参考视频, 最多 3 参考音频 | `$5.88`/次 |
| [`sd8-seedance-2.5`](https://yuaiapi.com/pricing/sd8-seedance-2.5) | 固定 720p | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | `$8.82`/次 |
| [`sd8-seedance-2.5-s`](https://yuaiapi.com/pricing/sd8-seedance-2.5-s) | 480p / 720p / 1080p / 4K (默认 720p) | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | 480p `$0.402`/秒 · 720p `$0.576`/秒 · 1080p `$2.28`/秒 · 4K `$4.14`/秒 |
| [`seedance-2.0`](https://yuaiapi.com/pricing/seedance-2.0) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频 | 480p `$4.32`/次 · 720p `$5.52`/次 |
| [`seedance-2.0-fast`](https://yuaiapi.com/pricing/seedance-2.0-fast) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频, 首尾帧 | 480p `$3.48`/次 · 720p `$4.68`/次 |
| [`seedance-2.0-mini`](https://yuaiapi.com/pricing/seedance-2.0-mini) | 480p / 720p (默认 720p) | 4–15 秒 | 提示词，可选 最多 9 参考图, 最多 3 参考视频, 最多 3 参考音频, 首尾帧 | 480p `$2.28`/次 · 720p `$3.48`/次 |
| [`seedance-2.0-t`](https://yuaiapi.com/pricing/seedance-2.0-t) | 固定 720P | 5 / 10 / 15 秒 | 提示词，可选 最多 9 参考图 | `$1.44`/次 |
| [`seedance-2.5`](https://yuaiapi.com/pricing/seedance-2.5) | 480p / 720p (默认 720p) | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | 480p `$11.88`/次 · 720p `$15.48`/次 |
| [`seedance-2.5-flash-s`](https://yuaiapi.com/pricing/seedance-2.5-flash-s) | 720p | 4–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考视频, 最多 5 参考音频 · 必填 duration | 无参考视频 `$0.36` / 有参考视频 `$0.72`/秒 |
| [`seedance-2.5-s`](https://yuaiapi.com/pricing/seedance-2.5-s) | 480p / 720p / 1080p / 4k (默认 720p) | 4–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | 480p `$0.438`/秒 · 720p `$0.582`/秒 · 1080p `$1.35`/秒 · 4K `$3.9`/秒 |
| [`seedance-2.5-t`](https://yuaiapi.com/pricing/seedance-2.5-t) | 固定 720P | 5 / 10 / 15 秒 | 提示词，可选 最多 9 参考图 | `$1.8`/次 |
| [`seedance-2.5-TE-s`](https://yuaiapi.com/pricing/seedance-2.5-TE-s) | 1080P / 4K (默认 1080P) | 5–30 秒 | 提示词，可选 最多 30 参考图, 最多 10 参考视频, 最多 10 参考音频 | 1080p `$0.696`/秒 · 4K `$0.84`/秒 |

### Topaz

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`topaz-video-upscale`](https://yuaiapi.com/pricing/topaz-video-upscale) | 按源片和放大倍率 | 随源片 | 必填公网 HTTPS 视频 `video_url` | 低于或等于 30 fps：`$0.18` / `$0.36` / `$1.44`/秒。更高帧率：`$0.36` / `$0.72` / `$2.88`/秒。每组依次对应 ≤720p、≤1080p、>1080p |

### Vidu

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`vd1-vidu-q4`](https://yuaiapi.com/pricing/vd1-vidu-q4) | 480p / 720p / 1080p (默认 720p) | 2–16 秒 | 提示词，可选 最多 10 参考图, 最多 3 参考音频 · 必填 duration / aspect_ratio | 480p `$0.9`/次 · 720p `$1.02`/次 · 1080p `$1.14`/次 |

### Wan / HappyWan

| 模型 ID | 分辨率 / 输出 | 一次时长 | 素材前置条件 | 基础价 |
| --- | --- | --- | --- | --- |
| [`happywan-TE-s`](https://yuaiapi.com/pricing/happywan-TE-s) | 480P / 720P / 1080P (默认 1080P) | 2–45 秒 | 提示词，可选 最多 50 参考图, 最多 10 参考视频, 最多 10 参考音频, 首尾帧 · 必填 duration | 480p `$0.198`/秒 · 720p `$0.396`/秒 · 1080p `$0.684`/秒 |
| [`happywan-TE`](https://yuaiapi.com/pricing/happywan-TE) | 480P / 720P / 1080P (默认 1080P) | 3–45 秒 | 参考图 ≤50、参考视频 ≤10、参考音频 ≤10 · 必填 duration | 480p `$4.14`/次 · 720p `$7.2`/次 · 1080p `$12.78`/次 |
| [`wan3.0-TE`](https://yuaiapi.com/pricing/wan3.0-TE) | 720P / 1080P (默认 720P) | 2–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考视频, 最多 5 参考音频 | 720p `$6`/次 · 1080p `$7.2`/次 |
| [`wan3.0-video-dynamic`](https://yuaiapi.com/pricing/wan3.0-video-dynamic) | 480P / 720P / 1080P (默认 1080P) | 2–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考视频, 最多 5 参考音频, 首尾帧 | 480p `$0.2052`/秒 · 720p `$0.4104`/秒 · 1080p `$0.8208`/秒，输入和输出视频时长合计 |
| [`wan8-wan3.0-2`](https://yuaiapi.com/pricing/wan8-wan3.0-2) | 720p / 1080p (默认 720p) | 5–30 秒 | 提示词，可选 最多 10 参考图, 最多 5 参考视频, 最多 5 参考音频, 首尾帧 · 必填 duration / aspect_ratio | `$10.08`/次 |
| [`sd23-seedance-2.0`](https://yuaiapi.com/pricing/sd23-seedance-2.0) | 480p / 720p (默认 720p) | 4–15 秒 | 公网 HTTPS 参考图 URL ≤9, 公网 HTTPS 参考视频 URL ≤3, 公网 HTTPS 参考音频 URL ≤3 · 必填 duration | 480p `2.7`/次 · 720p `5.4`/次 |
| [`sd23-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd23-seedance-2.0-fast) | 720p (默认 720p) | 4–15 秒 | 公网 HTTPS 参考图 URL ≤9, 公网 HTTPS 参考视频 URL ≤3, 公网 HTTPS 参考音频 URL ≤3 · 必填 duration | `4.14`/次 + 参考视频 `0.36`/秒 |
| [`seedance-2.5-TE`](https://yuaiapi.com/pricing/seedance-2.5-TE) | 480P / 720P / 1080P / 4K (默认 720P) | 5–30 秒 | 公网 HTTPS 参考图 URL ≤30, 公网 HTTPS 参考视频 URL ≤10, 公网 HTTPS 参考音频 URL ≤10 | 480P `3.6`/次 · 720P `4.56`/次 · 1080P `17.76`/次 · 4K `23.76`/次 |
<!-- video-model-catalog:end -->

### 5.1 在售视频模型逐个说明

请使用 API Key 可见的完整模型 ID。各分组价格以模型详情页为准。

<details>
<summary>gemini-omni-1.2-flash</summary>

**适用场景** 适合文生视频、用首帧定住开场画面，或用参考图和参考视频引导生成。

**成片与参考素材** 360P / 720P / 1080P / 4K · 3–15 秒 · 参考图 ≤10 · 参考视频 ≤3 · 首帧

**计费** 按成功任务

- 首帧和参考素材二选一。
- 请省略尾帧、种子、自动画幅和参考音频。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gemini-omni-1.2-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | `16:9` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 3–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `360P` / `720P` / `1080P` / `4K` · 默认 `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "gemini-omni-1.2-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 3,
  "resolution": "360P"
}
```

</details>

<details>
<summary>gf1-gemini-omni-1.2-flash</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 360P / 720P / 1080P / 4K · 3–15 秒 · 参考图 ≤10 · 参考视频 ≤3 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 首尾帧与普通参考素材分开使用。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gf1-gemini-omni-1.2-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `auto` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 3–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`360P` / `720P` / `1080P` / `4K` · 默认 `720P` | 分辨率 |
| `seed` | `string` | 可选 | — | 随机种子 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "gf1-gemini-omni-1.2-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 3,
  "resolution": "360P"
}
```

</details>

<details>
<summary>gf1-gemini-omni-flash</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720P / 1080P / 4K · 3–10 秒 · 参考图 ≤5 · 参考视频 ≤2

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gf1-gemini-omni-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 3–10 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720P` / `1080P` / `4K` · 默认 `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 2 项 | 公网 HTTPS 参考视频 URL |

**请求 JSON**

```json
{
  "model": "gf1-gemini-omni-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 3,
  "resolution": "720P"
}
```

</details>

<details>
<summary>grok-imagine-video</summary>

**适用场景** 支持文生、单图生成和单段视频编辑。

**成片与参考素材** 480p / 720p / 1080p · 1–15 秒 · 参考图 ≤1 · 参考视频 ≤1

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `grok-imagine-video` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 画面比例 |
| `duration` | `number` | 可选 | 1–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 1 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 1 项 | 公网 HTTPS 参考视频 URL |

**请求 JSON**

```json
{
  "model": "grok-imagine-video",
  "prompt": "A red cube sits on a white table.",
  "duration": 1,
  "resolution": "480p"
}
```

</details>

<details>
<summary>grok-imagine-video-1.5</summary>

**适用场景** 用提示词生成短片，也可带最多 7 张参考图。

**成片与参考素材** 480p / 720p / 1080p · 1–15 秒 · 参考图 ≤7

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `grok-imagine-video-1.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 画面比例 |
| `duration` | `number` | 可选 | 1–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 7 项 | 公网 HTTPS 参考图 URL |

**请求 JSON**

```json
{
  "model": "grok-imagine-video-1.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 1,
  "resolution": "480p"
}
```

</details>

<details>
<summary>gv6-grok-imagine-video</summary>

**适用场景** 支持文生、单图生成和单段视频编辑。

**成片与参考素材** 480p / 720p / 1080p · 1–15 秒 · 参考图 ≤1 · 参考视频 ≤1

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gv6-grok-imagine-video` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 画面比例 |
| `duration` | `number` | 可选 | 1–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 1 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 1 项 | 公网 HTTPS 参考视频 URL |

**请求 JSON**

```json
{
  "model": "gv6-grok-imagine-video",
  "prompt": "A red cube sits on a white table.",
  "duration": 1,
  "resolution": "480p"
}
```

</details>

<details>
<summary>gv6-grok-imagine-video-1.5</summary>

**适用场景** 用提示词生成短片，也可带最多 7 张参考图。

**成片与参考素材** 480p / 720p / 1080p · 1–15 秒 · 参考图 ≤7

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gv6-grok-imagine-video-1.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 画面比例 |
| `duration` | `number` | 可选 | 1–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 7 项 | 公网 HTTPS 参考图 URL |

**请求 JSON**

```json
{
  "model": "gv6-grok-imagine-video-1.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 1,
  "resolution": "480p"
}
```

</details>

<details>
<summary>happywan-TE-s</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480P / 720P / 1080P · 2–45 秒 · 参考图 ≤50 · 参考视频 ≤10 · 参考音频 ≤10 · 首尾帧

**计费** 按秒

- 计费秒数为成片时长加上所有参考视频的总时长。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `happywan-TE-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`adaptive` / `21:9` / `16:9` / `9:16` / `1:1` / `4:3` / `3:4` · 默认 `adaptive` | 画面比例 |
| `duration` | `number` | 必填 | 2–45 · 默认 `5` | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | 默认 `true` | 生成音频 |
| `prompt_extend` | `boolean` | 可选 | 默认 `true` | 改写提示词 |
| `resolution` | `string` | 可选 | 建议值：`480P` / `720P` / `1080P` · 默认 `1080P` | 分辨率 |
| `seed` | `number` | 可选 | 0–2147483647 | 随机种子 |
| `watermark` | `boolean` | 可选 | 默认 `false` | Watermark |
| `reference_image_urls` | `string[]` | 可选 | 最多 50 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "happywan-TE-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 2,
  "resolution": "480P"
}
```

</details>

<details>
<summary>kl4-kling-4.0</summary>

**适用场景** 用提示词、参考图或首尾帧生成 720p 短片。

**成片与参考素材** 720p · 5–6 秒 · 参考图 ≤10 · 首尾帧

**计费** 按成功任务

- 首帧和尾帧须成对提供。
- 首尾帧与普通参考素材分开使用。
- 无参考图填 5 秒，有参考图填 6 秒。首尾帧与参考图二选一。
- 参考素材合计最多 10 个

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kl4-kling-4.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 45000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` | 画面比例 |
| `duration` | `number` | 必填 | `5` / `6` | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 必填 | 建议值：`720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "kl4-kling-4.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p"
}
```

</details>

<details>
<summary>kl4-kling-4.0-flash</summary>

**适用场景** 用提示词、参考图或首帧生成 720p 短片。

**成片与参考素材** 720p · 5–11 秒 · 参考图 ≤10 · 首帧

**计费** 按成功任务

- 仅支持首帧。
- 首尾帧与普通参考素材分开使用。
- 无参考图填 5 或 10 秒，有参考图填 11 秒。首帧与参考图二选一。
- 参考素材合计最多 10 个

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kl4-kling-4.0-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 45000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` | 画面比例 |
| `duration` | `number` | 必填 | `5` / `10` / `11` | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 必填 | 建议值：`720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "kl4-kling-4.0-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p"
}
```

</details>

<details>
<summary>kling-4.0-flash</summary>

**适用场景** 用提示词生成视频，可选参考音频。

**成片与参考素材** 720p · 4–10 秒 · 参考图 ≤10 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kling-4.0-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `4:3` / `3:4` | 画面比例 |
| `duration` | `number` | 可选 | 4–10 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "kling-4.0-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>

<details>
<summary>MAGI-2</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 1080p · 5–30 秒 · 参考图 ≤10 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `MAGI-2` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `integer` | 必填 | 5–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `1080p` · 默认 `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "MAGI-2",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "1080p"
}
```

</details>

<details>
<summary>pixverse-v7-TE-s</summary>

**适用场景** 用文字、参考图或音频生成，或使用首帧。

**成片与参考素材** 480p / 720p / 1080p / 2K · 4–60 秒 · 参考图 ≤30 · 参考音频 ≤5 · 首帧

**计费** 按秒


**使用注意** 首帧与参考图/参考音频互斥，不支持尾帧及参考视频。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `pixverse-v7-TE-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 10000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认: `16:9` | 画面比例 |
| `duration` | `integer` | 可选 | 4–60 · 默认: `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` / `2k` · 默认: `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | HTTPS URL | 公网 HTTPS 首帧图片 URL |

**请求 JSON**

```json
{
  "model": "pixverse-v7-TE-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p"
}
```

</details>

<details>
<summary>happywan-TE</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480P / 720P / 1080P · 3–45 秒 · 参考图 ≤50 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务


**使用注意** 不支持首尾帧。 2026 年 12 月 18 日库存提示：480P、4–20 秒有货，其他规格可能暂时无库存。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `happywan-TE` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 25000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认: `16:9` | 画面比例 |
| `duration` | `integer` | 必填 | 3–45 · 默认: `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480P` / `720P` / `1080P` · 默认: `1080P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 50 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "happywan-TE",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480P"
}
```

</details>

<details>
<summary>MAGI-2-TE</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 1080p · 5–28 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5

**计费** 按成功任务


**使用注意** 不支持首尾帧。 单个参考素材文件最多 100 MiB。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `MAGI-2-TE` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认: `16:9` | 画面比例 |
| `duration` | `integer` | 可选 | 5–28 · 默认: `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `1080p` · 默认: `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "MAGI-2-TE",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "1080p"
}
```

</details>

<details>
<summary>mm4-minimax-h3</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 2K / 768P · 5–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `mm4-minimax-h3` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 5–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`2K` / `768P` · 默认 `2K` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "mm4-minimax-h3",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "768P"
}
```

</details>

<details>
<summary>mm5-minimax-h3</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 768P / 2K · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 使用尾帧时必须同时传入首帧。首尾帧与参考素材互斥。传入首帧时省略 aspect_ratio。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `mm5-minimax-h3` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`adaptive` / `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `adaptive` | 画面比例 传入首帧时省略 aspect_ratio。 |
| `duration` | `integer` | 可选 | 4–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `768P` / `2K` · 默认 `768P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "mm5-minimax-h3",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "768P"
}
```

</details>

<details>
<summary>omni-fast</summary>

**适用场景** 用提示词、参考图或成对的首尾帧生成短片。

**成片与参考素材** 720p · 约 10 秒 · 参考图 ≤5 · 首尾帧

**计费** 按成功任务

- 首帧和尾帧须成对提供。
- 首尾帧与普通参考素材分开使用。
- 输出分辨率固定为 720p。
- 每次固定输出 720p、约 10 秒的成片。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-fast` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 | 输出时长，单位为秒 每次固定输出 720p、约 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "omni-fast",
  "prompt": "A red cube sits on a white table."
}
```

</details>

<details>
<summary>omni-fast-no-water</summary>

**适用场景** 用提示词、参考图或成对的首尾帧生成短片。

**成片与参考素材** 720p · 约 10 秒 · 参考图 ≤5 · 首尾帧

**计费** 按成功任务

- 首帧和尾帧须成对提供。
- 首尾帧与普通参考素材分开使用。
- 输出分辨率固定为 720p。
- 每次固定输出 720p、约 10 秒的成片。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-fast-no-water` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 | 输出时长，单位为秒 每次固定输出 720p、约 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "omni-fast-no-water",
  "prompt": "A red cube sits on a white table."
}
```

</details>

<details>
<summary>omni-v2v</summary>

**适用场景** 用已有视频做参考，生成 720p 短片。

**成片与参考素材** 720p · 约 10 秒 · 参考图 ≤5 · 参考视频 ≤2

**计费** 按成功任务

- 须提供参考素材。编辑时还须传参考图。
- 输出分辨率固定为 720p。
- 每次固定输出 720p、约 10 秒的成片。
- 参考图和视频每个最多 8 MB，且不超过 1080p。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-v2v` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 | 输出时长，单位为秒 每次固定输出 720p、约 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL 编辑请求需要提供参考图。 |
| `reference_videos` | `string[]` | 可选 | 最多 2 项 | 公网 HTTPS 参考视频 URL |

**请求 JSON**

```json
{
  "model": "omni-v2v",
  "prompt": "A red cube sits on a white table.",
  "reference_image_urls": [
    "https://example.com/reference.png"
  ]
}
```

</details>

<details>
<summary>omni-v2v-no-water</summary>

**适用场景** 用已有视频做参考，生成 720p 短片。

**成片与参考素材** 720p · 约 10 秒 · 参考图 ≤5 · 参考视频 ≤2

**计费** 按成功任务

- 须提供参考素材。编辑时还须传参考图。
- 输出分辨率固定为 720p。
- 每次固定输出 720p、约 10 秒的成片。
- 参考图和视频每个最多 8 MB，且不超过 1080p。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-v2v-no-water` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 | 输出时长，单位为秒 每次固定输出 720p、约 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL 编辑请求需要提供参考图。 |
| `reference_videos` | `string[]` | 可选 | 最多 2 项 | 公网 HTTPS 参考视频 URL |

**请求 JSON**

```json
{
  "model": "omni-v2v-no-water",
  "prompt": "A red cube sits on a white table.",
  "reference_image_urls": [
    "https://example.com/reference.png"
  ]
}
```

</details>

<details>
<summary>sd11-seedance-2.0</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p / 1080p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 使用尾帧时必须同时传入首帧。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 画面比例 |
| `duration` | `integer` | 可选 | 4–15 | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` · 默认 `480p` | 分辨率 |
| `seed` | `integer` | 可选 | — | 随机种子 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd11-seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd11-seedance-2.0-fast</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 使用尾帧时必须同时传入首帧。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.0-fast` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 画面比例 |
| `duration` | `integer` | 可选 | 4–15 | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认 `480p` | 分辨率 |
| `seed` | `integer` | 可选 | — | 随机种子 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd11-seedance-2.0-fast",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd11-seedance-2.0-mini</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 使用尾帧时必须同时传入首帧。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.0-mini` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 画面比例 |
| `duration` | `integer` | 可选 | 4–15 | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认 `480p` | 分辨率 |
| `seed` | `integer` | 可选 | — | 随机种子 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd11-seedance-2.0-mini",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd11-seedance-2.5</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p / 1080p · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10 · 首尾帧

**计费** 按成功任务

- 使用尾帧时必须同时传入首帧。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 画面比例 |
| `duration` | `integer` | 可选 | 4–30 | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` · 默认 `480p` | 分辨率 |
| `seed` | `integer` | 可选 | — | 随机种子 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd11-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd14-seedance-2.0</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 首尾帧与普通参考素材分开使用。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd14-seedance-2.0-fast</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 首尾帧与普通参考素材分开使用。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.0-fast` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.0-fast",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd14-seedance-2.0-mini</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须有首帧。首尾帧与参考素材二选一。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.0-mini` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默认 `16:9` | 画面比例 |
| `duration` | `integer` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.0-mini",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p"
}
```

</details>

<details>
<summary>sd14-seedance-2.5</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p / 1080p · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 5–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd14-seedance-2.5-flash</summary>

**适用场景** 用提示词生成视频，可选参考音频。

**成片与参考素材** 480p / 720p · 5–30 秒 · 参考图 ≤10 · 参考音频 ≤5

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 5–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.5-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd14-seedance-2.5-flash-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 5–30 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5

**计费** 按秒

- 输出分辨率固定为 720p。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5-flash-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 5–30 | 输出时长，单位为秒 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.5-flash-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5
}
```

</details>

<details>
<summary>sd14-seedance-2.5-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p / 1080p · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 5–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd14-seedance-2.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd16-seedance-2.0</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd16-seedance-2.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd16-seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>

<details>
<summary>sd16-seedance-2.0-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p · 5–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd16-seedance-2.0-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 5–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd16-seedance-2.0-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd16-seedance-2.5</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd16-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd16-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>


<details>
<summary>sd17-seedance-2.0</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd17-seedance-2.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd17-seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd17-seedance-2.5</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720P · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd17-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | 5–30 · 默认 `5` | 输出时长，单位为秒 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |
| `resolution` | `string` | 可选 | `720P` | 分辨率 |

**请求 JSON**

```json
{
  "model": "sd17-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 5
}
```

</details>

<details>
<summary>sd17-seedance-2.5-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p / 1080p / 4K · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd17-seedance-2.5-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `21:9` / `3:4` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 5–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` / `4K` · 默认 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd17-seedance-2.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd23-seedance-2.0-mini-s</summary>

**适用场景** 用提示词生成视频，可选参考音频。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考音频 ≤3

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.0-mini-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | 建议值：`16:9` / `9:16` / `4:3` / `1:1` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd23-seedance-2.0-mini-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p",
  "aspect_ratio": "16:9"
}
```

</details>

<details>
<summary>sd23-seedance-2.5</summary>

**适用场景** 用提示词生成视频，可选参考音频。

**成片与参考素材** 720p · 5–30 秒 · 参考图 ≤30 · 参考音频 ≤10

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | 建议值：`16:9` / `9:16` / `4:3` / `3:4` / `21:9` / `1:1` | 画面比例 |
| `duration` | `number` | 必填 | 5–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd23-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

</details>

<details>
<summary>sd23-seedance-2.5-flash</summary>

**适用场景** 用提示词生成视频，可选参考音频。

**成片与参考素材** 720p · 4–30 秒 · 参考图 ≤10 · 参考音频 ≤5

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.5-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | 建议值：`16:9` / `9:16` / `4:3` / `3:4` / `21:9` / `1:1` | 画面比例 |
| `duration` | `number` | 必填 | 4–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd23-seedance-2.5-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

</details>

<details>
<summary>sd23-seedance-2.5-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p / 1080p / 4K · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.5-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` / `1080p` / `4K` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd23-seedance-2.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

</details>

<details>
<summary>sd26-seedance-2.5-flash</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 5–30 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd26-seedance-2.5-flash` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `4:3` / `1:1` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 可选 | 5–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd26-seedance-2.5-flash",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p"
}
```

</details>

<details>
<summary>sd26-seedance-2.5-s</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p / 1080p · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10 · 首尾帧

**计费** 按秒

- 首帧和尾帧须成对提供。
- 首尾帧与普通参考素材分开使用。
- 部分线路会限制 1080p、画幅或首尾帧。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd26-seedance-2.5-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–30 · 默认 `4` | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "sd26-seedance-2.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>sd27-seedance-2.0</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd27-seedance-2.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd27-seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>

<details>
<summary>sd27-seedance-2.0-fast</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd27-seedance-2.0-fast` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd27-seedance-2.0-fast",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>

<details>
<summary>sd27-seedance-2.5</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd27-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd27-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>

<details>
<summary>sd7-seedance-2.0-1080p</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 1080p · 4–15 秒 · 参考图 ≤5 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务

- 参考素材合计最多 11 个

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd7-seedance-2.0-1080p` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `resolution` | `string` | 可选 | `1080p` | 分辨率 |

**请求 JSON**

```json
{
  "model": "sd7-seedance-2.0-1080p",
  "prompt": "A red cube sits on a white table.",
  "duration": 4
}
```

</details>

<details>
<summary>sd7-seedance-2.0-720p</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–15 秒 · 参考图 ≤5 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务

- 参考素材合计最多 11 个

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd7-seedance-2.0-720p` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 | 输出时长，单位为秒 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `reference_image_urls` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `resolution` | `string` | 可选 | `720p` | 分辨率 |

**请求 JSON**

```json
{
  "model": "sd7-seedance-2.0-720p",
  "prompt": "A red cube sits on a white table.",
  "duration": 4
}
```

</details>

<details>
<summary>sd8-seedance-2.5</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务

- 输出分辨率固定为 720p。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd8-seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 5–30 · 默认 `30` | 输出时长，单位为秒 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd8-seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 5
}
```

</details>

<details>
<summary>sd8-seedance-2.5-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p / 1080p / 4K · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按秒

- 参考素材合计最多 50 个

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd8-seedance-2.5-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` / `4K` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "sd8-seedance-2.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>seedance-2.0</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>seedance-2.0-fast</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 首尾帧与普通参考素材分开使用。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0-fast` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "seedance-2.0-fast",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>seedance-2.0-mini</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 首尾帧与普通参考素材分开使用。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0-mini` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–15 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "seedance-2.0-mini",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>seedance-2.0-t</summary>

**适用场景** 用文字生成，或通过参考图控制画面。

**成片与参考素材** 720P · 5–15 秒 · 参考图 ≤9

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0-t` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | `5` / `10` / `15` · 默认 `5` | 输出时长，单位为秒 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `resolution` | `string` | 可选 | `720P` | 分辨率 |

**请求 JSON**

```json
{
  "model": "seedance-2.0-t",
  "prompt": "A red cube sits on a white table.",
  "duration": 5
}
```

</details>

<details>
<summary>seedance-2.5</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默认 `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 4–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "seedance-2.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>


<details>
<summary>seedance-2.5-flash-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720p · 4–30 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-flash-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 4–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "seedance-2.5-flash-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p"
}
```

</details>

<details>
<summary>seedance-2.5-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 480p / 720p / 1080p / 4k · 4–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按秒

- 参考素材合计最多 50 个

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `duration` | `number` | 可选 | 4–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` / `1080p` / `4k` · 默认 `720p` | 分辨率 |
| `aspect_ratio` | `string` | 可选 | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |

**请求 JSON**

```json
{
  "model": "seedance-2.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p"
}
```

</details>

<details>
<summary>seedance-2.5-t</summary>

**适用场景** 用文字生成，或通过参考图控制画面。

**成片与参考素材** 720P · 5–15 秒 · 参考图 ≤9

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-t` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 可选 | `5` / `10` / `15` · 默认 `5` | 输出时长，单位为秒 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `resolution` | `string` | 可选 | `720P` | 分辨率 |

**请求 JSON**

```json
{
  "model": "seedance-2.5-t",
  "prompt": "A red cube sits on a white table.",
  "duration": 5
}
```

</details>

<details>
<summary>seedance-2.5-TE-s</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 1080P / 4K · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**计费** 按秒


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-TE-s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` | 画面比例 |
| `duration` | `number` | 可选 | 5–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`1080P` / `4K` · 默认 `1080P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "seedance-2.5-TE-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "1080P"
}
```

</details>

<details>
<summary>topaz-video-upscale</summary>

**适用场景** 放大已有视频或提高帧率。

**成片与参考素材** 随源视频时长

**计费** 按视频秒数计费，单价随输出分辨率和目标帧率变化

- 提供公网 HTTPS 视频，放大倍率和目标帧率用字符串。输出时长与源视频一致。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `topaz-video-upscale` | 填写本页显示的模型 ID。 |
| `target_fps` | `string` | 可选 | 建议值：`source` / `24` / `25` / `30` / `48` / `50` / `60` · 默认 `source` | 成片帧率 |
| `topaz_model` | `string` | 可选 | 建议值：`Proteus` / `Artemis HQ` / `Artemis MQ` / `Artemis LQ` / `Gaia HQ` / `Gaia CG` / `Nyx` / `Nyx Fast` / `Nyx XL` / `Nyx HF` · 默认 `Proteus` | 放大模型 |
| `upscale_factor` | `string` | 可选 | 建议值：`1` / `2` / `3` / `4` · 默认 `2` | 放大倍率 |
| `video_url` | `string` | 必填 | — | 源视频的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "topaz-video-upscale",
  "video_url": "https://example.com/source.mp4",
  "target_fps": "30",
  "upscale_factor": "1"
}
```

</details>

<details>
<summary>vd1-vidu-q4</summary>

**适用场景** 将参考图生成视频，可附带参考音频。

**成片与参考素材** 480p / 720p / 1080p · 2–16 秒 · 参考图 ≤10 · 参考音频 ≤3

**计费** 按成功任务

- 须提供参考素材。编辑时还须传参考图。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `vd1-vidu-q4` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画面比例 |
| `duration` | `number` | 必填 | 2–16 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`480p` / `720p` / `1080p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "vd1-vidu-q4",
  "prompt": "A red cube sits on a white table.",
  "duration": 2,
  "resolution": "480p",
  "aspect_ratio": "16:9"
}
```

</details>

<details>
<summary>wan3.0-TE</summary>

**适用场景** 用提示词生成，或用参考视频引导成片。

**成片与参考素材** 720P / 1080P · 2–30 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5

**计费** 按成功任务


| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `wan3.0-TE` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `adaptive` | 画面比例 |
| `duration` | `number` | 可选 | 2–30 · 默认 `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720P` / `1080P` · 默认 `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |

**请求 JSON**

```json
{
  "model": "wan3.0-TE",
  "prompt": "A red cube sits on a white table.",
  "duration": 2,
  "resolution": "720P"
}
```

</details>

<details>
<summary>wan3.0-video-dynamic</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 480P / 720P / 1080P · 2–30 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5 · 首尾帧

**计费** 按秒

- 计费秒数为成片时长加上所有参考视频的总时长。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `wan3.0-video-dynamic` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | 建议值：`adaptive` / `21:9` / `16:9` / `9:16` / `1:1` / `4:3` / `3:4` · 默认 `adaptive` | 画面比例 |
| `duration` | `number` | 可选 | 2–30 · 默认 `5` | 输出时长，单位为秒 |
| `file_url` | `string` | 可选 | — | 文件的公网 HTTPS URL 需要设置 prompt_extend=true。 |
| `generate_audio` | `boolean` | 可选 | — | 生成音频 |
| `link_url` | `string` | 可选 | — | 网页的公网 HTTPS URL 需要设置 prompt_extend=true。 |
| `prompt_extend` | `boolean` | 可选 | 默认 `true` | 改写提示词 |
| `resolution` | `string` | 可选 | 建议值：`480P` / `720P` / `1080P` · 默认 `1080P` | 分辨率 |
| `seed` | `number` | 可选 | -1–2147483647 | 随机种子 |
| `watermark` | `boolean` | 可选 | 默认 `false` | Watermark |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "wan3.0-video-dynamic",
  "prompt": "A red cube sits on a white table.",
  "duration": 2,
  "resolution": "480P"
}
```

</details>

<details>
<summary>wan8-wan3.0-2</summary>

**适用场景** 支持文生，也可用首尾帧控制镜头起止。

**成片与参考素材** 720p / 1080p · 5–30 秒 · 参考图 ≤10 · 参考视频 ≤5 · 参考音频 ≤5 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 首尾帧与普通参考素材分开使用。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `wan8-wan3.0-2` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | 建议值：`16:9` / `9:16` / `1:1` | 画面比例 |
| `duration` | `number` | 必填 | 5–30 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | 建议值：`720p` / `1080p` · 默认 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 5 项 | 公网 HTTPS 参考音频 URL |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "wan8-wan3.0-2",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

</details>

<details>
<summary>kling-4.5</summary>

480p，4–45 秒，默认 5 秒；最多 6 张参考图、支持首尾帧。

**计费** 4.68 / 次

- 尾帧需要搭配首帧。
- 仅支持 480p，最多 6 张参考图，不支持参考视频或音频。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kling-4.5` | 模型 ID |
| `prompt` | `string` | 必填 | — | 提示词 |
| `duration` | `number` | 可选 | 4–45 · 默认 `5` | 成片时长（秒） |
| `aspect_ratio` | `string` | 可选 | `16:9` / `9:16` / `1:1` · 默认 `16:9` | 画幅 |
| `resolution` | `string` | 可选 | `480p` · 默认 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | ≤6 | 公网 HTTPS 参考图地址 |
| `first_image_url` | `string` | 可选 | — | 公网 HTTPS 首帧地址 |
| `last_image_url` | `string` | 可选 | — | 公网 HTTPS 尾帧地址 |

**请求 JSON**

```json
{
  "model": "kling-4.5",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>kling-4.5-s</summary>

480p / 1080p，4–45 秒，默认 5 秒；参考图与首尾帧合计最多 2 张。

**计费** 480p 0.264 / 秒，1080p 0.78 / 秒

- 尾帧需要搭配首帧。
- 参考图和首尾帧合计最多 2 张。参考图第一张作为首帧，第二张作为尾帧。不支持参考视频和音频。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kling-4.5-s` | 模型 ID |
| `prompt` | `string` | 必填 | — | 提示词 |
| `duration` | `number` | 可选 | 4–45 · 默认 `5` | 成片时长（秒） |
| `aspect_ratio` | `string` | 可选 | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` · 默认 `16:9` | 画幅 |
| `resolution` | `string` | 可选 | `480p` / `1080p` · 默认 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | ≤2 | 公网 HTTPS 参考图地址 |
| `first_image_url` | `string` | 可选 | — | 公网 HTTPS 首帧地址 |
| `last_image_url` | `string` | 可选 | — | 公网 HTTPS 尾帧地址 |

**请求 JSON**

```json
{
  "model": "kling-4.5-s",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "480p"
}
```

</details>

<details>
<summary>muse-video-2.0</summary>

原生 720p、24fps、有声，4–30 秒，默认 4 秒；最多 20 图、5 视频、5 音频，支持视频续写。

**计费** 0.072 / 秒

- 尾帧需要搭配首帧。
- 原生 720p、24 帧/秒、有声输出，无需传 resolution。
- 提示词可通过 @Image1、@Video1、@Audio1 绑定素材。首尾帧可与多模态参考同时使用。
- 通过 previous_video 传入前序视频的公网 HTTPS 地址续写视频。
- 写实暴力、枪械或爆炸内容可能导致生成失败。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `muse-video-2.0` | 模型 ID |
| `prompt` | `string` | 必填 | — | 提示词 |
| `duration` | `number` | 可选 | 4–30 · 默认 `4` | 成片时长（秒） |
| `aspect_ratio` | `string` | 可选 | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 画幅 |
| `reference_image_urls` | `string[]` | 可选 | ≤20 | 公网 HTTPS 参考图地址 |
| `reference_videos` | `string[]` | 可选 | ≤5 | 公网 HTTPS 参考视频地址 |
| `reference_audios` | `string[]` | 可选 | ≤5 | 公网 HTTPS 参考音频地址 |
| `previous_video` | `string` | 可选 | — | 公网 HTTPS 前序视频地址，用于续写 |
| `camera_movement` | `string` | 可选 | `pan_left` / `zoom_in` / `orbit` / `tracking_shot` / `static` | 自由文本运镜说明 |
| `custom_skill` | `string` | 可选 | — | 自定义调度说明 |
| `custom_style` | `string` | 可选 | — | 自定义画风说明 |
| `mute_voice` | `boolean` | 可选 | 默认 `false` | true 时人物静音，保留环境音和音乐 |
| `negative_prompt` | `string` | 可选 | — | 负面提示词 |
| `seed` | `integer` | 可选 | — | 整数随机种子 |
| `skill_preset` | `string` | 可选 | — | 逗号分隔多个运镜技能，none 禁用 |
| `style` | `string` | 可选 | — | 自由文本风格 |
| `style_preset` | `string` | 可选 | `cinematic_realistic` / `2d_anime` / `3d_xianxia` / `american_comic` / `cyberpunk_neon` / `cyberpunk_noir` / `dark_ink_wuxia` / `ecommerce_ugc` / `none` | 画风预设，支持别名 |
| `first_image_url` | `string` | 可选 | — | 公网 HTTPS 首帧地址 |
| `last_image_url` | `string` | 可选 | — | 公网 HTTPS 尾帧地址 |

**请求 JSON**

```json
{
  "model": "muse-video-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4
}
```

</details>


<details>
<summary>muse-video-60s</summary>

**适用场景** 生成不超过 60 秒的有声视频，或从短视频末尾续写。输出为 720p、24 帧/秒。

**成片与参考素材** 720p · 1–60 秒 · 参考图 ≤4 · 参考视频 ≤1 · 首尾帧

**计费** 按成功任务

- 传尾帧时必须同时传首帧。
- 续写需提供一段公网 MP4，成片总时长须比源片至少多 1 秒。

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `muse-video-60s` | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 写清主体、动作、光线和镜头。支持中文和英文提示词。 |
| `aspect_ratio` | `string` | 可选 | 建议值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` | 横屏用 16:9，竖屏用 9:16，方形用 1:1。成片为 720p、24 帧/秒。 |
| `camera_movement` | `string` | 可选 | 建议值：`pan_left` / `zoom_in` / `orbit` / `tracking_shot` / `static` | 可直接写镜头怎么动，也可用 pan_left（左摇）、zoom_in（推进）或 orbit（环绕）。 |
| `custom_skill` | `string` | 可选 | — | 在运镜预设之外补充机位或调度要求。 |
| `custom_style` | `string` | 可选 | — | 在画风预设之外补充画面细节。 |
| `duration` | `number` | 可选 | 1–60 · 默认 `60` | 单位为秒。续写时填源片与新增片段相加后的总时长。 |
| `mute_voice` | `boolean` | 可选 | 默认 `false` | 人物静音 设为 true 时静音人物配音，保留环境声和音乐。 |
| `negative_prompt` | `string` | 可选 | — | 写出希望排除的元素，例如模糊、水印或文字。 |
| `seed` | `integer` | 可选 | — | 配合相同提示词和画幅复用种子可提高构图一致性；省略时随机选取。 |
| `skill_preset` | `string` | 可选 | — | 可用 occlusion_wipe 做遮挡转场，或用 micro_drama_hook 突出开场。 多个预设以英文逗号分隔。传 none 可关闭预设。 |
| `style` | `string` | 可选 | — | 可自由描述画面风格，或从 style_preset 选预设。 |
| `style_preset` | `string` | 可选 | 建议值：`cinematic_realistic` / `2d_anime` / `3d_xianxia` / `american_comic` / `cyberpunk_neon` / `cyberpunk_noir` / `dark_ink_wuxia` / `ecommerce_ugc` / `none` | 选择画风预设，自定义画风时可传 none。 |
| `reference_image_urls` | `string[]` | 可选 | 最多 4 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 1 项 | 续写时传一段公网可访问的 HTTPS MP4。 |
| `first_image_url` | `string` | 可选 | — | 首帧图片的公网 HTTPS URL |
| `last_image_url` | `string` | 可选 | — | 尾帧图片的公网 HTTPS URL |

**请求 JSON**

```json
{
  "model": "muse-video-60s",
  "prompt": "A red cube sits on a white table.",
  "duration": 60
}
```

- 30 秒以内建议使用 `muse-video-2.0`。原生 720p，无需传入 `resolution`。

</details>


<details>
<summary>sd23-seedance-2.0</summary>

**适用场景** 用文字生成，或使用参考素材引导画面。

**成片与参考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**Billing** 按成功任务

**Price** 480p 2.7 / 720p 5.4

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | — | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480p` / `720p` · 默认: `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**Request JSON**

```json
{
  "model": "sd23-seedance-2.0",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "480p",
  "aspect_ratio": "16:9"
}
```

- 不支持首尾帧。

</details>

<details>
<summary>sd23-seedance-2.0-fast</summary>

**适用场景** 用文字生成，或使用参考素材引导画面。

**成片与参考素材** 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**Billing** 按成功任务计费，参考视频另按 0.36 虚拟币/秒

**Price** 4.14/task + 0.36/s reference video

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | — | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 必填 | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 画面比例 |
| `duration` | `number` | 必填 | 4–15 | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `720p` · 默认: `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 9 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 3 项 | 公网 HTTPS 参考音频 URL |

**Request JSON**

```json
{
  "model": "sd23-seedance-2.0-fast",
  "prompt": "A red cube sits on a white table.",
  "duration": 4,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

- 不支持首尾帧。
- 参考视频按 0.36 虚拟币/秒加收。

</details>

<details>
<summary>seedance-2.5-TE</summary>

**适用场景** 用文字生成，或使用参考素材引导画面。

**成片与参考素材** 480P / 720P / 1080P / 4K · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**Billing** 按成功任务

**Price** 480P 3.6 / 720P 4.56 / 1080P 17.76 / 4K 23.76

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | — | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示词 |
| `aspect_ratio` | `string` | 可选 | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `adaptive` · 默认: `16:9` | 画面比例 |
| `duration` | `number` | 可选 | 5–30 · 默认: `5` | 输出时长，单位为秒 |
| `resolution` | `string` | 可选 | `480P` / `720P` / `1080P` / `4K` · 默认: `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可选 | 最多 30 项 | 公网 HTTPS 参考图 URL |
| `reference_videos` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考视频 URL |
| `reference_audios` | `string[]` | 可选 | 最多 10 项 | 公网 HTTPS 参考音频 URL |

**Request JSON**

```json
{
  "model": "seedance-2.5-TE",
  "prompt": "A red cube sits on a white table.",
  "duration": 5,
  "resolution": "720P",
  "aspect_ratio": "16:9"
}
```

- 不支持首尾帧。
- 4K 仅支持 16:9、1:1 或 9:16。

</details>
## 6. 常见问题

- `401`：检查 API Key 是否完整；`403` 或模型不可用：检查 Key 的分组和模型限制。
- 参数错误：检查完整模型 ID、时长、分辨率及素材地址；素材必须能被服务端访问。
- 超时、`503` 或长时间等待：优先查询原任务；没有任务 ID 时用相同任务编号和相同参数重试，避免重复生成。
- 余额不足：充值后继续查询原任务。

<details>
<summary>图片接口（按需展开）</summary>

图片生成是同步接口，和视频任务的轮询流程不同。使用同一个 `YUAPI_API_KEY` 和媒体 Base URL：

- 文生图：`POST /v1/images/generations`
- 图片编辑：`POST /v1/images/edits`
- 每次只请求 `n=1`
- 成功结果读取 `data[0].url` 或 `data[0].b64_json`

### 「生图按次」分组的分辨率

把 `size` 放进文生图的 JSON，图片编辑则用表单字段 `size`。常用值为 `1024x1024`（1K）、`2048x2048`（2K）和 `4096x4096`（4K）。实际可用尺寸取决于模型。

例如，使用该分组的 Key 调用 `gpt-image-2.5-sunburst` 时，可传 `"size": "2048x2048"` 申请 2K。服务会按模型和尺寸自动选路。普通版 `gpt-image-2.5` 和 `gpt-image-2.6` 目前在该分组仅支持 1K。请求的模型和尺寸没有可用线路时，会返回 `503`（无可用渠道）。

### 图片模型与固定档位

| 模型 | 固定档位 |
| --- | --- |
| `gpt-image-2-1k` | `1K` |
| `gpt-image-2-2k` | `2K` |
| `gpt-image-2-4k` | `4K` |
| `nano-banana-pro-1k` | `1K` |
| `nano-banana-pro-2k` | `2K` |
| `nano-banana-pro-4k` | `4K` |
| `nano-banana2-1k` | `1K` |
| `nano-banana2-2k` | `2K` |
| `nano-banana2-4k` | `4K` |
| `grok-imagine-image` | `standard` |
| `grok-imagine-image-quality` | `high_quality` |

图片按实际成功生成的张数计费，并应用你所属分组的倍率。实时金额请查看[模型广场](/pricing)。

`grok-4.5` 是文本模型；`grok-imagine-image` 和 `grok-imagine-image-quality` 是图片模型；`grok-imagine-video` 和 `grok-imagine-video-1.5` 是异步视频模型。它们不能通过更换提示词互相转换，请始终使用准确模型 ID 和对应接口。

文生图：

```bash
curl --fail-with-body -X POST "$YUAPI_MEDIA_BASE_URL/images/generations" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2-1k",
    "prompt": "雨后城市街道的电影感夜景，真实摄影，无文字",
    "n": 1,
    "response_format": "url"
  }'
```

图片编辑：

```bash
curl --fail-with-body -X POST "$YUAPI_MEDIA_BASE_URL/images/edits" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -F "model=gpt-image-2-1k" \
  -F "prompt=保持主体结构，改为高级杂志封面风格，无文字" \
  -F "image=@./input.png" \
  -F "n=1" \
  -F "response_format=url"
```

结果 URL 可能有有效期。需要长期保存时，请及时下载到自己的受控存储，并遵守素材版权和隐私要求。

</details>

## 7. GPT-6.3 Astra 文本调用

使用分组内可调用 `gpt-6.3-astra` 的 API Key。下面沿用前文的 `YUAPI_BASE_URL` 和 `YUAPI_API_KEY`。

```bash
curl --fail-with-body "$YUAPI_BASE_URL/responses" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-6.3-astra","input":"用三句话介绍这款模型","reasoning":{"effort":"low"},"max_output_tokens":512}'
```

| 接口 | 文本输入 | 推理档位 | 输出上限参数 |
| --- | --- | --- | --- |
| `POST /v1/responses` | `input` | `reasoning.effort` | `max_output_tokens` |
| `POST /v1/chat/completions` | `messages` | `reasoning_effort` | `max_completion_tokens` |

推理档位为 `low`、`medium`、`high`、`xhigh`、`max`。从旧客户端迁移时，移除 `reasoning.mode`。模型的上下文窗口为 1,050,000 token，最大输入为 922,000 token，最大输出为 128,000 token。

### 7.1 Fast 模式

在任一接口的请求 JSON 顶层加入 `"service_tier": "fast"`。`"priority"` 也可请求 Fast 模式。渠道需支持 Fast 并允许透传 `service_tier`。从旧客户端迁移时，将 `"ultrafast"` 改为 `"fast"`，或省略该字段以使用默认档位。

Fast 沿用站内当前模型计费规则。若响应显示 `"service_tier": "priority"`，表示该次请求实际使用了 Fast。

### 7.2 原生 Responses 工具和媒体输入

使用 `POST /v1/responses` 和支持该能力的 OpenAI 兼容渠道。网关保留函数与自定义工具、`async`、Tool Search、MCP、Apply Patch 等原生字段。工具的执行位置由工具定义决定，具体可用性取决于模型和渠道。

- **多代理预览**可在 HTTP 请求中传入 `multi_agent: {"enabled":true,"max_concurrent_subagents":2}`，网关自动设置所需的 OpenAI Beta 请求头。应用可以在流式响应结束后提交工具结果。
- **持续推理参数**使用 `reasoning.experimental.persistent.deadline`，原生渠道会收到此字段。普通渠道暂未开放 `background: true` 的查询和取消流程，长任务仍受网关连接时限约束。
- **音频理解**可直接用 `input_audio` 和 `audio_url` 内联音频，也可以用同一 Key 上传 WAV 或 MP3 后传入站内 `file_id`。网关会将站内音频展开为内联音频。
- **视频理解**的客户端模式可透传 `video_read`、`input_video_reference` 和客户端返回的帧与音频。视频由应用读取，托管视频文件上传暂未接入。
- **Code Interpreter** 由管理员在已开启托管工具路由的分组内，给原生渠道启用 `code_interpreter` 并设置每千个容器的价格。当前接入使用 `store: false`、内联文本和 `{"type":"code_interpreter","container":{"type":"auto","memory_limit":"1g"}}`。按本次响应返回的不同容器 ID 计数。容器文件读取暂未开放。

## 文档上传与检索

分组开启临时文件能力后，可调用 `POST /v1/files`。支持 UTF-8 的 TXT、Markdown、CSV、JSON、带文本层的 PDF、WAV 和 MP3。一个请求可重复提交 `file`，文件总计最多 64 MiB。同一账号下未过期的文件总计也最多 64 MiB，文件保留 24 小时。

```sh
curl "$BASE_URL/v1/files" -H "Authorization: Bearer $YUCORE_API_KEY" \
  -F purpose=user_data -F file=@report.pdf -F file=@notes.txt
```

单文件返回 `id`，多文件返回 `data[].id`。调用 `POST /v1/responses` 时，在 `user` 消息的 `content` 数组中加入 `{"type":"input_file","file_id":"上传返回的 ID"}`，并使用上传时的 Key。网关提取 PDF 文本后按普通输入审核和计费，仍受模型上下文上限约束。纯扫描件需要先做 OCR。用完可调用 `DELETE /v1/files/{file_id}` 提前删除。

对 WAV 和 MP3 使用 `{"type":"input_audio","file_id":"上传返回的 ID"}`。模型和渠道需要支持 Responses 音频理解，展开后的 JSON 仍受请求体上限约束。

需要跨文档检索时，`file_search` 使用已授权的向量库。传入获授权的 `vector_store_ids`、内联 `input` 和 `store: false`。临时文件不会自动入库。渠道和模型须同时支持该工具。

### 原生 Token 计数和联网搜索

已启用计数的模型可以调用 `POST /v1/responses/input_tokens`，传入 `{"model":"模型名称","input":"待计数内容"}`。Claude 使用 `POST /v1/messages/count_tokens`，Gemini 使用 `POST /v1beta/models/{model}:countTokens`，请求体分别遵循对应协议。是否可用取决于 Key 的分组和模型权限，原生计数不产生生成扣费。

以下是已授权模型使用 `POST /v1/responses` 发起联网搜索的示例。搜索调用和模型用量按现有配置计费。

```json
{
  "model": "gpt-6.3-astra",
  "input": "搜索 example.com 的网页标题。",
  "tools": [{"type": "web_search"}],
  "tool_choice": {"type": "web_search"},
  "store": false
}
```

GPT 和 Claude 原生渠道默认支持函数调用、Token 计数和临时文件输入，仍需模型支持和当前 Key 的访问权限。GPT 的 Responses WebSocket 需要渠道支持。Claude 的网页读取（`web_fetch`）和工具搜索（`tool_search`）无需额外授权。联网搜索和代码执行需要渠道授权，可在 `POST /v1/messages` 中声明 `{"type":"web_search_20250305","name":"web_search"}` 或 `{"type":"code_execution_20250825","name":"code_execution"}`。GPT 的搜索、文件检索、代码解释器、托管 Shell 和图片生成按渠道授权，本地 Shell 无需此授权。托管 Shell 使用 `store: false`、内联文本和 `{"type":"shell","environment":{"type":"container_auto"}}`，不允许引用已有容器。以 Key 的“API 能力与接入示例”为准。

### Gemini SDK 模型发现

Gemini SDK 可用 `GET /v1beta/models` 列出当前 Key 可用的模型，并通过 `GET /v1beta/models/{model}` 查询单个模型。两种请求都支持 `x-goog-api-key` 和 Bearer 认证。`name` 以 `models/` 开头，后面保留平台模型名及 `-c` 等别名。用 `supportedGenerationMethods` 查看该模型可调用的生成、流式、Embedding 或原生 Token 计数方法。

### Gemini 工具调用

Gemini 原生渠道默认开放函数调用、`countTokens`、Interactions、网址上下文和代码执行。模型用量按原规则计费。实际支持的工具组合由所选模型决定。

| 功能 | generateContent 的 tools 数组元素 | Interactions 的 tools 数组元素 | 渠道要求 |
| --- | --- | --- | --- |
| 网址上下文 | `{"urlContext":{}}` | `{"type":"url_context"}` | 默认开放 |
| 代码执行 | `{"codeExecution":{}}` | `{"type":"code_execution"}` | 默认开放 |
| Google 搜索 | `{"googleSearch":{}}` | `{"type":"google_search"}` | 需开启搜索，可能另收费 |
| Google 地图 | `{"googleMaps":{}}` | `{"type":"google_maps"}` | 需开启地图，可能另收费 |
| 文件检索 | `{"fileSearch":{"fileSearchStoreNames":["fileSearchStores/example"]}}` | `{"type":"file_search","file_search_store_names":["fileSearchStores/example"]}` | 仅限渠道授权的共享库 |

使用 Chat 兼容接口时，可以在 `extra_body.google.tools` 中传入上表的 generateContent 工具数组。多工具请求需要同一渠道支持全部工具。续接交互时使用最初的渠道和密钥。

在原生 `generateContent` 或 `streamGenerateContent` 请求中，通过 `tools[].functionDeclarations` 声明客户端函数。执行 `functionCall` 后，把完整的模型消息连同 `thoughtSignature` 放回历史，再用 `functionResponse` 提交结果。模型返回调用 `id` 时，结果须使用同一个 `id`。支持流式函数参数的模型可以设置 `toolConfig.functionCallingConfig.streamFunctionCallArguments`。

使用 `/v1/chat/completions` 时，请保留助手的完整 `tool_calls`，包括返回的 `extra_content.google`，并用对应的 `tool_call_id` 提交结果。使用 `/v1/responses` 时，请回传完整的 `function_call` 项和同一 `call_id` 的 `function_call_output`。流式 Responses 可从 `response.output_item.done` 取得完整调用。Google Search、URL Context 等托管工具请使用支持它们的 Gemini 原生渠道。

### Claude Files 与 Messages

在已启用 Claude Files 的分组，向 `POST /v1/files` 提交 multipart 字段 `file`，携带 `anthropic-version: 2023-06-01` 和 `x-api-key` 或 Bearer Key。服务端通过 `CLAUDE_INPUT_FILE_GROUPS` 配置允许的分组。支持 PDF、PNG、JPEG、GIF、WebP 和 UTF-8 文本。账户内有效的临时输入文件合计最多 64 MiB，文件保存 24 小时。

用上传时的 Key 在 `/v1/messages` 的用户消息中提交 `{"type":"document","source":{"type":"file","file_id":"上传返回的 ID"}}`。图片将外层 `type` 换成 `image`。网关把文件展开为 Claude 原生输入，并选择当前分组的原生 Claude 渠道。展开后的请求仍受请求体和模型上下文限制。支持原生计数的渠道可在 `/v1/messages/count_tokens` 使用相同引用。

### Gemini Interactions

在 API Key 的接入信息中查看哪些模型支持 `POST /v1beta/interactions`。请求头使用 `x-goog-api-key` 或 `Authorization: Bearer`，模型填写站内名称。

```json
{"model":"gemini-example-c","input":"Summarize this in one sentence.","store":true}
```

文本请求可声明由客户端执行的 `function` 工具。加上 `stream: true` 可通过 SSE 接收增量，并从 `interaction.completed` 获取最终用量。用创建时的 Key 调用 `GET /v1beta/interactions/{id}` 读取已完成的交互，或在下一次创建请求中以 `previous_interaction_id` 传入返回的 `id` 续接同一模型。`DELETE /v1beta/interactions/{id}` 删除已保存的交互。`store: false` 只返回本次结果。创建沿用当前模型的计费和 Token 调整，读取和删除不计生成费用。后台任务、流式断点续传和多媒体输入暂未开放。

使用 `GET /v1/files` 查看文件，`GET /v1/files/{id}` 查看元数据，`DELETE /v1/files/{id}` 提前删除。列表通过 `next_page` 继续分页。临时输入文件用于 Messages 附件，代码执行容器和产物下载需要独立的服务能力。

## 音乐与音频 API
按 `MUSIC` 分组创建 API Key 并放入 `YUAI_API_KEY`。先用 `POST /v1/music/quote` 传入相同的 JSON 查询价格，再提交到 `POST /v1/music`。保存返回的 `id`，每 5 秒查询 `GET /v1/music/{id}`。状态到 `completed` 后，使用同一账号的 API Key 下载 `data` 数组中的每个 `url`。若提交超时，使用原来的 `Idempotency-Key` 和相同参数查询原任务。`async: false` 最多等待 25 秒，然后仍可用任务 ID 继续查询。
```bash
curl https://vip.yuaiapi.com/v1/music \
  -H "Authorization: Bearer $YUAI_API_KEY" \
  -H "Idempotency-Key: demo-music-001" \
  -H "Content-Type: application/json" \
  -d '{"model":"elevenlabs-sound-effects-v2","prompt":"A soft wooden click","duration":"0.5"}'

curl "https://vip.yuaiapi.com/v1/music/$TASK_ID" \
  -H "Authorization: Bearer $YUAI_API_KEY"
```
### 计费
成功后扣除 `billing.charged_amount`，任务失败则退回预留额度。金额单位与站内其他模型一致。输入分钟按 `duration_minutes` 计算，请填写源音频真实时长。
| 模型 | 计费方式 |
| --- | --- |
| `elevenlabs-audio-isolation` | 4.032 / 输入分钟 |
| `elevenlabs-music` | 按时长与格式分档 |
| `elevenlabs-sound-effects-v2` | 按时长与格式分档 |
| `elevenlabs-sound-effects-v3` | 按时长与格式分档 |
| `elevenlabs-voice-changer` | 4.032 / 输入分钟 |
| `lyria-3-pro` | 0.84 / 成功任务 |
| `lyria-3.5` | 0.60 / 成功任务 |
| `minimax-audio-music-3.0` | 0.588 / 成功任务 |
| `suno-v6` | 0.84 / 成功任务 |
| `suno-v6-mini` | 0.60 / 成功任务 |
| `suno-v6-wild` | 0.84 / 成功任务 |

#### `elevenlabs-music`
| 秒 | 格式 | 价格 / 成功任务 |
| --- | --- | --- |
| 10 | `mp3` | 3.3077184 |
| 10 | `mp3_hq` | 4.4799888 |
| 30 | `mp3` | 9.9231888 |
| 30 | `mp3_hq` | 13.44 |
| 60 | `mp3` | 19.8464112 |
| 60 | `mp3_hq` | 26.88 |
| 120 | `mp3` | 39.6927888 |
| 120 | `mp3_hq` | 53.76 |
| 180 | `mp3` | 59.5392 |
| 180 | `mp3_hq` | 80.64 |

#### `elevenlabs-sound-effects-v2`
| 秒 | 格式 | 价格 / 成功任务 |
| --- | --- | --- |
| 0.5 | `mp3 / mp3_hq` | 0.0447888 |
| 1 | `mp3 / mp3_hq` | 0.0896112 |
| 2 | `mp3 / mp3_hq` | 0.1791888 |
| 3 | `mp3 / mp3_hq` | 0.2688 |
| 4 | `mp3 / mp3_hq` | 0.3584112 |
| 5 | `mp3 / mp3_hq` | 0.4479888 |
| 6 | `mp3 / mp3_hq` | 0.5376 |
| 7 | `mp3 / mp3_hq` | 0.6272112 |
| 8 | `mp3 / mp3_hq` | 0.7167888 |
| 9 | `mp3 / mp3_hq` | 0.8064 |
| 10 | `mp3 / mp3_hq` | 0.8960112 |
| 11 | `mp3 / mp3_hq` | 0.9855888 |
| 12 | `mp3 / mp3_hq` | 1.0752 |
| 13 | `mp3 / mp3_hq` | 1.1648112 |
| 14 | `mp3 / mp3_hq` | 1.2543888 |
| 15 | `mp3 / mp3_hq` | 1.344 |
| 16 | `mp3 / mp3_hq` | 1.4336112 |
| 17 | `mp3 / mp3_hq` | 1.5231888 |
| 18 | `mp3 / mp3_hq` | 1.6128 |
| 19 | `mp3 / mp3_hq` | 1.7024112 |
| 20 | `mp3 / mp3_hq` | 1.7919888 |
| 21 | `mp3 / mp3_hq` | 1.8816 |
| 22 | `mp3 / mp3_hq` | 1.9712112 |

#### `elevenlabs-sound-effects-v3`
| 秒 | 格式 | 价格 / 成功任务 |
| --- | --- | --- |
| 0.5 | `mp3 / mp3_hq` | 0.0447888 |
| 1 | `mp3 / mp3_hq` | 0.0896112 |
| 2 | `mp3 / mp3_hq` | 0.1791888 |
| 3 | `mp3 / mp3_hq` | 0.2688 |
| 4 | `mp3 / mp3_hq` | 0.3584112 |
| 5 | `mp3 / mp3_hq` | 0.4479888 |
| 6 | `mp3 / mp3_hq` | 0.5376 |
| 7 | `mp3 / mp3_hq` | 0.6272112 |
| 8 | `mp3 / mp3_hq` | 0.7167888 |
| 9 | `mp3 / mp3_hq` | 0.8064 |
| 10 | `mp3 / mp3_hq` | 0.8960112 |
| 11 | `mp3 / mp3_hq` | 0.9855888 |
| 12 | `mp3 / mp3_hq` | 1.0752 |
| 13 | `mp3 / mp3_hq` | 1.1648112 |
| 14 | `mp3 / mp3_hq` | 1.2543888 |
| 15 | `mp3 / mp3_hq` | 1.344 |
| 16 | `mp3 / mp3_hq` | 1.4336112 |
| 17 | `mp3 / mp3_hq` | 1.5231888 |
| 18 | `mp3 / mp3_hq` | 1.6128 |
| 19 | `mp3 / mp3_hq` | 1.7024112 |
| 20 | `mp3 / mp3_hq` | 1.7919888 |
| 21 | `mp3 / mp3_hq` | 1.8816 |
| 22 | `mp3 / mp3_hq` | 1.9712112 |
| 23 | `mp3 / mp3_hq` | 2.0607888 |
| 24 | `mp3 / mp3_hq` | 2.1504 |
| 25 | `mp3 / mp3_hq` | 2.2400112 |
| 26 | `mp3 / mp3_hq` | 2.3295888 |
| 27 | `mp3 / mp3_hq` | 2.4192 |
| 28 | `mp3 / mp3_hq` | 2.5088112 |
| 29 | `mp3 / mp3_hq` | 2.5983888 |
| 30 | `mp3 / mp3_hq` | 2.688 |

### 模型参数

#### `elevenlabs-audio-isolation`
```json
{"model": "elevenlabs-audio-isolation", "audio_url": "https://example.com/recording.mp3", "duration_minutes": 1}
```

- `audio_url` · 必填
- `duration_minutes` · 必填 · 0.077–…
- `n` · 可选 · 1–1

#### `elevenlabs-music`
```json
{"model": "elevenlabs-music", "prompt": "Gentle rain on a window", "duration": "30"}
```

- `duration` · 可选 · `10` · `30` · `60` · `120` · `180` · 默认 `"30"`
- `force_instrumental` · 可选 · 默认 `false`
- `n` · 可选 · 1–1
- `output_format` · 可选 · `mp3` · `mp3_hq` · 默认 `"mp3"`
- `prompt` · 必填 · 1–4000 字
- `seed` · 可选 · 0–…

#### `elevenlabs-sound-effects-v2`
```json
{"model": "elevenlabs-sound-effects-v2", "prompt": "Gentle rain on a window", "duration": "5"}
```

- `duration` · 可选 · `0.5` · `1` · `2` · `3` · `4` · `5` · `6` · `7` · `8` · `9` · `10` · `11` · `12` · `13` · `14` · `15` · `16` · `17` · `18` · `19` · `20` · `21` · `22` · 默认 `"5"`
- `loop` · 可选 · 默认 `false`
- `n` · 可选 · 1–1
- `output_format` · 可选 · `mp3` · `mp3_hq` · 默认 `"mp3"`
- `prompt` · 必填 · 1–4000 字
- `prompt_influence` · 可选 · 0–1 · 默认 `0.3`

#### `elevenlabs-sound-effects-v3`
```json
{"model": "elevenlabs-sound-effects-v3", "prompt": "Gentle rain on a window", "duration": "5"}
```

- `duration` · 可选 · `0.5` · `1` · `2` · `3` · `4` · `5` · `6` · `7` · `8` · `9` · `10` · `11` · `12` · `13` · `14` · `15` · `16` · `17` · `18` · `19` · `20` · `21` · `22` · `23` · `24` · `25` · `26` · `27` · `28` · `29` · `30` · 默认 `"5"`
- `loop` · 可选 · 默认 `false`
- `n` · 可选 · 1–1
- `output_format` · 可选 · `mp3` · `mp3_hq` · 默认 `"mp3"`
- `prompt` · 必填 · 1–4000 字
- `prompt_influence` · 可选 · 0–1 · 默认 `0.3`

#### `elevenlabs-voice-changer`
```json
{"model": "elevenlabs-voice-changer", "audio_url": "https://example.com/recording.mp3", "duration_minutes": 1, "voice_id": "voice_..."}
```

- `audio_url` · 必填
- `duration_minutes` · 必填 · 0.01–5
- `model_version` · 可选 · `multilingual` · `english` · 默认 `"multilingual"`
- `n` · 可选 · 1–1
- `remove_background_noise` · 可选 · 默认 `false`
- `response_format` · 可选 · `mp3` · `wav` · `opus` · `pcm` · 默认 `"mp3"`
- `sample_rate` · 可选 · `8000` · `16000` · `22050` · `24000` · `32000` · `44100` · `48000`
- `seed` · 可选 · 0–…
- `similarity_boost` · 可选 · 0–1
- `stability` · 可选 · 0–1
- `voice_id` · 必填

#### `lyria-3-pro`
```json
{"model": "lyria-3-pro", "prompt": "Gentle rain on a window"}
```

- `audio_format` · 可选 · `mp3` · `wav` · `m4a`
- `bpm` · 可选 · 30–300
- `duration` · 可选 · 5–300
- `instrumental` · 可选
- `lyrics` · 可选 · …–20000 字
- `n` · 可选 · 1–1
- `prompt` · 必填 · 1–10000 字
- `seed` · 可选 · 0–2147483647
- `title` · 可选 · …–160 字

#### `lyria-3.5`
```json
{"model": "lyria-3.5", "prompt": "Gentle rain on a window"}
```

- `audio_format` · 可选 · `mp3` · `wav` · `m4a`
- `bpm` · 可选 · 30–300
- `duration` · 可选 · 5–300
- `instrumental` · 可选
- `lyrics` · 可选 · …–20000 字
- `n` · 可选 · 1–1
- `prompt` · 必填 · 1–10000 字
- `seed` · 可选 · 0–2147483647
- `title` · 可选 · …–160 字

#### `minimax-audio-music-3.0`
```json
{"model": "minimax-audio-music-3.0", "prompt": "Gentle rain on a window"}
```

- `instrumental` · 可选
- `lyrics` · 可选
- `prompt` · 必填
- `title` · 可选

#### `suno-v6`
```json
{"model": "suno-v6", "prompt": "Gentle rain on a window"}
```

- `audio_url` · 可选
- `continue_at` · 可选 · 0–3600
- `duration` · 可选 · 10–360
- `instrumental` · 可选 · 默认 `false`
- `lyrics` · 可选 · …–3000 字
- `n` · 可选 · 1–1
- `negative_tags` · 可选 · …–80 字
- `prompt` · 必填 · 1–3000 字
- `style_text` · 可选 · …–200 字
- `style_weight` · 可选 · 0–1
- `suno_preview` · 可选 · 默认 `false`
- `task_type` · 可选 · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · 可选 · …–80 字
- `variety` · 可选 · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · 可选 · `male` · `female`
- `weirdness_constraint` · 可选 · 0–1

#### `suno-v6-mini`
```json
{"model": "suno-v6-mini", "prompt": "Gentle rain on a window"}
```

- `audio_url` · 可选
- `continue_at` · 可选 · 0–3600
- `duration` · 可选 · 10–360
- `instrumental` · 可选 · 默认 `false`
- `lyrics` · 可选 · …–3000 字
- `n` · 可选 · 1–1
- `negative_tags` · 可选 · …–80 字
- `prompt` · 必填 · 1–3000 字
- `style_text` · 可选 · …–200 字
- `style_weight` · 可选 · 0–1
- `suno_preview` · 可选 · 默认 `false`
- `task_type` · 可选 · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · 可选 · …–80 字
- `variety` · 可选 · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · 可选 · `male` · `female`
- `weirdness_constraint` · 可选 · 0–1

#### `suno-v6-wild`
```json
{"model": "suno-v6-wild", "prompt": "Gentle rain on a window"}
```

- `audio_url` · 可选
- `continue_at` · 可选 · 0–3600
- `duration` · 可选 · 10–360
- `instrumental` · 可选 · 默认 `false`
- `lyrics` · 可选 · …–3000 字
- `n` · 可选 · 1–1
- `negative_tags` · 可选 · …–80 字
- `prompt` · 必填 · 1–3000 字
- `style_text` · 可选 · …–200 字
- `style_weight` · 可选 · 0–1
- `suno_preview` · 可选 · 默认 `false`
- `task_type` · 可选 · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · 可选 · …–80 字
- `variety` · 可选 · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · 可选 · `male` · `female`
- `weirdness_constraint` · 可选 · 0–1

### Suno 模式
提交翻唱或续写时，传 1 段 MP3 或 WAV。参考创作可传 1–4 段，单段最多 10 MiB、30 秒，支持公网链接或 Base64 Data URL。续写必填 `continue_at`，Wild 还需 `suno_preview: true`。`lyrics_to_music` 必填 `lyrics` 且 `instrumental` 为 `false`。使用预览控制项时打开 `suno_preview`，并填写歌词或开启纯音乐。Suno 可能返回多段，整单只算一次。

### 登记变声音色
用有授权的声音样本调用 `POST /v1/audio/voices`，提交 `model`、`name`、`url` 和 `consent: true`。保存返回的 `voice_id`，变声时传入它。录音支持 MP3 或 WAV，最长 5 分钟。
```json
{"model":"elevenlabs-voice-changer","name":"My voice","url":"https://example.com/sample.wav","consent":true}
```
