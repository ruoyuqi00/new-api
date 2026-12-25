# 影片 API 串接

建立 API Key 後，依照以下範例提交影片、查詢進度並下載結果。

## 1. 設定

1. 登入主站，前往 [API Key 管理](/keys) 建立 Key。
2. 選擇帳號可見的多模態群組，例如 `多模态创作` 或 `下游多模态`，並允許要使用的模型。
3. 在用戶端填入以下位址與 API Key。兩個位址共用同一套 API Key、模型清單、帳戶餘額與價格；圖片、影片使用 VIP 位址。

| 用途 | Base URL |
| --- | --- |
| 主站、模型查詢與一般 API | `https://yuaiapi.com/v1` |
| 圖片、影片與長任務 | `https://vip.yuaiapi.com/v1` |

以下為 Bash / curl 範例，適用於 macOS、Linux 或 Git Bash。請換成自己的 Key。

```bash
export YUAPI_API_KEY="YOUR_API_KEY"
export YUAPI_BASE_URL="https://yuaiapi.com/v1"
export YUAPI_MEDIA_BASE_URL="https://vip.yuaiapi.com/v1"
```

可選：先用 `GET /v1/models` 確認這把 Key 可呼叫的模型。

```bash
curl "$YUAPI_BASE_URL/models" -H "Authorization: Bearer $YUAPI_API_KEY"
```

## 2. 產生影片

以 `seedance-2.0-mini` 產生 5 秒影片為例，將以下內容儲存為 `video-request.json`：

```json
{
  "model": "seedance-2.0-mini",
  "prompt": "清晨的海邊木棧道，鏡頭緩慢向前推進，真實電影質感",
  "duration": 5,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

呼叫 `POST /v1/videos`。每支新影片使用不同的任務編號；重試同一任務時使用原編號與原參數。

```bash
export VIDEO_REQUEST_KEY="video-order-001"

curl --fail-with-body "$YUAPI_MEDIA_BASE_URL/videos" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $VIDEO_REQUEST_KEY" \
  --data-binary @video-request.json
```

儲存回應中的 `id` 或 `task_id`，供後續查詢使用。若錯誤回應含有 `data.task_id`，也直接查詢該 ID；沒有 ID 時使用原編號與原參數重試。

### 2.1 按秒產生，Grok Imagine

解析度決定採用哪一個價格級距。此例使用 480p、1 秒。

```json
{
  "model": "grok-imagine-video-1.5",
  "prompt": "A red cube on a white table",
  "duration": 1,
  "resolution": "480p"
}
```

### 2.2 按次產生，Omni Fast

以下 Omni Fast 範例使用參考圖產生約 10 秒的 720p 影片。

如需使用參考圖，請先將本機檔案上傳至影片服務可存取的位置，再把公開的 `https://` 網址填入 `reference_image_urls` 陣列。請將範例網址換成實際圖片網址。參考影片與音訊請依模型參數表使用對應欄位與數量上限。

```json
{
  "model": "omni-fast",
  "prompt": "A red cube on a white table",
  "aspect_ratio": "16:9",
  "reference_image_urls": ["https://example.com/reference.jpg"]
}
```

## 3. 查詢與下載

將 `TASK_ID` 改成上一個步驟回傳的任務 ID，呼叫 `GET /v1/videos/{task_id}`；建議每 10–15 秒查詢一次。

```bash
export TASK_ID="YOUR_TASK_ID"
curl "$YUAPI_MEDIA_BASE_URL/videos/$TASK_ID" \
  -H "Authorization: Bearer $YUAPI_API_KEY"
```

- `queued`、`processing`、`in_progress`、`unknown`：繼續查詢原任務，暫時不要重新產生。
- `completed`、`succeeded`、`success`：產生完成，可以下載。
- `failed`、`canceled`、`cancelled`：任務失敗或取消，請查看回傳的錯誤資訊。

完成後用 `GET /v1/videos/{task_id}/content` 下載；也支援 `HEAD` 與續傳。

```bash
curl -L "$YUAPI_MEDIA_BASE_URL/videos/$TASK_ID/content" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  --output result.mp4
```

## 4. 計費與報價

即時價格請看[模型廣場](/pricing)。若要先估價，將相同請求傳到 `POST /v1/video/quote`，不會產生影片或扣款：

```bash
curl --fail-with-body "$YUAPI_MEDIA_BASE_URL/video/quote" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  --data-binary @video-request.json
```

報價已包含適用倍率，不必再乘一次。產生時會先預留額度，Token 型號依實際用量結算、多退少補；失敗任務釋放預留，查詢與下載不重複收費。

## 5. 上架型號與計費

依系列找到模型，開啟詳細頁的「API」。參數表列出必填欄位、允許值、預設值與素材組合限制，並提供可複製的請求範例。

<!-- video-model-catalog:start -->

### Gemini Omni / Omni

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`gemini-omni-1.2-flash`](https://yuaiapi.com/pricing/gemini-omni-1.2-flash) | 360P / 720P / 1080P / 4K (預設 720P) | 3–15 秒 | 提示詞，可選 最多 10 參考圖, 最多 3 參考影片, 首格 | `$1.188`/次 |
| [`gf1-gemini-omni-1.2-flash`](https://yuaiapi.com/pricing/gf1-gemini-omni-1.2-flash) | 360P / 720P / 1080P / 4K (預設 720P) | 3–15 秒 | 提示詞，可選 最多 10 參考圖, 最多 3 參考影片, 首尾影格 | `$1.188`/次 |
| [`gf1-gemini-omni-flash`](https://yuaiapi.com/pricing/gf1-gemini-omni-flash) | 720P / 1080P / 4K (預設 720P) | 3–10 秒 | 提示詞，可選 最多 5 參考圖, 最多 2 參考影片 | `$1.188`/次 |
| [`omni-fast`](https://yuaiapi.com/pricing/omni-fast) | 固定 720p | 約 10 秒 | 提示詞，可選 最多 5 參考圖, 首尾影格 | `$0.792`/次 |
| [`omni-fast-no-water`](https://yuaiapi.com/pricing/omni-fast-no-water) | 固定 720p | 約 10 秒 | 提示詞，可選 最多 5 參考圖, 首尾影格 | `$0.972`/次 |
| [`omni-v2v`](https://yuaiapi.com/pricing/omni-v2v) | 固定 720p | 約 10 秒 | 提示詞，可選 最多 5 參考圖, 最多 2 參考影片 | `$1.056`/次 |
| [`omni-v2v-no-water`](https://yuaiapi.com/pricing/omni-v2v-no-water) | 固定 720p | 約 10 秒 | 提示詞，可選 最多 5 參考圖, 最多 2 參考影片 | `$1.2`/次 |

### Grok Imagine

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`grok-imagine-video`](https://yuaiapi.com/pricing/grok-imagine-video) | 480p / 720p / 1080p | 1–15 秒 | 提示詞，可選 最多 1 參考圖, 最多 1 參考影片 | 480p `$0.096`/秒 · 720p/1080p `$0.132`/秒 |
| [`grok-imagine-video-1.5`](https://yuaiapi.com/pricing/grok-imagine-video-1.5) | 480p / 720p / 1080p | 1–15 秒 | 提示詞，可選 最多 7 參考圖 | 480p `$0.1392`/秒 · 720p `$0.2016`/秒 · 1080p `$0.384`/秒 |
| [`gv6-grok-imagine-video`](https://yuaiapi.com/pricing/gv6-grok-imagine-video) | 480p / 720p / 1080p | 1–15 秒 | 提示詞，可選 最多 1 參考圖, 最多 1 參考影片 | 480p `$0.096`/秒 · 720p `$0.144`/秒 · 1080p `$0.192`/秒 |
| [`gv6-grok-imagine-video-1.5`](https://yuaiapi.com/pricing/gv6-grok-imagine-video-1.5) | 480p / 720p / 1080p | 1–15 秒 | 提示詞，可選 最多 7 參考圖 | 480p `$0.096`/秒 · 720p `$0.144`/秒 · 1080p `$0.192`/秒 |

### Kling

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`kl4-kling-4.0`](https://yuaiapi.com/pricing/kl4-kling-4.0) | 720p | 5 / 6 秒 | 提示詞，可選 最多 10 參考圖, 首尾影格 · 必填 duration / resolution | `$0.588`/次 |
| [`kl4-kling-4.0-flash`](https://yuaiapi.com/pricing/kl4-kling-4.0-flash) | 720p | 5 / 10 / 11 秒 | 提示詞，可選 最多 10 參考圖, 首格 · 必填 duration / resolution | `$0.588`/次 |
| [`kling-4.0-flash`](https://yuaiapi.com/pricing/kling-4.0-flash) | 720p | 4–10 秒 | 提示詞，可選 最多 10 參考圖, 最多 3 參考音訊 | `$1.26`/次 |
| [`kling-4.5`](https://yuaiapi.com/pricing/kling-4.5) | 480p | 4–45 秒 | 6 張參考圖或首尾幀 | 4.68/次 |
| [`kling-4.5-s`](https://yuaiapi.com/pricing/kling-4.5-s) | 480p / 1080p | 4–45 秒 | 參考圖與首尾幀合計最多 2 張 | 0.264/秒 (480p) / 0.78/秒 (1080p) |

### MAGI

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`MAGI-2`](https://yuaiapi.com/pricing/MAGI-2) | 1080p | 5–30 秒 | 參考圖 ≤10、參考影片 ≤3、參考音訊 ≤3 | 1080p `$4.68`/次 |
| [`MAGI-2-TE`](https://yuaiapi.com/pricing/MAGI-2-TE) | 1080p | 5–28 秒 | 參考圖 ≤10、參考影片 ≤5、參考音訊 ≤5 | 1080p `$3.96`/次 |

### MiniMax

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`mm4-minimax-h3`](https://yuaiapi.com/pricing/mm4-minimax-h3) | 2K / 768P (預設 2K) | 5–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 | 2K `$4.56`/次 · 768p `$3.48`/次 |
| [`mm5-minimax-h3`](https://yuaiapi.com/pricing/mm5-minimax-h3) | 768P / 2K | 4–15 秒 | 參考圖 ≤9、參考影片 ≤3、參考音訊 ≤3、首尾影格 | 768p `$2.28`/次 · 2k `$3.48`/次 |

### Muse

Muse Video 2.0 支援文字、多模態參考或首尾影格生成 4–30 秒影片。較長影片可使用 `muse-video-60s`，最長 60 秒，支援透過 `reference_videos` 續寫。例如將 20 秒影片續寫至 45 秒，傳入 `reference_videos: ["https://example.com/source.mp4"]` 和 `duration: 45`。時長包含源影片。

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`muse-video-2.0`](https://yuaiapi.com/pricing/muse-video-2.0) | 720p / 24 fps | 4–30 秒 | 20 圖、5 視頻、5 音頻，支持續寫 | 0.072/秒 |
| [`muse-video-60s`](https://yuaiapi.com/pricing/muse-video-60s) | 720p / 24 fps | 1–60 秒 | 4 圖、1 視頻、首尾幀及續寫 | 2.88/次 |

### PixVerse

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`pixverse-v7-TE-s`](https://yuaiapi.com/pricing/pixverse-v7-TE-s) | 480p / 720p / 1080p / 2K (默認 720p) | 4–60 秒 | 參考圖 ≤30、參考音訊 ≤5；或單獨使用首影格 | 480p `$0.1944`/秒 · 720p `$0.2808`/秒 · 1080p `$0.4752`/秒 · 2K `$0.8208`/秒 |

### Seedance

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`sd11-seedance-2.0`](https://yuaiapi.com/pricing/sd11-seedance-2.0) | 480p / 720p / 1080p | 4–15 秒 | 參考圖 ≤9、參考影片 ≤3、參考音訊 ≤3、首尾影格 | 480p `$9.48`/次 · 720p `$15.48`/次 · 1080p `$22.68`/次 |
| [`sd11-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd11-seedance-2.0-fast) | 480p / 720p | 4–15 秒 | 參考圖 ≤9、參考影片 ≤3、參考音訊 ≤3、首尾影格 | 480p `$5.88`/次 · 720p `$10.68`/次 |
| [`sd11-seedance-2.0-mini`](https://yuaiapi.com/pricing/sd11-seedance-2.0-mini) | 480p / 720p | 4–15 秒 | 參考圖 ≤9、參考影片 ≤3、參考音訊 ≤3、首尾影格 | 480p `$4.68`/次 · 720p `$6.84`/次 |
| [`sd11-seedance-2.5`](https://yuaiapi.com/pricing/sd11-seedance-2.5) | 480p / 720p / 1080p | 4–30 秒 | 參考圖 ≤30、參考影片 ≤10、參考音訊 ≤10、首尾影格 | 480p `$22.56`/次 · 720p `$34.56`/次 · 1080p `$46.56`/次 |
| [`sd14-seedance-2.0`](https://yuaiapi.com/pricing/sd14-seedance-2.0) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊, 首尾影格 · 必填 duration | 480p `$3.96`/次 · 720p `$6.66`/次 |
| [`sd14-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd14-seedance-2.0-fast) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊, 首尾影格 · 必填 duration | 480p `$2.7`/次 · 720p `$4.5`/次 |
| [`sd14-seedance-2.0-mini`](https://yuaiapi.com/pricing/sd14-seedance-2.0-mini) | 480p / 720p | 4–15 秒 | 參考圖 ≤9、參考影片 ≤3、參考音訊 ≤3、首尾影格 | 480p `$1.71`/次 · 720p `$2.88`/次 |
| [`sd14-seedance-2.5`](https://yuaiapi.com/pricing/sd14-seedance-2.5) | 480p / 720p / 1080p (預設 720p) | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 · 必填 duration | 480p `$7.74`/次 · 720p `$9.72`/次 · 1080p `$13.68`/次 |
| [`sd14-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd14-seedance-2.5-flash) | 480p / 720p (預設 480p) | 5–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考音訊 · 必填 duration | 480p `$7.44`/次 · 720p `$9.18`/次 |
| [`sd14-seedance-2.5-flash-s`](https://yuaiapi.com/pricing/sd14-seedance-2.5-flash-s) | 固定 720p | 5–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考影片, 最多 5 參考音訊 · 必填 duration | `$0.342`/秒 |
| [`sd14-seedance-2.5-s`](https://yuaiapi.com/pricing/sd14-seedance-2.5-s) | 480p / 720p / 1080p (預設 720p) | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 · 必填 duration | 480p `$0.414`/秒 · 720p `$0.522`/秒 · 1080p `$0.558`/秒 |
| [`sd16-seedance-2.0`](https://yuaiapi.com/pricing/sd16-seedance-2.0) | 720p | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 · 必填 duration | `$7.8`/次 |
| [`sd16-seedance-2.0-s`](https://yuaiapi.com/pricing/sd16-seedance-2.0-s) | 480p / 720p (預設 720p) | 5–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 · 必填 duration | 480p `$0.45`/秒 · 720p `$0.552`/秒 |
| [`sd16-seedance-2.5`](https://yuaiapi.com/pricing/sd16-seedance-2.5) | 720p | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 · 必填 duration | `$15.3`/次 |
| [`sd17-seedance-2.0`](https://yuaiapi.com/pricing/sd17-seedance-2.0) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 | `$4.5`/次 |
| [`sd17-seedance-2.5`](https://yuaiapi.com/pricing/sd17-seedance-2.5) | 固定 720P | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | `$9`/次 |
| [`sd17-seedance-2.5-s`](https://yuaiapi.com/pricing/sd17-seedance-2.5-s) | 480p / 720p / 1080p / 4K (預設 480p) | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | 480p `$0.45`/秒 · 720p `$0.63`/秒 · 1080p `$1.8`/秒 · 4K `$0.72`/秒 |
| [`sd23-seedance-2.0-mini-s`](https://yuaiapi.com/pricing/sd23-seedance-2.0-mini-s) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考音訊 · 必填 duration / aspect_ratio | 480p `$0.144`/秒 · 720p `$0.324`/秒 |
| [`sd23-seedance-2.5`](https://yuaiapi.com/pricing/sd23-seedance-2.5) | 720p | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考音訊 · 必填 duration / aspect_ratio | `$14.556`/次 |
| [`sd23-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd23-seedance-2.5-flash) | 720p | 4–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考音訊 · 必填 duration / aspect_ratio | `$8.1`/次 |
| [`sd23-seedance-2.5-s`](https://yuaiapi.com/pricing/sd23-seedance-2.5-s) | 720p / 1080p / 4K (預設 720p) | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 · 必填 duration / aspect_ratio | 720p 無參考影片 `$0.576` / 有參考影片 `$1.08`/秒 · 1080p 無參考影片 `$3.6` / 有參考影片 `$7.2`/秒 · 4K 無參考影片 `$4.5` / 有參考影片 `$9`/秒 |
| [`sd26-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd26-seedance-2.5-flash) | 720p | 5–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考影片, 最多 5 參考音訊 | `$9`/次 |
| [`sd26-seedance-2.5-s`](https://yuaiapi.com/pricing/sd26-seedance-2.5-s) | 480p / 720p / 1080p (預設 720p) | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊, 首尾影格 | 480p `$0.6`/秒 · 720p `$1.08`/秒 · 1080p `$2.88`/秒 |
| [`sd27-seedance-2.0`](https://yuaiapi.com/pricing/sd27-seedance-2.0) | 720p | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 · 必填 duration | `$4.68`/次 |
| [`sd27-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd27-seedance-2.0-fast) | 720p | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 · 必填 duration | `$1.56`/次 |
| [`sd27-seedance-2.5`](https://yuaiapi.com/pricing/sd27-seedance-2.5) | 720p | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 · 必填 duration | `$7.92`/次 |
| [`sd7-seedance-2.0-1080p`](https://yuaiapi.com/pricing/sd7-seedance-2.0-1080p) | 固定 1080p | 4–15 秒 | 提示詞，可選 最多 5 參考圖, 最多 3 參考影片, 最多 3 參考音訊 | `$8.28`/次 |
| [`sd7-seedance-2.0-720p`](https://yuaiapi.com/pricing/sd7-seedance-2.0-720p) | 固定 720p | 4–15 秒 | 提示詞，可選 最多 5 參考圖, 最多 3 參考影片, 最多 3 參考音訊 | `$5.88`/次 |
| [`sd8-seedance-2.5`](https://yuaiapi.com/pricing/sd8-seedance-2.5) | 固定 720p | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | `$8.82`/次 |
| [`sd8-seedance-2.5-s`](https://yuaiapi.com/pricing/sd8-seedance-2.5-s) | 480p / 720p / 1080p / 4K (預設 720p) | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | 480p `$0.402`/秒 · 720p `$0.576`/秒 · 1080p `$2.28`/秒 · 4K `$4.14`/秒 |
| [`seedance-2.0`](https://yuaiapi.com/pricing/seedance-2.0) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊 | 480p `$4.32`/次 · 720p `$5.52`/次 |
| [`seedance-2.0-fast`](https://yuaiapi.com/pricing/seedance-2.0-fast) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊, 首尾影格 | 480p `$3.48`/次 · 720p `$4.68`/次 |
| [`seedance-2.0-mini`](https://yuaiapi.com/pricing/seedance-2.0-mini) | 480p / 720p (預設 720p) | 4–15 秒 | 提示詞，可選 最多 9 參考圖, 最多 3 參考影片, 最多 3 參考音訊, 首尾影格 | 480p `$2.28`/次 · 720p `$3.48`/次 |
| [`seedance-2.0-t`](https://yuaiapi.com/pricing/seedance-2.0-t) | 固定 720P | 5 / 10 / 15 秒 | 提示詞，可選 最多 9 參考圖 | `$1.44`/次 |
| [`seedance-2.5`](https://yuaiapi.com/pricing/seedance-2.5) | 480p / 720p (預設 720p) | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | 480p `$11.88`/次 · 720p `$15.48`/次 |
| [`seedance-2.5-flash-s`](https://yuaiapi.com/pricing/seedance-2.5-flash-s) | 720p | 4–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考影片, 最多 5 參考音訊 · 必填 duration | 無參考影片 `$0.36` / 有參考影片 `$0.72`/秒 |
| [`seedance-2.5-s`](https://yuaiapi.com/pricing/seedance-2.5-s) | 480p / 720p / 1080p / 4k (預設 720p) | 4–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | 480p `$0.438`/秒 · 720p `$0.582`/秒 · 1080p `$1.35`/秒 · 4K `$3.9`/秒 |
| [`seedance-2.5-t`](https://yuaiapi.com/pricing/seedance-2.5-t) | 固定 720P | 5 / 10 / 15 秒 | 提示詞，可選 最多 9 參考圖 | `$1.8`/次 |
| [`seedance-2.5-TE-s`](https://yuaiapi.com/pricing/seedance-2.5-TE-s) | 1080P / 4K (預設 1080P) | 5–30 秒 | 提示詞，可選 最多 30 參考圖, 最多 10 參考影片, 最多 10 參考音訊 | 1080p `$0.696`/秒 · 4K `$0.84`/秒 |

### Topaz

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`topaz-video-upscale`](https://yuaiapi.com/pricing/topaz-video-upscale) | 依來源影片與放大倍率 | 依來源影片 | 必填公開 HTTPS 影片 `video_url` | 30 fps 以下含 30：`$0.18` / `$0.36` / `$1.44`/秒。更高影格率：`$0.36` / `$0.72` / `$2.88`/秒。每組依序對應 ≤720p、≤1080p、>1080p |

### Vidu

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`vd1-vidu-q4`](https://yuaiapi.com/pricing/vd1-vidu-q4) | 480p / 720p / 1080p (預設 720p) | 2–16 秒 | 提示詞，可選 最多 10 參考圖, 最多 3 參考音訊 · 必填 duration / aspect_ratio | 480p `$0.9`/次 · 720p `$1.02`/次 · 1080p `$1.14`/次 |

### Wan / HappyWan

| 模型 ID | 解析度 / 輸出 | 單次長度 | 素材前置條件 | 基本價格 |
| --- | --- | --- | --- | --- |
| [`happywan-TE-s`](https://yuaiapi.com/pricing/happywan-TE-s) | 480P / 720P / 1080P (預設 1080P) | 2–45 秒 | 提示詞，可選 最多 50 參考圖, 最多 10 參考影片, 最多 10 參考音訊, 首尾影格 · 必填 duration | 480p `$0.198`/秒 · 720p `$0.396`/秒 · 1080p `$0.684`/秒 |
| [`happywan-TE`](https://yuaiapi.com/pricing/happywan-TE) | 480P / 720P / 1080P (默認 1080P) | 3–45 秒 | 參考圖 ≤50、參考影片 ≤10、參考音訊 ≤10 · 必填 duration | 480p `$4.14`/次 · 720p `$7.2`/次 · 1080p `$12.78`/次 |
| [`wan3.0-TE`](https://yuaiapi.com/pricing/wan3.0-TE) | 720P / 1080P (預設 720P) | 2–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考影片, 最多 5 參考音訊 | 720p `$6`/次 · 1080p `$7.2`/次 |
| [`wan3.0-video-dynamic`](https://yuaiapi.com/pricing/wan3.0-video-dynamic) | 480P / 720P / 1080P (預設 1080P) | 2–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考影片, 最多 5 參考音訊, 首尾影格 | 480p `$0.2052`/秒 · 720p `$0.4104`/秒 · 1080p `$0.8208`/秒，輸入和輸出影片長度合計 |
| [`wan8-wan3.0-2`](https://yuaiapi.com/pricing/wan8-wan3.0-2) | 720p / 1080p (預設 720p) | 5–30 秒 | 提示詞，可選 最多 10 參考圖, 最多 5 參考影片, 最多 5 參考音訊, 首尾影格 · 必填 duration / aspect_ratio | `$10.08`/次 |
| [`sd23-seedance-2.0`](https://yuaiapi.com/pricing/sd23-seedance-2.0) | 480p / 720p (默認 720p) | 4–15 秒 | 公網 HTTPS 參考圖 URL ≤9, 公網 HTTPS 參考影片 URL ≤3, 公網 HTTPS 參考音訊 URL ≤3 · 必填 duration | 480p `2.7`/次 · 720p `5.4`/次 |
| [`sd23-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd23-seedance-2.0-fast) | 720p (默認 720p) | 4–15 秒 | 公網 HTTPS 參考圖 URL ≤9, 公網 HTTPS 參考影片 URL ≤3, 公網 HTTPS 參考音訊 URL ≤3 · 必填 duration | `4.14`/次 + 参考视频 `0.36`/秒 |
| [`seedance-2.5-TE`](https://yuaiapi.com/pricing/seedance-2.5-TE) | 480P / 720P / 1080P / 4K (默認 720P) | 5–30 秒 | 公網 HTTPS 參考圖 URL ≤30, 公網 HTTPS 參考影片 URL ≤10, 公網 HTTPS 參考音訊 URL ≤10 | 480P `3.6`/次 · 720P `4.56`/次 · 1080P `17.76`/次 · 4K `23.76`/次 |
<!-- video-model-catalog:end -->

### 5.1 在售視頻模型逐個說明

請使用 API Key 可見的完整模型 ID。各分組價格以模型詳情頁為準。

<details>
<summary>gemini-omni-1.2-flash</summary>

**適用場景** 適合文生視頻、用首幀定住開場畫面，或用參考圖和參考視頻引導生成。

**成片與參考素材** 360P / 720P / 1080P / 4K · 3–15 秒 · 參考圖 ≤10 · 參考視頻 ≤3 · 首幀

**計費** 按成功任務

- 首幀和參考素材二選一。
- 請省略尾幀、種子、自動畫幅和參考音頻。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gemini-omni-1.2-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | `16:9` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 3–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `360P` / `720P` / `1080P` / `4K` · 默認 `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 360P / 720P / 1080P / 4K · 3–15 秒 · 參考圖 ≤10 · 參考視頻 ≤3 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 首尾幀與普通參考素材分開使用。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gf1-gemini-omni-1.2-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `auto` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 3–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`360P` / `720P` / `1080P` / `4K` · 默認 `720P` | 分辨率 |
| `seed` | `string` | 可選 | — | 隨機種子 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720P / 1080P / 4K · 3–10 秒 · 參考圖 ≤5 · 參考視頻 ≤2

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gf1-gemini-omni-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 3–10 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720P` / `1080P` / `4K` · 默認 `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 2 項 | 公網 HTTPS 參考視頻 URL |

**請求 JSON**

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

**適用場景** 支持文生、單圖生成和單段視頻編輯。

**成片與參考素材** 480p / 720p / 1080p · 1–15 秒 · 參考圖 ≤1 · 參考視頻 ≤1

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `grok-imagine-video` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 畫面比例 |
| `duration` | `number` | 可選 | 1–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 1 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 1 項 | 公網 HTTPS 參考視頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成短片，也可帶最多 7 張參考圖。

**成片與參考素材** 480p / 720p / 1080p · 1–15 秒 · 參考圖 ≤7

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `grok-imagine-video-1.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 畫面比例 |
| `duration` | `number` | 可選 | 1–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 7 項 | 公網 HTTPS 參考圖 URL |

**請求 JSON**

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

**適用場景** 支持文生、單圖生成和單段視頻編輯。

**成片與參考素材** 480p / 720p / 1080p · 1–15 秒 · 參考圖 ≤1 · 參考視頻 ≤1

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gv6-grok-imagine-video` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 畫面比例 |
| `duration` | `number` | 可選 | 1–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 1 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 1 項 | 公網 HTTPS 參考視頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成短片，也可帶最多 7 張參考圖。

**成片與參考素材** 480p / 720p / 1080p · 1–15 秒 · 參考圖 ≤7

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `gv6-grok-imagine-video-1.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `3:2` / `2:3` | 畫面比例 |
| `duration` | `number` | 可選 | 1–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 7 項 | 公網 HTTPS 參考圖 URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480P / 720P / 1080P · 2–45 秒 · 參考圖 ≤50 · 參考視頻 ≤10 · 參考音頻 ≤10 · 首尾幀

**計費** 按秒

- 計費秒數為成片時長加上所有參考視頻的總時長。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `happywan-TE-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`adaptive` / `21:9` / `16:9` / `9:16` / `1:1` / `4:3` / `3:4` · 默認 `adaptive` | 畫面比例 |
| `duration` | `number` | 必填 | 2–45 · 默認 `5` | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | 默認 `true` | 生成音頻 |
| `prompt_extend` | `boolean` | 可選 | 默認 `true` | 改寫提示詞 |
| `resolution` | `string` | 可選 | 建議值：`480P` / `720P` / `1080P` · 默認 `1080P` | 分辨率 |
| `seed` | `number` | 可選 | 0–2147483647 | 隨機種子 |
| `watermark` | `boolean` | 可選 | 默認 `false` | Watermark |
| `reference_image_urls` | `string[]` | 可選 | 最多 50 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞、參考圖或首尾幀生成 720p 短片。

**成片與參考素材** 720p · 5–6 秒 · 參考圖 ≤10 · 首尾幀

**計費** 按成功任務

- 首幀和尾幀須成對提供。
- 首尾幀與普通參考素材分開使用。
- 無參考圖填 5 秒，有參考圖填 6 秒。首尾幀與參考圖二選一。
- 參考素材合計最多 10 個

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kl4-kling-4.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 45000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` | 畫面比例 |
| `duration` | `number` | 必填 | `5` / `6` | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 必填 | 建議值：`720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞、參考圖或首幀生成 720p 短片。

**成片與參考素材** 720p · 5–11 秒 · 參考圖 ≤10 · 首幀

**計費** 按成功任務

- 僅支持首幀。
- 首尾幀與普通參考素材分開使用。
- 無參考圖填 5 或 10 秒，有參考圖填 11 秒。首幀與參考圖二選一。
- 參考素材合計最多 10 個

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kl4-kling-4.0-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 45000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` | 畫面比例 |
| `duration` | `number` | 必填 | `5` / `10` / `11` | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 必填 | 建議值：`720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞生成視頻，可選參考音頻。

**成片與參考素材** 720p · 4–10 秒 · 參考圖 ≤10 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kling-4.0-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `4:3` / `3:4` | 畫面比例 |
| `duration` | `number` | 可選 | 4–10 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 1080p · 5–30 秒 · 參考圖 ≤10 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `MAGI-2` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `integer` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `1080p` · 默認 `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用文字、參考圖或音訊生成，或使用首影格。

**成片與參考素材** 480p / 720p / 1080p / 2K · 4–60 秒 · 參考圖 ≤30 · 參考音訊 ≤5 · 首影格

**計費** 按秒


**使用注意** 首影格與參考圖/參考音訊互斥，不支援尾影格及參考影片。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `pixverse-v7-TE-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 10000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認: `16:9` | 畫面比例 |
| `duration` | `integer` | 可選 | 4–60 · 默認: `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` / `2k` · 默認: `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | HTTPS URL | 公網 HTTPS 首影格圖片 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480P / 720P / 1080P · 3–45 秒 · 參考圖 ≤50 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務


**使用注意** 不支援首尾影格。 2026 年 12 月 18 日庫存提示：480P、4–20 秒有貨，其他規格可能暫時無庫存。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `happywan-TE` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 25000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認: `16:9` | 畫面比例 |
| `duration` | `integer` | 必填 | 3–45 · 默認: `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480P` / `720P` / `1080P` · 默認: `1080P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 50 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 1080p · 5–28 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5

**計費** 按成功任務


**使用注意** 不支援首尾影格。 單個參考素材檔案最多 100 MiB。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `MAGI-2-TE` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認: `16:9` | 畫面比例 |
| `duration` | `integer` | 可選 | 5–28 · 默認: `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `1080p` · 默認: `1080p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 2K / 768P · 5–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `mm4-minimax-h3` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 5–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`2K` / `768P` · 默認 `2K` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 768P / 2K · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 使用尾幀時必須同時傳入首幀。首尾幀與參考素材互斥。傳入首幀時省略 aspect_ratio。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `mm5-minimax-h3` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`adaptive` / `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `adaptive` | 畫面比例 傳入首幀時省略 aspect_ratio。 |
| `duration` | `integer` | 可選 | 4–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `768P` / `2K` · 默認 `768P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞、參考圖或成對的首尾幀生成短片。

**成片與參考素材** 720p · 約 10 秒 · 參考圖 ≤5 · 首尾幀

**計費** 按成功任務

- 首幀和尾幀須成對提供。
- 首尾幀與普通參考素材分開使用。
- 輸出分辨率固定為 720p。
- 每次固定輸出 720p、約 10 秒的成片。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-fast` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 | 輸出時長，單位為秒 每次固定輸出 720p、約 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

```json
{
  "model": "omni-fast",
  "prompt": "A red cube sits on a white table."
}
```

</details>

<details>
<summary>omni-fast-no-water</summary>

**適用場景** 用提示詞、參考圖或成對的首尾幀生成短片。

**成片與參考素材** 720p · 約 10 秒 · 參考圖 ≤5 · 首尾幀

**計費** 按成功任務

- 首幀和尾幀須成對提供。
- 首尾幀與普通參考素材分開使用。
- 輸出分辨率固定為 720p。
- 每次固定輸出 720p、約 10 秒的成片。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-fast-no-water` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 | 輸出時長，單位為秒 每次固定輸出 720p、約 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

```json
{
  "model": "omni-fast-no-water",
  "prompt": "A red cube sits on a white table."
}
```

</details>

<details>
<summary>omni-v2v</summary>

**適用場景** 用已有視頻做參考，生成 720p 短片。

**成片與參考素材** 720p · 約 10 秒 · 參考圖 ≤5 · 參考視頻 ≤2

**計費** 按成功任務

- 須提供參考素材。編輯時還須傳參考圖。
- 輸出分辨率固定為 720p。
- 每次固定輸出 720p、約 10 秒的成片。
- 參考圖和視頻每個最多 8 MB，且不超過 1080p。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-v2v` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 | 輸出時長，單位為秒 每次固定輸出 720p、約 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL 編輯請求需要提供參考圖。 |
| `reference_videos` | `string[]` | 可選 | 最多 2 項 | 公網 HTTPS 參考視頻 URL |

**請求 JSON**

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

**適用場景** 用已有視頻做參考，生成 720p 短片。

**成片與參考素材** 720p · 約 10 秒 · 參考圖 ≤5 · 參考視頻 ≤2

**計費** 按成功任務

- 須提供參考素材。編輯時還須傳參考圖。
- 輸出分辨率固定為 720p。
- 每次固定輸出 720p、約 10 秒的成片。
- 參考圖和視頻每個最多 8 MB，且不超過 1080p。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `omni-v2v-no-water` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 | 輸出時長，單位為秒 每次固定輸出 720p、約 10 秒的成片。 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL 編輯請求需要提供參考圖。 |
| `reference_videos` | `string[]` | 可選 | 最多 2 項 | 公網 HTTPS 參考視頻 URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p / 1080p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 使用尾幀時必須同時傳入首幀。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 畫面比例 |
| `duration` | `integer` | 可選 | 4–15 | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` · 默認 `480p` | 分辨率 |
| `seed` | `integer` | 可選 | — | 隨機種子 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 使用尾幀時必須同時傳入首幀。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.0-fast` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 畫面比例 |
| `duration` | `integer` | 可選 | 4–15 | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認 `480p` | 分辨率 |
| `seed` | `integer` | 可選 | — | 隨機種子 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 使用尾幀時必須同時傳入首幀。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.0-mini` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 畫面比例 |
| `duration` | `integer` | 可選 | 4–15 | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認 `480p` | 分辨率 |
| `seed` | `integer` | 可選 | — | 隨機種子 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p / 1080p · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10 · 首尾幀

**計費** 按成功任務

- 使用尾幀時必須同時傳入首幀。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd11-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | 畫面比例 |
| `duration` | `integer` | 可選 | 4–30 | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` · 默認 `480p` | 分辨率 |
| `seed` | `integer` | 可選 | — | 隨機種子 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 首尾幀與普通參考素材分開使用。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 首尾幀與普通參考素材分開使用。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.0-fast` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須有首幀。首尾幀與參考素材二選一。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.0-mini` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默認 `16:9` | 畫面比例 |
| `duration` | `integer` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p / 1080p · 5–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成視頻，可選參考音頻。

**成片與參考素材** 480p / 720p · 5–30 秒 · 參考圖 ≤10 · 參考音頻 ≤5

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 5–30 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5

**計費** 按秒

- 輸出分辨率固定為 720p。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5-flash-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p / 1080p · 5–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd14-seedance-2.5-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd16-seedance-2.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p · 5–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd16-seedance-2.0-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 5–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd16-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd17-seedance-2.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720P · 5–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd17-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | 5–30 · 默認 `5` | 輸出時長，單位為秒 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |
| `resolution` | `string` | 可選 | `720P` | 分辨率 |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p / 1080p / 4K · 5–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd17-seedance-2.5-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `21:9` / `3:4` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 5–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` / `4K` · 默認 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成視頻，可選參考音頻。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考音頻 ≤3

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.0-mini-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | 建議值：`16:9` / `9:16` / `4:3` / `1:1` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成視頻，可選參考音頻。

**成片與參考素材** 720p · 5–30 秒 · 參考圖 ≤30 · 參考音頻 ≤10

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | 建議值：`16:9` / `9:16` / `4:3` / `3:4` / `21:9` / `1:1` | 畫面比例 |
| `duration` | `number` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成視頻，可選參考音頻。

**成片與參考素材** 720p · 4–30 秒 · 參考圖 ≤10 · 參考音頻 ≤5

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.5-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | 建議值：`16:9` / `9:16` / `4:3` / `3:4` / `21:9` / `1:1` | 畫面比例 |
| `duration` | `number` | 必填 | 4–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p / 1080p / 4K · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd23-seedance-2.5-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` / `1080p` / `4K` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 5–30 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd26-seedance-2.5-flash` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `4:3` / `1:1` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 可選 | 5–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p / 1080p · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10 · 首尾幀

**計費** 按秒

- 首幀和尾幀須成對提供。
- 首尾幀與普通參考素材分開使用。
- 部分線路會限制 1080p、畫幅或首尾幀。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd26-seedance-2.5-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–30 · 默認 `4` | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd27-seedance-2.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd27-seedance-2.0-fast` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd27-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 1080p · 4–15 秒 · 參考圖 ≤5 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務

- 參考素材合計最多 11 個

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd7-seedance-2.0-1080p` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `resolution` | `string` | 可選 | `1080p` | 分辨率 |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–15 秒 · 參考圖 ≤5 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務

- 參考素材合計最多 11 個

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd7-seedance-2.0-720p` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 | 輸出時長，單位為秒 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `reference_image_urls` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `resolution` | `string` | 可選 | `720p` | 分辨率 |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 5–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務

- 輸出分辨率固定為 720p。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd8-seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 5–30 · 默認 `30` | 輸出時長，單位為秒 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p / 1080p / 4K · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按秒

- 參考素材合計最多 50 個

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `sd8-seedance-2.5-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` / `4K` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 首尾幀與普通參考素材分開使用。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0-fast` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480p / 720p · 4–15 秒 · 參考圖 ≤9 · 參考視頻 ≤3 · 參考音頻 ≤3 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 首尾幀與普通參考素材分開使用。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0-mini` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–15 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 用文字生成，或通過參考圖控制畫面。

**成片與參考素材** 720P · 5–15 秒 · 參考圖 ≤9

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.0-t` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | `5` / `10` / `15` · 默認 `5` | 輸出時長，單位為秒 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `resolution` | `string` | 可選 | `720P` | 分辨率 |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | 最多 20000 字符 | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · 默認 `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 4–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720p · 4–30 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-flash-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 4–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 480p / 720p / 1080p / 4k · 4–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按秒

- 參考素材合計最多 50 個

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `duration` | `number` | 可選 | 4–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` / `1080p` / `4k` · 默認 `720p` | 分辨率 |
| `aspect_ratio` | `string` | 可選 | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |

**請求 JSON**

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

**適用場景** 用文字生成，或通過參考圖控制畫面。

**成片與參考素材** 720P · 5–15 秒 · 參考圖 ≤9

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-t` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 可選 | `5` / `10` / `15` · 默認 `5` | 輸出時長，單位為秒 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `resolution` | `string` | 可選 | `720P` | 分辨率 |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 1080P / 4K · 5–30 秒 · 參考圖 ≤30 · 參考視頻 ≤10 · 參考音頻 ≤10

**計費** 按秒


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `seedance-2.5-TE-s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` | 畫面比例 |
| `duration` | `number` | 可選 | 5–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`1080P` / `4K` · 默認 `1080P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 放大已有視頻或提高幀率。

**成片與參考素材** 隨源視頻時長

**計費** 按視頻秒數計費，單價隨輸出分辨率和目標幀率變化

- 提供公網 HTTPS 視頻，放大倍率和目標幀率用字符串。輸出時長與源視頻一致。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `topaz-video-upscale` | 填寫本頁顯示的模型 ID。 |
| `target_fps` | `string` | 可選 | 建議值：`source` / `24` / `25` / `30` / `48` / `50` / `60` · 默認 `source` | 成片幀率 |
| `topaz_model` | `string` | 可選 | 建議值：`Proteus` / `Artemis HQ` / `Artemis MQ` / `Artemis LQ` / `Gaia HQ` / `Gaia CG` / `Nyx` / `Nyx Fast` / `Nyx XL` / `Nyx HF` · 默認 `Proteus` | 放大模型 |
| `upscale_factor` | `string` | 可選 | 建議值：`1` / `2` / `3` / `4` · 默認 `2` | 放大倍率 |
| `video_url` | `string` | 必填 | — | 源視頻的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 將參考圖生成視頻，可附帶參考音頻。

**成片與參考素材** 480p / 720p / 1080p · 2–16 秒 · 參考圖 ≤10 · 參考音頻 ≤3

**計費** 按成功任務

- 須提供參考素材。編輯時還須傳參考圖。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `vd1-vidu-q4` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫面比例 |
| `duration` | `number` | 必填 | 2–16 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`480p` / `720p` / `1080p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 用提示詞生成，或用參考視頻引導成片。

**成片與參考素材** 720P / 1080P · 2–30 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5

**計費** 按成功任務


| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `wan3.0-TE` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `adaptive` | 畫面比例 |
| `duration` | `number` | 可選 | 2–30 · 默認 `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720P` / `1080P` · 默認 `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 480P / 720P / 1080P · 2–30 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5 · 首尾幀

**計費** 按秒

- 計費秒數為成片時長加上所有參考視頻的總時長。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `wan3.0-video-dynamic` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | 建議值：`adaptive` / `21:9` / `16:9` / `9:16` / `1:1` / `4:3` / `3:4` · 默認 `adaptive` | 畫面比例 |
| `duration` | `number` | 可選 | 2–30 · 默認 `5` | 輸出時長，單位為秒 |
| `file_url` | `string` | 可選 | — | 文件的公網 HTTPS URL 需要設置 prompt_extend=true。 |
| `generate_audio` | `boolean` | 可選 | — | 生成音頻 |
| `link_url` | `string` | 可選 | — | 網頁的公網 HTTPS URL 需要設置 prompt_extend=true。 |
| `prompt_extend` | `boolean` | 可選 | 默認 `true` | 改寫提示詞 |
| `resolution` | `string` | 可選 | 建議值：`480P` / `720P` / `1080P` · 默認 `1080P` | 分辨率 |
| `seed` | `number` | 可選 | -1–2147483647 | 隨機種子 |
| `watermark` | `boolean` | 可選 | 默認 `false` | Watermark |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

**適用場景** 支持文生，也可用首尾幀控制鏡頭起止。

**成片與參考素材** 720p / 1080p · 5–30 秒 · 參考圖 ≤10 · 參考視頻 ≤5 · 參考音頻 ≤5 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 首尾幀與普通參考素材分開使用。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `wan8-wan3.0-2` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | 建議值：`16:9` / `9:16` / `1:1` | 畫面比例 |
| `duration` | `number` | 必填 | 5–30 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | 建議值：`720p` / `1080p` · 默認 `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考視頻 URL |
| `reference_audios` | `string[]` | 可選 | 最多 5 項 | 公網 HTTPS 參考音頻 URL |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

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

480p，4–45 秒，默認 5 秒；最多 6 張參考圖、支持首尾幀。

**計費** 4.68 / 次

- 尾幀需要搭配首幀。
- 僅支持 480p，最多 6 張參考圖，不支持參考視頻或音頻。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kling-4.5` | 模型 ID |
| `prompt` | `string` | 必填 | — | 提示詞 |
| `duration` | `number` | 可選 | 4–45 · 默認 `5` | 成片時長（秒） |
| `aspect_ratio` | `string` | 可選 | `16:9` / `9:16` / `1:1` · 默認 `16:9` | 畫幅 |
| `resolution` | `string` | 可選 | `480p` · 默認 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | ≤6 | 公網 HTTPS 參考圖地址 |
| `first_image_url` | `string` | 可選 | — | 公網 HTTPS 首幀地址 |
| `last_image_url` | `string` | 可選 | — | 公網 HTTPS 尾幀地址 |

**請求 JSON**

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

480p / 1080p，4–45 秒，默認 5 秒；參考圖與首尾幀合計最多 2 張。

**計費** 480p 0.264 / 秒，1080p 0.78 / 秒

- 尾幀需要搭配首幀。
- 參考圖和首尾幀合計最多 2 張。參考圖第一張作為首幀，第二張作為尾幀。不支持參考視頻和音頻。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `kling-4.5-s` | 模型 ID |
| `prompt` | `string` | 必填 | — | 提示詞 |
| `duration` | `number` | 可選 | 4–45 · 默認 `5` | 成片時長（秒） |
| `aspect_ratio` | `string` | 可選 | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` · 默認 `16:9` | 畫幅 |
| `resolution` | `string` | 可選 | `480p` / `1080p` · 默認 `480p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | ≤2 | 公網 HTTPS 參考圖地址 |
| `first_image_url` | `string` | 可選 | — | 公網 HTTPS 首幀地址 |
| `last_image_url` | `string` | 可選 | — | 公網 HTTPS 尾幀地址 |

**請求 JSON**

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

原生 720p、24fps、有聲，4–30 秒，默認 4 秒；最多 20 圖、5 視頻、5 音頻，支持視頻續寫。

**計費** 0.072 / 秒

- 尾幀需要搭配首幀。
- 原生 720p、24 幀/秒、有聲輸出，無需傳 resolution。
- 提示詞可通過 @Image1、@Video1、@Audio1 綁定素材。首尾幀可與多模態參考同時使用。
- 通過 previous_video 傳入前序視頻的公網 HTTPS 地址續寫視頻。
- 寫實暴力、槍械或爆炸內容可能導致生成失敗。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `muse-video-2.0` | 模型 ID |
| `prompt` | `string` | 必填 | — | 提示詞 |
| `duration` | `number` | 可選 | 4–30 · 默認 `4` | 成片時長（秒） |
| `aspect_ratio` | `string` | 可選 | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | 畫幅 |
| `reference_image_urls` | `string[]` | 可選 | ≤20 | 公網 HTTPS 參考圖地址 |
| `reference_videos` | `string[]` | 可選 | ≤5 | 公網 HTTPS 參考視頻地址 |
| `reference_audios` | `string[]` | 可選 | ≤5 | 公網 HTTPS 參考音頻地址 |
| `previous_video` | `string` | 可選 | — | 公網 HTTPS 前序視頻地址，用於續寫 |
| `camera_movement` | `string` | 可選 | `pan_left` / `zoom_in` / `orbit` / `tracking_shot` / `static` | 自由文本運鏡說明 |
| `custom_skill` | `string` | 可選 | — | 自定義調度說明 |
| `custom_style` | `string` | 可選 | — | 自定義畫風說明 |
| `mute_voice` | `boolean` | 可選 | 默認 `false` | true 時人物靜音，保留環境音和音樂 |
| `negative_prompt` | `string` | 可選 | — | 負面提示詞 |
| `seed` | `integer` | 可選 | — | 整數隨機種子 |
| `skill_preset` | `string` | 可選 | — | 逗號分隔多個運鏡技能，none 禁用 |
| `style` | `string` | 可選 | — | 自由文本風格 |
| `style_preset` | `string` | 可選 | `cinematic_realistic` / `2d_anime` / `3d_xianxia` / `american_comic` / `cyberpunk_neon` / `cyberpunk_noir` / `dark_ink_wuxia` / `ecommerce_ugc` / `none` | 畫風預設，支持別名 |
| `first_image_url` | `string` | 可選 | — | 公網 HTTPS 首幀地址 |
| `last_image_url` | `string` | 可選 | — | 公網 HTTPS 尾幀地址 |

**請求 JSON**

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

**適用場景** 生成不超過 60 秒的有聲視頻，或從短視頻末尾續寫。輸出為 720p、24 幀/秒。

**成片與參考素材** 720p · 1–60 秒 · 參考圖 ≤4 · 參考視頻 ≤1 · 首尾幀

**計費** 按成功任務

- 傳尾幀時必須同時傳首幀。
- 續寫需提供一段公網 MP4，成片總時長鬚比源片至少多 1 秒。

| 參數 | 類型 | 必填 | 約束與默認值 | 說明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | `muse-video-60s` | 填寫本頁顯示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 寫清主體、動作、光線和鏡頭。支持中文和英文提示詞。 |
| `aspect_ratio` | `string` | 可選 | 建議值：`16:9` / `9:16` / `1:1` / `4:3` / `3:4` | 橫屏用 16:9，豎屏用 9:16，方形用 1:1。成片為 720p、24 幀/秒。 |
| `camera_movement` | `string` | 可選 | 建議值：`pan_left` / `zoom_in` / `orbit` / `tracking_shot` / `static` | 可直接寫鏡頭怎麼動，也可用 pan_left（左搖）、zoom_in（推進）或 orbit（環繞）。 |
| `custom_skill` | `string` | 可選 | — | 在運鏡預設之外補充機位或調度要求。 |
| `custom_style` | `string` | 可選 | — | 在畫風預設之外補充畫面細節。 |
| `duration` | `number` | 可選 | 1–60 · 預設 `60` | 單位為秒。續寫時填源片與新增片段相加後的總時長。 |
| `mute_voice` | `boolean` | 可選 | 默認 `false` | 人物靜音 設為 true 時靜音人物配音，保留環境聲和音樂。 |
| `negative_prompt` | `string` | 可選 | — | 寫出希望排除的元素，例如模糊、水印或文字。 |
| `seed` | `integer` | 可選 | — | 配合相同提示詞和畫幅複用種子可提高構圖一致性；省略時隨機選取。 |
| `skill_preset` | `string` | 可選 | — | 可用 occlusion_wipe 做遮擋轉場，或用 micro_drama_hook 突出開場。 多個預設以英文逗號分隔。傳 none 可關閉預設。 |
| `style` | `string` | 可選 | — | 可自由描述畫面風格，或從 style_preset 選預設。 |
| `style_preset` | `string` | 可選 | 建議值：`cinematic_realistic` / `2d_anime` / `3d_xianxia` / `american_comic` / `cyberpunk_neon` / `cyberpunk_noir` / `dark_ink_wuxia` / `ecommerce_ugc` / `none` | 選擇畫風預設，自定義畫風時可傳 none。 |
| `reference_image_urls` | `string[]` | 可選 | 最多 4 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 1 項 | 續寫時傳一段公網可訪問的 HTTPS MP4。 |
| `first_image_url` | `string` | 可選 | — | 首幀圖片的公網 HTTPS URL |
| `last_image_url` | `string` | 可選 | — | 尾幀圖片的公網 HTTPS URL |

**請求 JSON**

```json
{
  "model": "muse-video-60s",
  "prompt": "A red cube sits on a white table.",
  "duration": 60
}
```

- 30 秒以內建議使用 `muse-video-2.0`。原生 720p，無需傳入 `resolution`。

</details>


<details>
<summary>sd23-seedance-2.0</summary>

**適用場景** 用文字生成，或使用參考素材引導畫面。

**成片與參考素材** 480p / 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**Billing** 按成功任務

**Price** 480p 2.7 / 720p 5.4

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | — | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480p` / `720p` · 默認: `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考影片 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音訊 URL |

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

- 不支援首尾影格。

</details>

<details>
<summary>sd23-seedance-2.0-fast</summary>

**適用場景** 用文字生成，或使用參考素材引導畫面。

**成片與參考素材** 720p · 4–15 秒 · 参考图 ≤9 · 参考视频 ≤3 · 参考音频 ≤3

**Billing** 按成功任務計費，參考影片另按 0.36 虛擬幣/秒

**Price** 4.14/task + 0.36/s reference video

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | — | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 必填 | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | 畫面比例 |
| `duration` | `number` | 必填 | 4–15 | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `720p` · 默認: `720p` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 9 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考影片 URL |
| `reference_audios` | `string[]` | 可選 | 最多 3 項 | 公網 HTTPS 參考音訊 URL |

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

- 不支援首尾影格。
- 参考视频按 0.36 虚拟币/秒加收。

</details>

<details>
<summary>seedance-2.5-TE</summary>

**適用場景** 用文字生成，或使用參考素材引導畫面。

**成片與參考素材** 480P / 720P / 1080P / 4K · 5–30 秒 · 参考图 ≤30 · 参考视频 ≤10 · 参考音频 ≤10

**Billing** 按成功任務

**Price** 480P 3.6 / 720P 4.56 / 1080P 17.76 / 4K 23.76

| 参数 | 类型 | 必填 | 约束与默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | `string` | 必填 | — | 填写本页显示的模型 ID。 |
| `prompt` | `string` | 必填 | — | 文本提示詞 |
| `aspect_ratio` | `string` | 可選 | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `adaptive` · 默認: `16:9` | 畫面比例 |
| `duration` | `number` | 可選 | 5–30 · 默認: `5` | 輸出時長，單位為秒 |
| `resolution` | `string` | 可選 | `480P` / `720P` / `1080P` / `4K` · 默認: `720P` | 分辨率 |
| `reference_image_urls` | `string[]` | 可選 | 最多 30 項 | 公網 HTTPS 參考圖 URL |
| `reference_videos` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考影片 URL |
| `reference_audios` | `string[]` | 可選 | 最多 10 項 | 公網 HTTPS 參考音訊 URL |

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

- 不支援首尾影格。
- 4K 僅支援 16:9、1:1 或 9:16。

</details>
## 6. 常見問題

- `401`：檢查 API Key 是否完整；`403` 或模型不可用：檢查 Key 的群組與模型限制。
- 參數錯誤：檢查完整模型 ID、時長、解析度與素材位址；素材必須可由服務端存取。
- 逾時、`503` 或長時間等待：優先查詢原任務；沒有任務 ID 時以相同編號和相同參數重試，避免重複產生。
- 餘額不足：儲值後繼續查詢原任務。

<details>
<summary>圖片介面（需要時展開）</summary>

圖片產生是同步介面，和影片任務的輪詢流程不同：

- 文生圖：`POST /v1/images/generations`
- 圖片編輯：`POST /v1/images/edits`
- 每次只請求 `n=1`
- 成功結果讀取 `data[0].url` 或 `data[0].b64_json`

### 「生图按次」群組的解析度

請在文生圖 JSON 中傳入 `size`。編輯圖片時，請使用表單欄位 `size`。常用值為 `1024x1024`（1K）、`2048x2048`（2K）和 `4096x4096`（4K）。實際支援的尺寸依模型而異。

例如，使用該群組的 Key 呼叫 `gpt-image-2.5-sunburst` 時，可傳入 `"size": "2048x2048"` 以要求 2K。服務會依模型和尺寸自動選擇路線。一般版 `gpt-image-2.5` 和 `gpt-image-2.6` 目前在此群組僅支援 1K。要求的模型和尺寸若無可用路線，API 會傳回 `503`。

| 模型 | 固定檔位 |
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

圖片按實際成功產生的張數計費，並套用你所屬分組的倍率。即時金額請查看[模型廣場](/pricing)。

`grok-4.5` 是文字模型；`grok-imagine-image` 與 `grok-imagine-image-quality` 是圖片模型；`grok-imagine-video` 與 `grok-imagine-video-1.5` 是非同步影片模型。請始終使用準確模型 ID 與對應介面。

```bash
curl --fail-with-body -X POST "$YUAPI_MEDIA_BASE_URL/images/generations" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2-1k",
    "prompt": "雨後城市街道的電影感夜景，真實攝影，無文字",
    "n": 1,
    "response_format": "url"
  }'
```

```bash
curl --fail-with-body -X POST "$YUAPI_MEDIA_BASE_URL/images/edits" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -F "model=gpt-image-2-1k" \
  -F "prompt=保留主體結構，改為高級雜誌封面風格，無文字" \
  -F "image=@./input.png" \
  -F "n=1" \
  -F "response_format=url"
```

結果 URL 可能有有效期限。需要長期保存時，請及時下載到自己的受控儲存空間，並遵守素材版權與隱私要求。

</details>

## 7. GPT-6.3 Astra 文字呼叫

使用群組內可呼叫 `gpt-6.3-astra` 的 API Key。範例沿用前文的 `YUAPI_BASE_URL` 和 `YUAPI_API_KEY`。

```bash
curl --fail-with-body "$YUAPI_BASE_URL/responses" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-6.3-astra","input":"用三句話介紹這款模型","reasoning":{"effort":"low"},"max_output_tokens":512}'
```

| 端點 | 文字輸入 | 推理等級 | 輸出上限參數 |
| --- | --- | --- | --- |
| `POST /v1/responses` | `input` | `reasoning.effort` | `max_output_tokens` |
| `POST /v1/chat/completions` | `messages` | `reasoning_effort` | `max_completion_tokens` |

推理等級有 `low`、`medium`、`high`、`xhigh`、`max`。從舊版用戶端遷移時，移除 `reasoning.mode`。模型的上下文視窗為 1,050,000 token，最大輸入為 922,000 token，最大輸出為 128,000 token。

### 7.1 Fast 模式

在任一端點的請求 JSON 最上層加入 `"service_tier": "fast"`。`"priority"` 也可請求 Fast 模式。渠道需支援 Fast 並允許透傳 `service_tier`。從舊版用戶端遷移時，將 `"ultrafast"` 改為 `"fast"`，或省略該欄位以使用預設等級。

Fast 沿用站內目前的模型計費規則。若回應顯示 `"service_tier": "priority"`，表示該次請求實際使用了 Fast。

### 7.2 原生 Responses 工具與媒體輸入

使用 `POST /v1/responses` 與支援所需能力的 OpenAI 相容渠道。閘道保留函式、自訂工具、`async`、Tool Search、MCP 和 Apply Patch 等原生欄位。工具的執行位置由工具定義決定，實際可用性取決於模型與渠道。

- **多代理預覽**可透過 HTTP 傳入 `multi_agent: {"enabled":true,"max_concurrent_subagents":2}`，閘道會加入所需的 OpenAI Beta 標頭。應用程式可在串流結束後提交工具結果。
- **持續推理**將 `reasoning.experimental.persistent.deadline` 轉送到原生渠道。一般渠道尚未開放背景回應查詢與取消，仍適用閘道連線時限。
- **音訊理解**可使用帶有 `audio_url` 的內聯 `input_audio`。也可以用同一把 Key 上傳 WAV 或 MP3，再使用站內 `file_id`，閘道會將它展開成內聯音訊。
- **影片理解**可轉送用戶端模式的 `video_read`、`input_video_reference`，以及用戶端回傳的影格與音訊。由應用程式讀取影片，託管影片上傳暫未接入。
- **Code Interpreter** 需要在啟用託管工具路由的群組中，於原生渠道啟用 `code_interpreter`，並設定每千個容器的價格。傳入內聯文字、`store: false` 和 `{"type":"code_interpreter","container":{"type":"auto","memory_limit":"1g"}}`。依該次回應回報的不同容器 ID 計數。容器檔案下載暫未開放。

## 文件上傳與檢索

群組啟用暫存檔案功能後，可呼叫 `POST /v1/files`。支援 UTF-8 的 TXT、Markdown、CSV、JSON、含文字層的 PDF、WAV 和 MP3。單次請求可重複提交 `file`，檔案總量上限為 64 MiB。同一帳號下未到期的檔案總量上限亦為 64 MiB，檔案保留 24 小時。

```sh
curl "$BASE_URL/v1/files" -H "Authorization: Bearer $YUCORE_API_KEY" \
  -F purpose=user_data -F file=@report.pdf -F file=@notes.txt
```

單檔回傳 `id`，多檔回傳 `data[].id`。呼叫 `POST /v1/responses` 時，在 `user` 訊息的 `content` 陣列加入 `{"type":"input_file","file_id":"上傳回傳的 ID"}`，並使用原本的 Key。閘道會擷取 PDF 文字，再依一般輸入審核與計費，仍受模型上下文上限限制。純掃描檔需要先做 OCR。用完可呼叫 `DELETE /v1/files/{file_id}` 提前刪除。

WAV 和 MP3 使用 `{"type":"input_audio","file_id":"上傳回傳的 ID"}`。請選擇支援 Responses 音訊理解的模型與渠道，展開後的 JSON 仍受請求主體上限約束。

跨文件檢索可透過 `file_search` 使用已授權的向量庫。傳入已授權的 `vector_store_ids`、內聯 `input` 與 `store: false`。暫存檔案不會自動加入向量庫。渠道與模型皆須支援此工具。

### 原生 Token 計數與網路搜尋

已啟用計數的模型可以呼叫 `POST /v1/responses/input_tokens`，傳入 `{"model":"模型名稱","input":"待計數內容"}`。Claude 使用 `POST /v1/messages/count_tokens`，Gemini 使用 `POST /v1beta/models/{model}:countTokens`，請求內容分別遵循對應協定。是否可用取決於 Key 的群組和模型權限，原生計數不產生生成扣費。

以下是已授權模型使用 `POST /v1/responses` 發起網路搜尋的範例。搜尋呼叫和模型用量按現有設定計費。

```json
{
  "model": "gpt-6.3-astra",
  "input": "搜尋 example.com 的網頁標題。",
  "tools": [{"type": "web_search"}],
  "tool_choice": {"type": "web_search"},
  "store": false
}
```

GPT 和 Claude 原生渠道預設支援函式呼叫、Token 計數和暫存檔案輸入，仍須模型支援及目前 Key 的存取權。GPT 的 Responses WebSocket 需要渠道支援。Claude 的網頁讀取（`web_fetch`）和工具搜尋（`tool_search`）無需額外授權。網路搜尋和程式碼執行需要渠道授權，可在 `POST /v1/messages` 中宣告 `{"type":"web_search_20250305","name":"web_search"}` 或 `{"type":"code_execution_20250825","name":"code_execution"}`。GPT 的搜尋、檔案檢索、程式碼解譯器、託管 Shell 和圖片生成按渠道授權，本機 Shell 無需此授權。託管 Shell 使用 `store: false`、內嵌文字和 `{"type":"shell","environment":{"type":"container_auto"}}`，無法引用現有容器。請以 Key 的「API 能力與接入範例」為準。

### Gemini SDK 模型探索

Gemini SDK 可用 `GET /v1beta/models` 列出目前 Key 可用的模型，再以 `GET /v1beta/models/{model}` 查詢單一模型。兩種請求皆支援 `x-goog-api-key` 和 Bearer 驗證。`name` 以 `models/` 開頭，後面保留平台模型名稱與 `-c` 等別名。可從 `supportedGenerationMethods` 查看該模型可呼叫的生成、串流、Embedding 或原生 Token 計數方法。

### Gemini 工具呼叫

Gemini 原生渠道預設開放函式呼叫、`countTokens`、Interactions、網址上下文與程式碼執行。模型用量按原規則計費。實際支援的工具組合取決於所選模型。

| 功能 | generateContent 的 tools 陣列項目 | Interactions 的 tools 陣列項目 | 渠道要求 |
| --- | --- | --- | --- |
| 網址上下文 | `{"urlContext":{}}` | `{"type":"url_context"}` | 預設開放 |
| 程式碼執行 | `{"codeExecution":{}}` | `{"type":"code_execution"}` | 預設開放 |
| Google 搜尋 | `{"googleSearch":{}}` | `{"type":"google_search"}` | 需開啟搜尋，可能另收費 |
| Google 地圖 | `{"googleMaps":{}}` | `{"type":"google_maps"}` | 需開啟地圖，可能另收費 |
| 檔案檢索 | `{"fileSearch":{"fileSearchStoreNames":["fileSearchStores/example"]}}` | `{"type":"file_search","file_search_store_names":["fileSearchStores/example"]}` | 僅限渠道授權的共用資料庫 |

使用 Chat 相容介面時，可在 `extra_body.google.tools` 傳入上表的 generateContent 工具陣列。多工具請求需要同一渠道支援所有工具。續接互動時使用原本的渠道與金鑰。

在原生 `generateContent` 或 `streamGenerateContent` 請求中，使用 `tools[].functionDeclarations` 宣告用戶端函式。執行 `functionCall` 後，將包含 `thoughtSignature` 的完整模型訊息放回歷程，再以 `functionResponse` 提交結果。模型回傳呼叫 `id` 時，結果須使用相同的 `id`。支援串流函式參數的模型可以設定 `toolConfig.functionCallingConfig.streamFunctionCallArguments`。

使用 `/v1/chat/completions` 時，請保留助理完整的 `tool_calls`，包括回傳的 `extra_content.google`，再用相符的 `tool_call_id` 提交結果。使用 `/v1/responses` 時，請回傳完整的 `function_call` 項目，以及相同 `call_id` 的 `function_call_output`。串流 Responses 可在 `response.output_item.done` 取得完整呼叫。Google Search、URL Context 等託管工具請使用支援的 Gemini 原生渠道。

### Claude Files 與 Messages

在已啟用 Claude Files 的群組，向 `POST /v1/files` 提交 multipart 欄位 `file`，並傳入 `anthropic-version: 2023-06-01` 和 `x-api-key` 或 Bearer Key。服務端透過 `CLAUDE_INPUT_FILE_GROUPS` 設定允許的群組。支援 PDF、PNG、JPEG、GIF、WebP 和 UTF-8 文字。帳號內有效的暫存輸入檔案合計最多 64 MiB，檔案保留 24 小時。

使用上傳時的 Key，在 `/v1/messages` 的使用者訊息中送出 `{"type":"document","source":{"type":"file","file_id":"上傳回傳的 ID"}}`。圖片使用 `image` 作為外層 `type`。閘道會將檔案展開為 Claude 原生輸入，並選擇目前群組的原生 Claude 渠道。展開後仍受請求大小與模型上下文限制。已啟用原生計數的渠道可在 `/v1/messages/count_tokens` 使用相同引用。

### Gemini Interactions

在 API Key 的接入資訊中查看哪些模型支援 `POST /v1beta/interactions`。請求標頭使用 `x-goog-api-key` 或 `Authorization: Bearer`，模型填寫站內名稱。

```json
{"model":"gemini-example-c","input":"Summarize this in one sentence.","store":true}
```

文字請求可宣告由客戶端執行的 `function` 工具。加上 `stream: true` 可透過 SSE 接收增量，並從 `interaction.completed` 取得最終用量。使用建立時的 Key 呼叫 `GET /v1beta/interactions/{id}` 讀取已完成的互動，或在下一次建立請求中以 `previous_interaction_id` 傳入回傳的 `id` 續接同一模型。`DELETE /v1beta/interactions/{id}` 刪除已儲存的互動。`store: false` 只回傳本次結果。建立沿用目前模型的計費和 Token 調整，讀取和刪除不計生成費用。背景工作、串流續傳和多媒體輸入尚未開放。

使用 `GET /v1/files` 查看檔案，`GET /v1/files/{id}` 查看中繼資料，`DELETE /v1/files/{id}` 提前刪除。清單可透過 `next_page` 繼續分頁。暫存輸入檔案適用於 Messages 附件，程式碼執行容器與產物下載需要獨立的服務能力。

## 音樂與音訊 API
按 `MUSIC` 分組建立 API Key 並放入 `YUAI_API_KEY`。先用 `POST /v1/music/quote` 傳入相同的 JSON 查詢價格，再提交到 `POST /v1/music`。保存回傳的 `id`，每 5 秒查詢 `GET /v1/music/{id}`。狀態到 `completed` 後，使用同一帳號的 API Key 下載 `data` 数組中的每個 `url`。若提交超時，使用原来的 `Idempotency-Key` 和相同參數查詢原任務。`async: false` 最多等待 25 秒，然後仍可用任務 ID 继续查詢。
```bash
curl https://vip.yuaiapi.com/v1/music \
  -H "Authorization: Bearer $YUAI_API_KEY" \
  -H "Idempotency-Key: demo-music-001" \
  -H "Content-Type: application/json" \
  -d '{"model":"elevenlabs-sound-effects-v2","prompt":"A soft wooden click","duration":"0.5"}'

curl "https://vip.yuaiapi.com/v1/music/$TASK_ID" \
  -H "Authorization: Bearer $YUAI_API_KEY"
```
### 計費
成功後扣除 `billing.charged_amount`，任務失败则退回預留額度。金额單位與站內其他模型一致。輸入分钟按 `duration_minutes` 計算，请填寫來源音訊真實時長。
| 模型 | 計費方式 |
| --- | --- |
| `elevenlabs-audio-isolation` | 4.032 / 輸入分钟 |
| `elevenlabs-music` | 按時長與格式分档 |
| `elevenlabs-sound-effects-v2` | 按時長與格式分档 |
| `elevenlabs-sound-effects-v3` | 按時長與格式分档 |
| `elevenlabs-voice-changer` | 4.032 / 輸入分钟 |
| `lyria-3-pro` | 0.84 / 成功任務 |
| `lyria-3.5` | 0.60 / 成功任務 |
| `minimax-audio-music-3.0` | 0.588 / 成功任務 |
| `suno-v6` | 0.84 / 成功任務 |
| `suno-v6-mini` | 0.60 / 成功任務 |
| `suno-v6-wild` | 0.84 / 成功任務 |

#### `elevenlabs-music`
| 秒 | 格式 | 價格 / 成功任務 |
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
| 秒 | 格式 | 價格 / 成功任務 |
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
| 秒 | 格式 | 價格 / 成功任務 |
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

### 模型參數

#### `elevenlabs-audio-isolation`
```json
{"model": "elevenlabs-audio-isolation", "audio_url": "https://example.com/recording.mp3", "duration_minutes": 1}
```

- `audio_url` · 必填
- `duration_minutes` · 必填 · 0.077–…
- `n` · 選填 · 1–1

#### `elevenlabs-music`
```json
{"model": "elevenlabs-music", "prompt": "Gentle rain on a window", "duration": "30"}
```

- `duration` · 選填 · `10` · `30` · `60` · `120` · `180` · 預設 `"30"`
- `force_instrumental` · 選填 · 預設 `false`
- `n` · 選填 · 1–1
- `output_format` · 選填 · `mp3` · `mp3_hq` · 預設 `"mp3"`
- `prompt` · 必填 · 1–4000 字
- `seed` · 選填 · 0–…

#### `elevenlabs-sound-effects-v2`
```json
{"model": "elevenlabs-sound-effects-v2", "prompt": "Gentle rain on a window", "duration": "5"}
```

- `duration` · 選填 · `0.5` · `1` · `2` · `3` · `4` · `5` · `6` · `7` · `8` · `9` · `10` · `11` · `12` · `13` · `14` · `15` · `16` · `17` · `18` · `19` · `20` · `21` · `22` · 預設 `"5"`
- `loop` · 選填 · 預設 `false`
- `n` · 選填 · 1–1
- `output_format` · 選填 · `mp3` · `mp3_hq` · 預設 `"mp3"`
- `prompt` · 必填 · 1–4000 字
- `prompt_influence` · 選填 · 0–1 · 預設 `0.3`

#### `elevenlabs-sound-effects-v3`
```json
{"model": "elevenlabs-sound-effects-v3", "prompt": "Gentle rain on a window", "duration": "5"}
```

- `duration` · 選填 · `0.5` · `1` · `2` · `3` · `4` · `5` · `6` · `7` · `8` · `9` · `10` · `11` · `12` · `13` · `14` · `15` · `16` · `17` · `18` · `19` · `20` · `21` · `22` · `23` · `24` · `25` · `26` · `27` · `28` · `29` · `30` · 預設 `"5"`
- `loop` · 選填 · 預設 `false`
- `n` · 選填 · 1–1
- `output_format` · 選填 · `mp3` · `mp3_hq` · 預設 `"mp3"`
- `prompt` · 必填 · 1–4000 字
- `prompt_influence` · 選填 · 0–1 · 預設 `0.3`

#### `elevenlabs-voice-changer`
```json
{"model": "elevenlabs-voice-changer", "audio_url": "https://example.com/recording.mp3", "duration_minutes": 1, "voice_id": "voice_..."}
```

- `audio_url` · 必填
- `duration_minutes` · 必填 · 0.01–5
- `model_version` · 選填 · `multilingual` · `english` · 預設 `"multilingual"`
- `n` · 選填 · 1–1
- `remove_background_noise` · 選填 · 預設 `false`
- `response_format` · 選填 · `mp3` · `wav` · `opus` · `pcm` · 預設 `"mp3"`
- `sample_rate` · 選填 · `8000` · `16000` · `22050` · `24000` · `32000` · `44100` · `48000`
- `seed` · 選填 · 0–…
- `similarity_boost` · 選填 · 0–1
- `stability` · 選填 · 0–1
- `voice_id` · 必填

#### `lyria-3-pro`
```json
{"model": "lyria-3-pro", "prompt": "Gentle rain on a window"}
```

- `audio_format` · 選填 · `mp3` · `wav` · `m4a`
- `bpm` · 選填 · 30–300
- `duration` · 選填 · 5–300
- `instrumental` · 選填
- `lyrics` · 選填 · …–20000 字
- `n` · 選填 · 1–1
- `prompt` · 必填 · 1–10000 字
- `seed` · 選填 · 0–2147483647
- `title` · 選填 · …–160 字

#### `lyria-3.5`
```json
{"model": "lyria-3.5", "prompt": "Gentle rain on a window"}
```

- `audio_format` · 選填 · `mp3` · `wav` · `m4a`
- `bpm` · 選填 · 30–300
- `duration` · 選填 · 5–300
- `instrumental` · 選填
- `lyrics` · 選填 · …–20000 字
- `n` · 選填 · 1–1
- `prompt` · 必填 · 1–10000 字
- `seed` · 選填 · 0–2147483647
- `title` · 選填 · …–160 字

#### `minimax-audio-music-3.0`
```json
{"model": "minimax-audio-music-3.0", "prompt": "Gentle rain on a window"}
```

- `instrumental` · 選填
- `lyrics` · 選填
- `prompt` · 必填
- `title` · 選填

#### `suno-v6`
```json
{"model": "suno-v6", "prompt": "Gentle rain on a window"}
```

- `audio_url` · 選填
- `continue_at` · 選填 · 0–3600
- `duration` · 選填 · 10–360
- `instrumental` · 選填 · 預設 `false`
- `lyrics` · 選填 · …–3000 字
- `n` · 選填 · 1–1
- `negative_tags` · 選填 · …–80 字
- `prompt` · 必填 · 1–3000 字
- `style_text` · 選填 · …–200 字
- `style_weight` · 選填 · 0–1
- `suno_preview` · 選填 · 預設 `false`
- `task_type` · 選填 · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · 選填 · …–80 字
- `variety` · 選填 · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · 選填 · `male` · `female`
- `weirdness_constraint` · 選填 · 0–1

#### `suno-v6-mini`
```json
{"model": "suno-v6-mini", "prompt": "Gentle rain on a window"}
```

- `audio_url` · 選填
- `continue_at` · 選填 · 0–3600
- `duration` · 選填 · 10–360
- `instrumental` · 選填 · 預設 `false`
- `lyrics` · 選填 · …–3000 字
- `n` · 選填 · 1–1
- `negative_tags` · 選填 · …–80 字
- `prompt` · 必填 · 1–3000 字
- `style_text` · 選填 · …–200 字
- `style_weight` · 選填 · 0–1
- `suno_preview` · 選填 · 預設 `false`
- `task_type` · 選填 · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · 選填 · …–80 字
- `variety` · 選填 · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · 選填 · `male` · `female`
- `weirdness_constraint` · 選填 · 0–1

#### `suno-v6-wild`
```json
{"model": "suno-v6-wild", "prompt": "Gentle rain on a window"}
```

- `audio_url` · 選填
- `continue_at` · 選填 · 0–3600
- `duration` · 選填 · 10–360
- `instrumental` · 選填 · 預設 `false`
- `lyrics` · 選填 · …–3000 字
- `n` · 選填 · 1–1
- `negative_tags` · 選填 · …–80 字
- `prompt` · 必填 · 1–3000 字
- `style_text` · 選填 · …–200 字
- `style_weight` · 選填 · 0–1
- `suno_preview` · 選填 · 預設 `false`
- `task_type` · 選填 · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · 選填 · …–80 字
- `variety` · 選填 · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · 選填 · `male` · `female`
- `weirdness_constraint` · 選填 · 0–1

### Suno 模式
提交翻唱或續寫時，傳 1 段 MP3 或 WAV。參考创作可傳 1–4 段，單段最多 10 MiB、30 秒，支援公開網路連結或 Base64 Data URL。續寫必填 `continue_at`，Wild 还需 `suno_preview: true`。`lyrics_to_music` 必填 `lyrics` 且 `instrumental` 为 `false`。使用预览控制項時打开 `suno_preview`，並填寫歌詞或開啟纯音樂。Suno 可能回傳多段，整單只算一次。

### 登記變聲音色
用有授權的声音樣本调用 `POST /v1/audio/voices`，提交 `model`、`name`、`url` 和 `consent: true`。保存回傳的 `voice_id`，變聲時傳入它。錄音支援 MP3 或 WAV，最長 5 分钟。
```json
{"model":"elevenlabs-voice-changer","name":"My voice","url":"https://example.com/sample.wav","consent":true}
```
