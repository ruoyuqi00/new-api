# Video API Quick Start

Create an API Key, submit a video, check its progress, and download the result.

## 1. Configure Your Client

1. Sign in to the main site and create a Key in [API Keys](/keys).
2. Choose a multimodal group available to your account, such as `多模态创作` or `下游多模态`, and allow the model you will call.
3. Enter the Base URL and your API Key below. Both addresses share API Keys, models, balance, and prices. Use VIP for images and videos.

| Purpose | Base URL |
| --- | --- |
| Main site, model discovery, and ordinary APIs | `https://yuaiapi.com/v1` |
| Images, videos, and long-running tasks | `https://vip.yuaiapi.com/v1` |

These examples use Bash / curl on macOS, Linux, or Git Bash. Replace the Key with your own.

```bash
export YUAPI_API_KEY="YOUR_API_KEY"
export YUAPI_BASE_URL="https://yuaiapi.com/v1"
export YUAPI_MEDIA_BASE_URL="https://vip.yuaiapi.com/v1"
```

Optional: use `GET /v1/models` to check which models your Key can access.

```bash
curl "$YUAPI_BASE_URL/models" -H "Authorization: Bearer $YUAPI_API_KEY"
```

## 2. Generate a Video

This example creates a 5-second video with `seedance-2.0-mini`. Save this body as `video-request.json`:

```json
{
  "model": "seedance-2.0-mini",
  "prompt": "A seaside boardwalk at sunrise, slow forward camera movement, cinematic realism",
  "duration": 5,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

Call `POST /v1/videos`. Choose a different job key for each new video. Retry the same job with its original key and parameters.

```bash
export VIDEO_REQUEST_KEY="video-order-001"

curl --fail-with-body "$YUAPI_MEDIA_BASE_URL/videos" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $VIDEO_REQUEST_KEY" \
  --data-binary @video-request.json
```

Save the returned `id` or `task_id` for polling. If an error response contains `data.task_id`, poll that ID too. If no ID is available, retry with the original key and parameters.

### 2.1 Per-second generation with Grok Imagine

Resolution selects the price tier. This example uses 480p and one second.

```json
{
  "model": "grok-imagine-video-1.5",
  "prompt": "A red cube on a white table",
  "duration": 1,
  "resolution": "480p"
}
```

### 2.2 Per-task generation with Omni Fast

This Omni Fast example uses a reference image to generate a 720p clip of about 10 seconds.

For a reference image, upload the local file to a location the video service can access, then put its public `https://` URL in the `reference_image_urls` array. Replace the example URL with your image URL. Check your model’s parameter table for supported video and audio reference fields and limits.

```json
{
  "model": "omni-fast",
  "prompt": "A red cube on a white table",
  "aspect_ratio": "16:9",
  "reference_image_urls": ["https://example.com/reference.jpg"]
}
```

## 3. Poll and Download

Set `TASK_ID` to the ID from creation and call `GET /v1/videos/{task_id}`. Poll every 10–15 seconds.

```bash
export TASK_ID="YOUR_TASK_ID"
curl "$YUAPI_MEDIA_BASE_URL/videos/$TASK_ID" \
  -H "Authorization: Bearer $YUAPI_API_KEY"
```

- `queued`, `processing`, `in_progress`, `unknown`: keep polling the original task; do not create another video yet.
- `completed`, `succeeded`, `success`: the video is ready to download.
- `failed`, `canceled`, `cancelled`: check the returned error message.

Download with `GET /v1/videos/{task_id}/content` after completion. `HEAD` and resumable downloads are also supported.

```bash
curl -L "$YUAPI_MEDIA_BASE_URL/videos/$TASK_ID/content" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  --output result.mp4
```

## 4. Pricing and Quotes

See [current prices](/pricing). To request a free estimate, send the same body to `POST /v1/video/quote`. This creates no video and charges nothing:

```bash
curl --fail-with-body "$YUAPI_MEDIA_BASE_URL/video/quote" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  --data-binary @video-request.json
```

The quote already includes your applicable multiplier; do not apply it again. Creation reserves balance, and Token models settle against actual usage with a refund or an additional charge. Failed tasks release reservations. Polling and downloads do not charge again.

## 5. Model Catalog

Find your model by family and open its API tab. Check the required fields, allowed values, defaults and media combinations before copying a request example.

<!-- video-model-catalog:start -->

### Gemini Omni / Omni

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`gemini-omni-1.2-flash`](https://yuaiapi.com/pricing/gemini-omni-1.2-flash) | 360P / 720P / 1080P / 4K (default 720P) | 3–15 s | prompt, optional up to 10 reference images, up to 3 reference videos, first frame | `$1.188`/task |
| [`gf1-gemini-omni-1.2-flash`](https://yuaiapi.com/pricing/gf1-gemini-omni-1.2-flash) | 360P / 720P / 1080P / 4K (default 720P) | 3–15 s | prompt, optional up to 10 reference images, up to 3 reference videos, first and last frames | `$1.188`/task |
| [`gf1-gemini-omni-flash`](https://yuaiapi.com/pricing/gf1-gemini-omni-flash) | 720P / 1080P / 4K (default 720P) | 3–10 s | prompt, optional up to 5 reference images, up to 2 reference videos | `$1.188`/task |
| [`omni-fast`](https://yuaiapi.com/pricing/omni-fast) | Fixed at 720p | about 10 s | prompt, optional up to 5 reference images, first and last frames | `$0.792`/task |
| [`omni-fast-no-water`](https://yuaiapi.com/pricing/omni-fast-no-water) | Fixed at 720p | about 10 s | prompt, optional up to 5 reference images, first and last frames | `$0.972`/task |
| [`omni-v2v`](https://yuaiapi.com/pricing/omni-v2v) | Fixed at 720p | about 10 s | prompt, optional up to 5 reference images, up to 2 reference videos | `$1.056`/task |
| [`omni-v2v-no-water`](https://yuaiapi.com/pricing/omni-v2v-no-water) | Fixed at 720p | about 10 s | prompt, optional up to 5 reference images, up to 2 reference videos | `$1.2`/task |

### Grok Imagine

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`grok-imagine-video`](https://yuaiapi.com/pricing/grok-imagine-video) | 480p / 720p / 1080p | 1–15 s | prompt, optional up to 1 reference images, up to 1 reference videos | 480p `$0.096`/s · 720p/1080p `$0.132`/s |
| [`grok-imagine-video-1.5`](https://yuaiapi.com/pricing/grok-imagine-video-1.5) | 480p / 720p / 1080p | 1–15 s | prompt, optional up to 7 reference images | 480p `$0.1392`/s · 720p `$0.2016`/s · 1080p `$0.384`/s |
| [`gv6-grok-imagine-video`](https://yuaiapi.com/pricing/gv6-grok-imagine-video) | 480p / 720p / 1080p | 1–15 s | prompt, optional up to 1 reference images, up to 1 reference videos | 480p `$0.096`/s · 720p `$0.144`/s · 1080p `$0.192`/s |
| [`gv6-grok-imagine-video-1.5`](https://yuaiapi.com/pricing/gv6-grok-imagine-video-1.5) | 480p / 720p / 1080p | 1–15 s | prompt, optional up to 7 reference images | 480p `$0.096`/s · 720p `$0.144`/s · 1080p `$0.192`/s |

### Kling

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`kl4-kling-4.0`](https://yuaiapi.com/pricing/kl4-kling-4.0) | 720p | 5 / 6 s | prompt, optional up to 10 reference images, first and last frames · Required duration / resolution | `$0.588`/task |
| [`kl4-kling-4.0-flash`](https://yuaiapi.com/pricing/kl4-kling-4.0-flash) | 720p | 5 / 10 / 11 s | prompt, optional up to 10 reference images, first frame · Required duration / resolution | `$0.588`/task |
| [`kling-4.0-flash`](https://yuaiapi.com/pricing/kling-4.0-flash) | 720p | 4–10 s | prompt, optional up to 10 reference images, up to 3 reference audio clips | `$1.26`/task |
| [`kling-4.5`](https://yuaiapi.com/pricing/kling-4.5) | 480p | 4–45 s | Up to 6 reference images or keyframes | 4.68/task |
| [`kling-4.5-s`](https://yuaiapi.com/pricing/kling-4.5-s) | 480p / 1080p | 4–45 s | Up to 2 images including keyframes | 0.264/s (480p) / 0.78/s (1080p) |

### MAGI

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`MAGI-2`](https://yuaiapi.com/pricing/MAGI-2) | 1080p | 5–30 s | 10 reference images, 3 reference videos, 3 reference audio files | 1080p `$4.68`/task |
| [`MAGI-2-TE`](https://yuaiapi.com/pricing/MAGI-2-TE) | 1080p | 5–28 s | 10 reference images, 5 reference videos, 5 reference audio clips | 1080p `$3.96`/task |

### MiniMax

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`mm4-minimax-h3`](https://yuaiapi.com/pricing/mm4-minimax-h3) | 2K / 768P (default 2K) | 5–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips | 2K `$4.56`/task · 768p `$3.48`/task |
| [`mm5-minimax-h3`](https://yuaiapi.com/pricing/mm5-minimax-h3) | 768P / 2K | 4–15 s | 9 reference images, 3 reference videos, 3 reference audio files, first and last frames | 768p `$2.28`/task · 2k `$3.48`/task |

### Muse

Muse Video 2.0 creates 4–30 second clips using text, reference media or keyframes. For longer videos, `muse-video-60s` supports up to 60 seconds and continuation using `reference_videos`. For example, to extend a 20-second video to 45 seconds, set `reference_videos: ["https://example.com/source.mp4"]` and `duration: 45`. The duration includes the source clip.

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`muse-video-2.0`](https://yuaiapi.com/pricing/muse-video-2.0) | 720p / 24 fps | 4–30 s | 20 images, 5 videos, 5 audio clips, continuation | 0.072/s |
| [`muse-video-60s`](https://yuaiapi.com/pricing/muse-video-60s) | 720p / 24 fps | 1–60 s | 4 images, 1 video, keyframes and continuation | 2.88/task |

### PixVerse

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`pixverse-v7-TE-s`](https://yuaiapi.com/pricing/pixverse-v7-TE-s) | 480p / 720p / 1080p / 2K (default 720p) | 4–60 s | 30 reference images, 5 reference audio clips or first frame; mutually exclusive with references | 480p `$0.1944`/s · 720p `$0.2808`/s · 1080p `$0.4752`/s · 2K `$0.8208`/s |

### Seedance

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`sd11-seedance-2.0`](https://yuaiapi.com/pricing/sd11-seedance-2.0) | 480p / 720p / 1080p | 4–15 s | 9 reference images, 3 reference videos, 3 reference audio files, first and last frames | 480p `$9.48`/task · 720p `$15.48`/task · 1080p `$22.68`/task |
| [`sd11-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd11-seedance-2.0-fast) | 480p / 720p | 4–15 s | 9 reference images, 3 reference videos, 3 reference audio files, first and last frames | 480p `$5.88`/task · 720p `$10.68`/task |
| [`sd11-seedance-2.0-mini`](https://yuaiapi.com/pricing/sd11-seedance-2.0-mini) | 480p / 720p | 4–15 s | 9 reference images, 3 reference videos, 3 reference audio files, first and last frames | 480p `$4.68`/task · 720p `$6.84`/task |
| [`sd11-seedance-2.5`](https://yuaiapi.com/pricing/sd11-seedance-2.5) | 480p / 720p / 1080p | 4–30 s | 30 reference images, 10 reference videos, 10 reference audio files, first and last frames | 480p `$22.56`/task · 720p `$34.56`/task · 1080p `$46.56`/task |
| [`sd14-seedance-2.0`](https://yuaiapi.com/pricing/sd14-seedance-2.0) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips, first and last frames · Required duration | 480p `$3.96`/task · 720p `$6.66`/task |
| [`sd14-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd14-seedance-2.0-fast) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips, first and last frames · Required duration | 480p `$2.7`/task · 720p `$4.5`/task |
| [`sd14-seedance-2.0-mini`](https://yuaiapi.com/pricing/sd14-seedance-2.0-mini) | 480p / 720p | 4–15 s | 9 reference images, 3 reference videos, 3 reference audio files, first and last frames | 480p `$1.71`/task · 720p `$2.88`/task |
| [`sd14-seedance-2.5`](https://yuaiapi.com/pricing/sd14-seedance-2.5) | 480p / 720p / 1080p (default 720p) | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips · Required duration | 480p `$7.74`/task · 720p `$9.72`/task · 1080p `$13.68`/task |
| [`sd14-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd14-seedance-2.5-flash) | 480p / 720p (default 480p) | 5–30 s | prompt, optional up to 10 reference images, up to 5 reference audio clips · Required duration | 480p `$7.44`/task · 720p `$9.18`/task |
| [`sd14-seedance-2.5-flash-s`](https://yuaiapi.com/pricing/sd14-seedance-2.5-flash-s) | Fixed at 720p | 5–30 s | prompt, optional up to 10 reference images, up to 5 reference videos, up to 5 reference audio clips · Required duration | `$0.342`/s |
| [`sd14-seedance-2.5-s`](https://yuaiapi.com/pricing/sd14-seedance-2.5-s) | 480p / 720p / 1080p (default 720p) | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips · Required duration | 480p `$0.414`/s · 720p `$0.522`/s · 1080p `$0.558`/s |
| [`sd16-seedance-2.0`](https://yuaiapi.com/pricing/sd16-seedance-2.0) | 720p | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips · Required duration | `$7.8`/task |
| [`sd16-seedance-2.0-s`](https://yuaiapi.com/pricing/sd16-seedance-2.0-s) | 480p / 720p (default 720p) | 5–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips · Required duration | 480p `$0.45`/s · 720p `$0.552`/s |
| [`sd16-seedance-2.5`](https://yuaiapi.com/pricing/sd16-seedance-2.5) | 720p | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips · Required duration | `$15.3`/task |
| [`sd17-seedance-2.0`](https://yuaiapi.com/pricing/sd17-seedance-2.0) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips | `$4.5`/task |
| [`sd17-seedance-2.5`](https://yuaiapi.com/pricing/sd17-seedance-2.5) | Fixed at 720P | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | `$9`/task |
| [`sd17-seedance-2.5-s`](https://yuaiapi.com/pricing/sd17-seedance-2.5-s) | 480p / 720p / 1080p / 4K (default 480p) | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | 480p `$0.45`/s · 720p `$0.63`/s · 1080p `$1.8`/s · 4K `$0.72`/s |
| [`sd23-seedance-2.0-mini-s`](https://yuaiapi.com/pricing/sd23-seedance-2.0-mini-s) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference audio clips · Required duration / aspect_ratio | 480p `$0.144`/s · 720p `$0.324`/s |
| [`sd23-seedance-2.5`](https://yuaiapi.com/pricing/sd23-seedance-2.5) | 720p | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference audio clips · Required duration / aspect_ratio | `$14.556`/task |
| [`sd23-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd23-seedance-2.5-flash) | 720p | 4–30 s | prompt, optional up to 10 reference images, up to 5 reference audio clips · Required duration / aspect_ratio | `$8.1`/task |
| [`sd23-seedance-2.5-s`](https://yuaiapi.com/pricing/sd23-seedance-2.5-s) | 720p / 1080p / 4K (default 720p) | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips · Required duration / aspect_ratio | 720p without reference video `$0.576` / with reference video `$1.08`/s · 1080p without reference video `$3.6` / with reference video `$7.2`/s · 4K without reference video `$4.5` / with reference video `$9`/s |
| [`sd26-seedance-2.5-flash`](https://yuaiapi.com/pricing/sd26-seedance-2.5-flash) | 720p | 5–30 s | prompt, optional up to 10 reference images, up to 5 reference videos, up to 5 reference audio clips | `$9`/task |
| [`sd26-seedance-2.5-s`](https://yuaiapi.com/pricing/sd26-seedance-2.5-s) | 480p / 720p / 1080p (default 720p) | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips, first and last frames | 480p `$0.6`/s · 720p `$1.08`/s · 1080p `$2.88`/s |
| [`sd27-seedance-2.0`](https://yuaiapi.com/pricing/sd27-seedance-2.0) | 720p | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips · Required duration | `$4.68`/task |
| [`sd27-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd27-seedance-2.0-fast) | 720p | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips · Required duration | `$1.56`/task |
| [`sd27-seedance-2.5`](https://yuaiapi.com/pricing/sd27-seedance-2.5) | 720p | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips · Required duration | `$7.92`/task |
| [`sd7-seedance-2.0-1080p`](https://yuaiapi.com/pricing/sd7-seedance-2.0-1080p) | Fixed at 1080p | 4–15 s | prompt, optional up to 5 reference images, up to 3 reference videos, up to 3 reference audio clips | `$8.28`/task |
| [`sd7-seedance-2.0-720p`](https://yuaiapi.com/pricing/sd7-seedance-2.0-720p) | Fixed at 720p | 4–15 s | prompt, optional up to 5 reference images, up to 3 reference videos, up to 3 reference audio clips | `$5.88`/task |
| [`sd8-seedance-2.5`](https://yuaiapi.com/pricing/sd8-seedance-2.5) | Fixed at 720p | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | `$8.82`/task |
| [`sd8-seedance-2.5-s`](https://yuaiapi.com/pricing/sd8-seedance-2.5-s) | 480p / 720p / 1080p / 4K (default 720p) | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | 480p `$0.402`/s · 720p `$0.576`/s · 1080p `$2.28`/s · 4K `$4.14`/s |
| [`seedance-2.0`](https://yuaiapi.com/pricing/seedance-2.0) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips | 480p `$4.32`/task · 720p `$5.52`/task |
| [`seedance-2.0-fast`](https://yuaiapi.com/pricing/seedance-2.0-fast) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips, first and last frames | 480p `$3.48`/task · 720p `$4.68`/task |
| [`seedance-2.0-mini`](https://yuaiapi.com/pricing/seedance-2.0-mini) | 480p / 720p (default 720p) | 4–15 s | prompt, optional up to 9 reference images, up to 3 reference videos, up to 3 reference audio clips, first and last frames | 480p `$2.28`/task · 720p `$3.48`/task |
| [`seedance-2.0-t`](https://yuaiapi.com/pricing/seedance-2.0-t) | Fixed at 720P | 5 / 10 / 15 s | prompt, optional up to 9 reference images | `$1.44`/task |
| [`seedance-2.5`](https://yuaiapi.com/pricing/seedance-2.5) | 480p / 720p (default 720p) | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | 480p `$11.88`/task · 720p `$15.48`/task |
| [`seedance-2.5-flash-s`](https://yuaiapi.com/pricing/seedance-2.5-flash-s) | 720p | 4–30 s | prompt, optional up to 10 reference images, up to 5 reference videos, up to 5 reference audio clips · Required duration | without reference video `$0.36` / with reference video `$0.72`/s |
| [`seedance-2.5-s`](https://yuaiapi.com/pricing/seedance-2.5-s) | 480p / 720p / 1080p / 4k (default 720p) | 4–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | 480p `$0.438`/s · 720p `$0.582`/s · 1080p `$1.35`/s · 4K `$3.9`/s |
| [`seedance-2.5-t`](https://yuaiapi.com/pricing/seedance-2.5-t) | Fixed at 720P | 5 / 10 / 15 s | prompt, optional up to 9 reference images | `$1.8`/task |
| [`seedance-2.5-TE-s`](https://yuaiapi.com/pricing/seedance-2.5-TE-s) | 1080P / 4K (default 1080P) | 5–30 s | prompt, optional up to 30 reference images, up to 10 reference videos, up to 10 reference audio clips | 1080p `$0.696`/s · 4K `$0.84`/s |

### Topaz

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`topaz-video-upscale`](https://yuaiapi.com/pricing/topaz-video-upscale) | Source size and upscale factor | Source duration | Public HTTPS video required `video_url` | Up to 30 fps: `$0.18` / `$0.36` / `$1.44`/s. Above 30 fps: `$0.36` / `$0.72` / `$2.88`/s. Tiers are ≤720p, ≤1080p, and >1080p |

### Vidu

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`vd1-vidu-q4`](https://yuaiapi.com/pricing/vd1-vidu-q4) | 480p / 720p / 1080p (default 720p) | 2–16 s | prompt, optional up to 10 reference images, up to 3 reference audio clips · Required duration / aspect_ratio | 480p `$0.9`/task · 720p `$1.02`/task · 1080p `$1.14`/task |

### Wan / HappyWan

| Model ID | Resolution / output | Duration per task | Input requirements | Base price |
| --- | --- | --- | --- | --- |
| [`happywan-TE-s`](https://yuaiapi.com/pricing/happywan-TE-s) | 480P / 720P / 1080P (default 1080P) | 2–45 s | prompt, optional up to 50 reference images, up to 10 reference videos, up to 10 reference audio clips, first and last frames · Required duration | 480p `$0.198`/s · 720p `$0.396`/s · 1080p `$0.684`/s |
| [`happywan-TE`](https://yuaiapi.com/pricing/happywan-TE) | 480P / 720P / 1080P (default 1080P) | 3–45 s | 50 reference images, 10 reference videos, 10 reference audio clips · Required duration | 480p `$4.14`/task · 720p `$7.2`/task · 1080p `$12.78`/task |
| [`wan3.0-TE`](https://yuaiapi.com/pricing/wan3.0-TE) | 720P / 1080P (default 720P) | 2–30 s | prompt, optional up to 10 reference images, up to 5 reference videos, up to 5 reference audio clips | 720p `$6`/task · 1080p `$7.2`/task |
| [`wan3.0-video-dynamic`](https://yuaiapi.com/pricing/wan3.0-video-dynamic) | 480P / 720P / 1080P (default 1080P) | 2–30 s | prompt, optional up to 10 reference images, up to 5 reference videos, up to 5 reference audio clips, first and last frames | 480p `$0.2052`/s · 720p `$0.4104`/s · 1080p `$0.8208`/s, input and output duration combined |
| [`wan8-wan3.0-2`](https://yuaiapi.com/pricing/wan8-wan3.0-2) | 720p / 1080p (default 720p) | 5–30 s | prompt, optional up to 10 reference images, up to 5 reference videos, up to 5 reference audio clips, first and last frames · Required duration / aspect_ratio | `$10.08`/task |
| [`sd23-seedance-2.0`](https://yuaiapi.com/pricing/sd23-seedance-2.0) | 480p / 720p (Default 720p) | 4–15 s | 9 Public HTTPS reference image URLs, 3 Public HTTPS reference video URLs, 3 Public HTTPS reference audio URLs · Required duration | 480p `$2.7`/task · 720p `$5.4`/task |
| [`sd23-seedance-2.0-fast`](https://yuaiapi.com/pricing/sd23-seedance-2.0-fast) | 720p (Default 720p) | 4–15 s | 9 Public HTTPS reference image URLs, 3 Public HTTPS reference video URLs, 3 Public HTTPS reference audio URLs · Required duration | `$4.14`/task + `$0.36`/s reference video |
| [`seedance-2.5-TE`](https://yuaiapi.com/pricing/seedance-2.5-TE) | 480P / 720P / 1080P / 4K (Default 720P) | 5–30 s | 30 Public HTTPS reference image URLs, 10 Public HTTPS reference video URLs, 10 Public HTTPS reference audio URLs | 480P `$3.6`/task · 720P `$4.56`/task · 1080P `$17.76`/task · 4K `$23.76`/task |
<!-- video-model-catalog:end -->

### 5.1 Parameters for every listed video model

Use an API key with access to the exact model ID. The model detail page shows current group pricing.

<details>
<summary>gemini-omni-1.2-flash</summary>

**Recommended for** Generate from text, anchor the opening shot with a first frame, or guide the clip with reference images and videos.

**Output and reference media** 360P / 720P / 1080P / 4K · 3–15 seconds · Images ≤10 · Videos ≤3 · First frame

**Billing** Per successful task

- Choose either a first frame or reference media.
- This model accepts neither a last frame, a seed, an automatic aspect ratio, nor reference audio.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `gemini-omni-1.2-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | `16:9` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 3–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `360P` / `720P` / `1080P` / `4K` · Default: `720P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 360P / 720P / 1080P / 4K · 3–15 seconds · Images ≤10 · Videos ≤3 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- Use frames or reference media separately.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `gf1-gemini-omni-1.2-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `auto` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 3–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `360P` / `720P` / `1080P` / `4K` · Default: `720P` | Resolution |
| `seed` | `string` | Optional | — | Seed |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720P / 1080P / 4K · 3–10 seconds · Images ≤5 · Videos ≤2

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `gf1-gemini-omni-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 3–10 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720P` / `1080P` / `4K` · Default: `720P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 2 items | Public HTTPS reference video URLs |

**Request JSON**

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

**Recommended for** Generate a short clip from text or one image, or edit one source video.

**Output and reference media** 480p / 720p / 1080p · 1–15 seconds · Images ≤1 · Videos ≤1

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `grok-imagine-video` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `3:2` / `2:3` | Aspect ratio |
| `duration` | `number` | Optional | 1–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 1 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 1 items | Public HTTPS reference video URLs |

**Request JSON**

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

**Recommended for** Generate a short clip from a prompt or up to seven reference images.

**Output and reference media** 480p / 720p / 1080p · 1–15 seconds · Images ≤7

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `grok-imagine-video-1.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `3:2` / `2:3` | Aspect ratio |
| `duration` | `number` | Optional | 1–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 7 items | Public HTTPS reference image URLs |

**Request JSON**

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

**Recommended for** Generate a short clip from text or one image, or edit one source video.

**Output and reference media** 480p / 720p / 1080p · 1–15 seconds · Images ≤1 · Videos ≤1

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `gv6-grok-imagine-video` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `3:2` / `2:3` | Aspect ratio |
| `duration` | `number` | Optional | 1–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 1 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 1 items | Public HTTPS reference video URLs |

**Request JSON**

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

**Recommended for** Generate a short clip from a prompt or up to seven reference images.

**Output and reference media** 480p / 720p / 1080p · 1–15 seconds · Images ≤7

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `gv6-grok-imagine-video-1.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `3:2` / `2:3` | Aspect ratio |
| `duration` | `number` | Optional | 1–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 7 items | Public HTTPS reference image URLs |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480P / 720P / 1080P · 2–45 seconds · Images ≤50 · Videos ≤10 · Audio clips ≤10 · First and last frames

**Billing** Per second

- Billable seconds include the generated clip and the total duration of all reference videos.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `happywan-TE-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `adaptive` / `21:9` / `16:9` / `9:16` / `1:1` / `4:3` / `3:4` · Default: `adaptive` | Aspect ratio |
| `duration` | `number` | Yes | 2–45 · Default: `5` | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | Default: `true` | Generate audio |
| `prompt_extend` | `boolean` | Optional | Default: `true` | Rewrite prompt |
| `resolution` | `string` | Optional | Suggested values: `480P` / `720P` / `1080P` · Default: `1080P` | Resolution |
| `seed` | `number` | Optional | 0–2147483647 | Seed |
| `watermark` | `boolean` | Optional | Default: `false` | Watermark |
| `reference_image_urls` | `string[]` | Optional | Up to 50 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Create a short 720p video using a prompt, images or keyframes.

**Output and reference media** 720p · 5–6 seconds · Images ≤10 · First and last frames

**Billing** Per successful task

- Supply both frames together.
- Use frames or reference media separately.
- Use 5 seconds without reference images, or 6 seconds with reference images. Frames and reference images are mutually exclusive.
- Up to 10 reference items in total

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `kl4-kling-4.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 45000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` | Aspect ratio |
| `duration` | `number` | Yes | `5` / `6` | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Yes | Suggested values: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Create a short 720p video using a prompt, images or a first frame.

**Output and reference media** 720p · 5–11 seconds · Images ≤10 · First frame

**Billing** Per successful task

- Use a first frame only.
- Use frames or reference media separately.
- Use 5 or 10 seconds without reference images, or 11 seconds with reference images. The first frame and reference images are mutually exclusive.
- Up to 10 reference items in total

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `kl4-kling-4.0-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 45000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` | Aspect ratio |
| `duration` | `number` | Yes | `5` / `10` / `11` | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Yes | Suggested values: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |

**Request JSON**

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

**Recommended for** Generate a clip with optional audio references.

**Output and reference media** 720p · 4–10 seconds · Images ≤10 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `kling-4.0-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `4:3` / `3:4` | Aspect ratio |
| `duration` | `number` | Optional | 4–10 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 1080p · 5–30 seconds · Images ≤10 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `MAGI-2` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `integer` | Yes | 5–30 | Output duration in seconds |
| `resolution` | `string` | Optional | `1080p` · Default: `1080p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from text, reference images or audio, or a first frame.

**Output and reference media** 480p / 720p / 1080p / 2K · 4–60 seconds · Images ≤30 · Audio clips ≤5 · First frame

**Billing** Per second


**Usage notes** Use a first frame or reference images/audio separately. Last frames and reference videos are unavailable.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `pixverse-v7-TE-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 10000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · default: `16:9` | Aspect ratio |
| `duration` | `integer` | Optional | 4–60 · default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` / `2k` · default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | HTTPS URL | Public HTTPS first-frame image URL |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480P / 720P / 1080P · 3–45 seconds · Images ≤50 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task


**Usage notes** First and last frames are unavailable. Stock on December 18, 2026: 480P, 4–20 seconds; other specifications may temporarily be unavailable.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `happywan-TE` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 25000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · default: `16:9` | Aspect ratio |
| `duration` | `integer` | Yes | 3–45 · default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `480P` / `720P` / `1080P` · default: `1080P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 50 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 1080p · 5–28 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5

**Billing** Per successful task


**Usage notes** First and last frames are unavailable. Each reference file must be at most 100 MiB.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `MAGI-2-TE` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · default: `16:9` | Aspect ratio |
| `duration` | `integer` | Optional | 5–28 · default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `1080p` · default: `1080p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 2K / 768P · 5–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `mm4-minimax-h3` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 5–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `2K` / `768P` · Default: `2K` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 768P / 2K · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- The last frame requires a first frame. Frames and reference media are mutually exclusive. Omit aspect_ratio when providing a first frame.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `mm5-minimax-h3` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `adaptive` / `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `adaptive` | Aspect ratio Omit aspect_ratio when providing a first frame. |
| `duration` | `integer` | Optional | 4–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `768P` / `2K` · Default: `768P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Turn a prompt, reference images or paired first and last frames into a short clip.

**Output and reference media** 720p · About 10 seconds · Images ≤5 · First and last frames

**Billing** Per successful task

- Supply both frames together.
- Use frames or reference media separately.
- Output resolution is fixed at 720p.
- Each task produces about 10 seconds at 720p.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `omni-fast` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 | Output duration in seconds Each task produces about 10 seconds at 720p. |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

```json
{
  "model": "omni-fast",
  "prompt": "A red cube sits on a white table."
}
```

</details>

<details>
<summary>omni-fast-no-water</summary>

**Recommended for** Turn a prompt, reference images or paired first and last frames into a short clip.

**Output and reference media** 720p · About 10 seconds · Images ≤5 · First and last frames

**Billing** Per successful task

- Supply both frames together.
- Use frames or reference media separately.
- Output resolution is fixed at 720p.
- Each task produces about 10 seconds at 720p.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `omni-fast-no-water` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 | Output duration in seconds Each task produces about 10 seconds at 720p. |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

```json
{
  "model": "omni-fast-no-water",
  "prompt": "A red cube sits on a white table."
}
```

</details>

<details>
<summary>omni-v2v</summary>

**Recommended for** Use an existing clip as a video reference for a short 720p result.

**Output and reference media** 720p · About 10 seconds · Images ≤5 · Videos ≤2

**Billing** Per successful task

- Provide reference media. Editing also requires a reference image.
- Output resolution is fixed at 720p.
- Each task produces about 10 seconds at 720p.
- Reference images and videos must each be at most 8 MB and 1080p.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `omni-v2v` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 | Output duration in seconds Each task produces about 10 seconds at 720p. |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs Include a reference image in editing requests. |
| `reference_videos` | `string[]` | Optional | Up to 2 items | Public HTTPS reference video URLs |

**Request JSON**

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

**Recommended for** Use an existing clip as a video reference for a short 720p result.

**Output and reference media** 720p · About 10 seconds · Images ≤5 · Videos ≤2

**Billing** Per successful task

- Provide reference media. Editing also requires a reference image.
- Output resolution is fixed at 720p.
- Each task produces about 10 seconds at 720p.
- Reference images and videos must each be at most 8 MB and 1080p.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `omni-v2v-no-water` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 | Output duration in seconds Each task produces about 10 seconds at 720p. |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs Include a reference image in editing requests. |
| `reference_videos` | `string[]` | Optional | Up to 2 items | Public HTTPS reference video URLs |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p / 1080p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- The last frame requires a first frame.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd11-seedance-2.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | Aspect ratio |
| `duration` | `integer` | Optional | 4–15 | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` · Default: `480p` | Resolution |
| `seed` | `integer` | Optional | — | Seed |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- The last frame requires a first frame.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd11-seedance-2.0-fast` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | Aspect ratio |
| `duration` | `integer` | Optional | 4–15 | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `480p` | Resolution |
| `seed` | `integer` | Optional | — | Seed |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- The last frame requires a first frame.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd11-seedance-2.0-mini` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | Aspect ratio |
| `duration` | `integer` | Optional | 4–15 | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `480p` | Resolution |
| `seed` | `integer` | Optional | — | Seed |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p / 1080p · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10 · First and last frames

**Billing** Per successful task

- The last frame requires a first frame.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd11-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `21:9` / `adaptive` | Aspect ratio |
| `duration` | `integer` | Optional | 4–30 | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` · Default: `480p` | Resolution |
| `seed` | `integer` | Optional | — | Seed |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- Use frames or reference media separately.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- Use frames or reference media separately.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.0-fast` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- The last frame requires a first frame. Frames and reference media are mutually exclusive.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.0-mini` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · Default: `16:9` | Aspect ratio |
| `duration` | `integer` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p / 1080p · 5–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 5–30 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate a clip with optional audio references.

**Output and reference media** 480p / 720p · 5–30 seconds · Images ≤10 · Audio clips ≤5

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.5-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 5–30 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `480p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 5–30 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5

**Billing** Per second

- Output resolution is fixed at 720p.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.5-flash-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 5–30 | Output duration in seconds |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p / 1080p · 5–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd14-seedance-2.5-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 5–30 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd16-seedance-2.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p · 5–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd16-seedance-2.0-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 5–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd16-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–30 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd17-seedance-2.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720P · 5–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd17-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | 5–30 · Default: `5` | Output duration in seconds |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |
| `resolution` | `string` | Optional | `720P` | Resolution |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p / 1080p / 4K · 5–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd17-seedance-2.5-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `21:9` / `3:4` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 5–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` / `4K` · Default: `480p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate a clip with optional audio references.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Audio clips ≤3

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd23-seedance-2.0-mini-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | Suggested values: `16:9` / `9:16` / `4:3` / `1:1` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate a clip with optional audio references.

**Output and reference media** 720p · 5–30 seconds · Images ≤30 · Audio clips ≤10

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd23-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | Suggested values: `16:9` / `9:16` / `4:3` / `3:4` / `21:9` / `1:1` | Aspect ratio |
| `duration` | `number` | Yes | 5–30 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate a clip with optional audio references.

**Output and reference media** 720p · 4–30 seconds · Images ≤10 · Audio clips ≤5

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd23-seedance-2.5-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | Suggested values: `16:9` / `9:16` / `4:3` / `3:4` / `21:9` / `1:1` | Aspect ratio |
| `duration` | `number` | Yes | 4–30 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p / 1080p / 4K · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd23-seedance-2.5-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–30 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` / `1080p` / `4K` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 5–30 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd26-seedance-2.5-flash` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `4:3` / `1:1` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Optional | 5–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p / 1080p · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10 · First and last frames

**Billing** Per second

- Supply both frames together.
- Use frames or reference media separately.
- Some routes restrict 1080p, aspect ratios, or frame inputs.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd26-seedance-2.5-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–30 · Default: `4` | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd27-seedance-2.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd27-seedance-2.0-fast` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd27-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–30 | Output duration in seconds |
| `resolution` | `string` | Optional | `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 1080p · 4–15 seconds · Images ≤5 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task

- Up to 11 reference items in total

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd7-seedance-2.0-1080p` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `resolution` | `string` | Optional | `1080p` | Resolution |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–15 seconds · Images ≤5 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task

- Up to 11 reference items in total

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd7-seedance-2.0-720p` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 | Output duration in seconds |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `reference_image_urls` | `string[]` | Optional | Up to 5 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `resolution` | `string` | Optional | `720p` | Resolution |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 5–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task

- Output resolution is fixed at 720p.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd8-seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 5–30 · Default: `30` | Output duration in seconds |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p / 1080p / 4K · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per second

- Up to 50 reference items in total

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `sd8-seedance-2.5-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` / `4K` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.0` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- Use frames or reference media separately.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.0-fast` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480p / 720p · 4–15 seconds · Images ≤9 · Videos ≤3 · Audio clips ≤3 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- Use frames or reference media separately.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.0-mini` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–15 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from a prompt or use reference images to guide the shot.

**Output and reference media** 720P · 5–15 seconds · Images ≤9

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.0-t` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | `5` / `10` / `15` · Default: `5` | Output duration in seconds |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `resolution` | `string` | Optional | `720P` | Resolution |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.5` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | Up to 20000 characters | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 4–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720p · 4–30 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.5-flash-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 4–30 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 480p / 720p / 1080p / 4k · 4–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per second

- Up to 50 reference items in total

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.5-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `duration` | `number` | Optional | 4–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` / `1080p` / `4k` · Default: `720p` | Resolution |
| `aspect_ratio` | `string` | Optional | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |
| `generate_audio` | `boolean` | Optional | — | Generate audio |

**Request JSON**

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

**Recommended for** Generate from a prompt or use reference images to guide the shot.

**Output and reference media** 720P · 5–15 seconds · Images ≤9

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.5-t` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Optional | `5` / `10` / `15` · Default: `5` | Output duration in seconds |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `resolution` | `string` | Optional | `720P` | Resolution |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 1080P / 4K · 5–30 seconds · Images ≤30 · Videos ≤10 · Audio clips ≤10

**Billing** Per second


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `seedance-2.5-TE-s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `1:1` / `16:9` / `9:16` / `21:9` / `4:3` / `3:4` | Aspect ratio |
| `duration` | `number` | Optional | 5–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `1080P` / `4K` · Default: `1080P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Upscale an existing clip or increase its frame rate.

**Output and reference media** Source duration

**Billing** Per video second, with the rate determined by output resolution and target frame rate.

- Supply a public HTTPS video. Upscale factor and target frame rate are strings. The result retains the source duration.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `topaz-video-upscale` | Use the model ID shown on this page. |
| `target_fps` | `string` | Optional | Suggested values: `source` / `24` / `25` / `30` / `48` / `50` / `60` · Default: `source` | Output frame rate |
| `topaz_model` | `string` | Optional | Suggested values: `Proteus` / `Artemis HQ` / `Artemis MQ` / `Artemis LQ` / `Gaia HQ` / `Gaia CG` / `Nyx` / `Nyx Fast` / `Nyx XL` / `Nyx HF` · Default: `Proteus` | Upscaling model |
| `upscale_factor` | `string` | Optional | Suggested values: `1` / `2` / `3` / `4` · Default: `2` | Upscale factor |
| `video_url` | `string` | Yes | — | Public HTTPS source video URL |

**Request JSON**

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

**Recommended for** Animate a reference image with optional audio.

**Output and reference media** 480p / 720p / 1080p · 2–16 seconds · Images ≤10 · Audio clips ≤3

**Billing** Per successful task

- Provide reference media. Editing also requires a reference image.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `vd1-vidu-q4` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `duration` | `number` | Yes | 2–16 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `480p` / `720p` / `1080p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from a prompt or guide the result with video references.

**Output and reference media** 720P / 1080P · 2–30 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5

**Billing** Per successful task


| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `wan3.0-TE` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `adaptive` | Aspect ratio |
| `duration` | `number` | Optional | 2–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720P` / `1080P` · Default: `720P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 480P / 720P / 1080P · 2–30 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5 · First and last frames

**Billing** Per second

- Billable seconds include the generated clip and the total duration of all reference videos.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `wan3.0-video-dynamic` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | Suggested values: `adaptive` / `21:9` / `16:9` / `9:16` / `1:1` / `4:3` / `3:4` · Default: `adaptive` | Aspect ratio |
| `duration` | `number` | Optional | 2–30 · Default: `5` | Output duration in seconds |
| `file_url` | `string` | Optional | — | Public HTTPS file URL Requires prompt_extend=true. |
| `generate_audio` | `boolean` | Optional | — | Generate audio |
| `link_url` | `string` | Optional | — | Public HTTPS webpage URL Requires prompt_extend=true. |
| `prompt_extend` | `boolean` | Optional | Default: `true` | Rewrite prompt |
| `resolution` | `string` | Optional | Suggested values: `480P` / `720P` / `1080P` · Default: `1080P` | Resolution |
| `seed` | `number` | Optional | -1–2147483647 | Seed |
| `watermark` | `boolean` | Optional | Default: `false` | Watermark |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

**Recommended for** Generate from text or guide the shot with first and last frames.

**Output and reference media** 720p / 1080p · 5–30 seconds · Images ≤10 · Videos ≤5 · Audio clips ≤5 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- Use frames or reference media separately.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `wan8-wan3.0-2` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | Suggested values: `16:9` / `9:16` / `1:1` | Aspect ratio |
| `duration` | `number` | Yes | 5–30 | Output duration in seconds |
| `resolution` | `string` | Optional | Suggested values: `720p` / `1080p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 10 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 5 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 5 items | Public HTTPS reference audio URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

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

480p, 4–45 seconds, default 5 seconds, up to 6 reference images and first/last frames.

**Billing** 4.68 / successful generation

- A last frame requires a first frame.
- 480p only. Up to six reference images; video and audio references are unavailable.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `kling-4.5` | Model ID |
| `prompt` | `string` | Yes | — | Text prompt |
| `duration` | `number` | Optional | 4–45 · Default `5` | Output duration (seconds) |
| `aspect_ratio` | `string` | Optional | `16:9` / `9:16` / `1:1` · Default `16:9` | Aspect ratio |
| `resolution` | `string` | Optional | `480p` · Default `480p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | ≤6 | Public HTTPS image URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS first frame URL |
| `last_image_url` | `string` | Optional | — | Public HTTPS last frame URL |

**Request JSON**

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

480p / 1080p, 4–45 seconds, default 5 seconds, up to 2 images including keyframes.

**Billing** 480p 0.264 / second; 1080p 0.78 / second

- A last frame requires a first frame.
- Up to two images in total, including the first and last frames. Reference images are interpreted as opening and closing frames. Video and audio references are unavailable.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `kling-4.5-s` | Model ID |
| `prompt` | `string` | Yes | — | Text prompt |
| `duration` | `number` | Optional | 4–45 · Default `5` | Output duration (seconds) |
| `aspect_ratio` | `string` | Optional | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` · Default `16:9` | Aspect ratio |
| `resolution` | `string` | Optional | `480p` / `1080p` · Default `480p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | ≤2 | Public HTTPS image URLs |
| `first_image_url` | `string` | Optional | — | Public HTTPS first frame URL |
| `last_image_url` | `string` | Optional | — | Public HTTPS last frame URL |

**Request JSON**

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

Native 720p at 24fps with sound, 4–30 seconds, default 4 seconds, up to 20 images, 5 videos and 5 audio references; supports continuation.

**Billing** 0.072 / second

- A last frame requires a first frame.
- Native 720p at 24 fps with sound. Omit resolution.
- Use @Image1, @Video1 and @Audio1 in the prompt to bind reference media. Frames can be combined with reference media.
- Pass a public HTTPS video URL in previous_video to continue a clip.
- Realistic violence, firearms or explosions may cause generation to fail.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `muse-video-2.0` | Model ID |
| `prompt` | `string` | Yes | — | Text prompt |
| `duration` | `number` | Optional | 4–30 · Default `4` | Output duration (seconds) |
| `aspect_ratio` | `string` | Optional | `16:9` / `9:16` / `1:1` / `4:3` / `3:4` / `21:9` | Aspect ratio |
| `reference_image_urls` | `string[]` | Optional | ≤20 | Public HTTPS image URLs |
| `reference_videos` | `string[]` | Optional | ≤5 | Public HTTPS video URLs |
| `reference_audios` | `string[]` | Optional | ≤5 | Public HTTPS audio URLs |
| `previous_video` | `string` | Optional | — | Public HTTPS preceding video URL for continuation |
| `camera_movement` | `string` | Optional | `pan_left` / `zoom_in` / `orbit` / `tracking_shot` / `static` | Free-form camera movement |
| `custom_skill` | `string` | Optional | — | Custom camera instructions |
| `custom_style` | `string` | Optional | — | Custom style notes |
| `mute_voice` | `boolean` | Optional | Default `false` | True mutes voices and retains ambience and music |
| `negative_prompt` | `string` | Optional | — | Negative prompt |
| `seed` | `integer` | Optional | — | Integer random seed |
| `skill_preset` | `string` | Optional | — | Comma-separated camera presets; none disables presets |
| `style` | `string` | Optional | — | Free-form style |
| `style_preset` | `string` | Optional | `cinematic_realistic` / `2d_anime` / `3d_xianxia` / `american_comic` / `cyberpunk_neon` / `cyberpunk_noir` / `dark_ink_wuxia` / `ecommerce_ugc` / `none` | Style preset; aliases accepted |
| `first_image_url` | `string` | Optional | — | Public HTTPS first frame URL |
| `last_image_url` | `string` | Optional | — | Public HTTPS last frame URL |

**Request JSON**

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

**Recommended for** Create a 720p, 24 fps clip with sound up to 60 seconds, or continue from the end of a shorter video.

**Output and reference media** 720p · 1–60 seconds · Images ≤4 · Videos ≤1 · First and last frames

**Billing** Per successful task

- A last frame requires a first frame.
- For continuation, supply one public MP4. The requested total duration must exceed the source duration by at least one second.

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | `muse-video-60s` | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Describe the subject, action, lighting and camera. Chinese and English prompts are supported. |
| `aspect_ratio` | `string` | Optional | Suggested values: `16:9` / `9:16` / `1:1` / `4:3` / `3:4` | Use 16:9 for landscape, 9:16 for portrait or 1:1 for square. Output is 720p at 24 fps. |
| `camera_movement` | `string` | Optional | Suggested values: `pan_left` / `zoom_in` / `orbit` / `tracking_shot` / `static` | Describe the camera move in words or use a cue such as pan_left, zoom_in or orbit. |
| `custom_skill` | `string` | Optional | — | Add specific camera or staging instructions to the motion preset. |
| `custom_style` | `string` | Optional | — | Add visual details to the selected style preset. |
| `duration` | `number` | Optional | 1–60 · Default `60` | Set the total output length in seconds. For continuation, include the source clip in that total. |
| `mute_voice` | `boolean` | Optional | Default: `false` | Mute voices Setting true keeps ambient sound and music. |
| `negative_prompt` | `string` | Optional | — | List elements to avoid, such as blur, watermarks or text. |
| `seed` | `integer` | Optional | — | Reuse a seed with the same prompt and aspect ratio for more consistent composition. Omit it for a random seed. |
| `skill_preset` | `string` | Optional | — | Try occlusion_wipe or micro_drama_hook for a specific camera effect. Separate multiple presets with commas. Use none to disable presets. |
| `style` | `string` | Optional | — | Describe the visual style or choose a value from style_preset. |
| `style_preset` | `string` | Optional | Suggested values: `cinematic_realistic` / `2d_anime` / `3d_xianxia` / `american_comic` / `cyberpunk_neon` / `cyberpunk_noir` / `dark_ink_wuxia` / `ecommerce_ugc` / `none` | Choose a visual preset or use none for free-form styling. |
| `reference_image_urls` | `string[]` | Optional | Up to 4 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 1 items | For continuation, provide one publicly accessible HTTPS MP4. |
| `first_image_url` | `string` | Optional | — | Public HTTPS URL for the first frame |
| `last_image_url` | `string` | Optional | — | Public HTTPS URL for the last frame |

**Request JSON**

```json
{
  "model": "muse-video-60s",
  "prompt": "A red cube sits on a white table.",
  "duration": 60
}
```

- For clips up to 30 seconds, use `muse-video-2.0`. Omit `resolution` for the native 720p output.

</details>


<details>
<summary>sd23-seedance-2.0</summary>

**Recommended for** Generate from text or guide the shot with reference media.

**Output and reference media** 480p / 720p · 4–15 seconds · 9 reference images · 3 reference videos · 3 reference audio clips

**Billing** Per successful task

**Price** 480p 2.7 / 720p 5.4

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | — | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `480p` / `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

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

- First and last frames are unavailable.

</details>

<details>
<summary>sd23-seedance-2.0-fast</summary>

**Recommended for** Generate from text or guide the shot with reference media.

**Output and reference media** 720p · 4–15 seconds · 9 reference images · 3 reference videos · 3 reference audio clips

**Billing** Per successful task + 0.36 credits per reference-video second

**Price** 4.14/task + 0.36/s reference video

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | — | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Yes | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` | Aspect ratio |
| `duration` | `number` | Yes | 4–15 | Output duration in seconds |
| `resolution` | `string` | Optional | `720p` · Default: `720p` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 9 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 3 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 3 items | Public HTTPS reference audio URLs |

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

- First and last frames are unavailable.
- Reference video input adds 0.36 credits per second.

</details>

<details>
<summary>seedance-2.5-TE</summary>

**Recommended for** Generate from text or guide the shot with reference media.

**Output and reference media** 480P / 720P / 1080P / 4K · 5–30 seconds · 30 reference images · 10 reference videos · 10 reference audio clips

**Billing** Per successful task

**Price** 480P 3.6 / 720P 4.56 / 1080P 17.76 / 4K 23.76

| Parameter | Type | Required | Constraints and defaults | Description |
| --- | --- | --- | --- | --- |
| `model` | `string` | Yes | — | Use the model ID shown on this page. |
| `prompt` | `string` | Yes | — | Text prompt |
| `aspect_ratio` | `string` | Optional | `21:9` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` / `adaptive` · Default: `16:9` | Aspect ratio |
| `duration` | `number` | Optional | 5–30 · Default: `5` | Output duration in seconds |
| `resolution` | `string` | Optional | `480P` / `720P` / `1080P` / `4K` · Default: `720P` | Resolution |
| `reference_image_urls` | `string[]` | Optional | Up to 30 items | Public HTTPS reference image URLs |
| `reference_videos` | `string[]` | Optional | Up to 10 items | Public HTTPS reference video URLs |
| `reference_audios` | `string[]` | Optional | Up to 10 items | Public HTTPS reference audio URLs |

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

- First and last frames are unavailable.
- At 4K, aspect_ratio is limited to 16:9, 1:1 or 9:16.

</details>
## 6. Common Errors

- `401`: check the complete API Key. `403` or an unavailable model: check the Key’s group and model restrictions.
- Invalid parameters: check the exact model ID, duration, resolution, and media URLs. The server must be able to access your media.
- Timeout, `503`, or a long wait: poll the original task first. Without a task ID, retry with the same job key and parameters to avoid duplicate generation.
- Insufficient balance: top up and continue querying the original task.

<details>
<summary>Image API (expand when needed)</summary>

Image generation is synchronous and does not use the video polling workflow:

- Generation: `POST /v1/images/generations`
- Editing: `POST /v1/images/edits`
- Request only `n=1`
- Read `data[0].url` or `data[0].b64_json` from a successful response

### Resolution in the 生图按次 group

Send `size` in the JSON body for image generation or as a form field for image editing. Common values are `1024x1024` (1K), `2048x2048` (2K), and `4096x4096` (4K). Supported dimensions depend on the model.

For example, with a key in this group, send `"size": "2048x2048"` to request 2K from `gpt-image-2.5-sunburst`. The API selects a route based on the model and size. The base `gpt-image-2.5` and `gpt-image-2.6` models currently support only 1K in this group. If no route supports both the requested model and size, the API returns `503`.

| Model | Fixed tier |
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

Images are billed by the actual successful image count with your group multiplier applied. See the [model marketplace](/pricing) for live amounts.

`grok-4.5` is a text model. `grok-imagine-image` and `grok-imagine-image-quality` are image models. `grok-imagine-video` and `grok-imagine-video-1.5` are asynchronous video models. Always use the exact model ID and its corresponding endpoint.

```bash
curl --fail-with-body -X POST "$YUAPI_MEDIA_BASE_URL/images/generations" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2-1k",
    "prompt": "A cinematic city street after rain, realistic photography, no text",
    "n": 1,
    "response_format": "url"
  }'
```

```bash
curl --fail-with-body -X POST "$YUAPI_MEDIA_BASE_URL/images/edits" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -F "model=gpt-image-2-1k" \
  -F "prompt=Keep the subject structure and apply an editorial cover style without text" \
  -F "image=@./input.png" \
  -F "n=1" \
  -F "response_format=url"
```

Result URLs may expire. Download long-lived results into storage you control, and comply with copyright and privacy requirements for all media.

</details>

## 7. GPT-6.3 Astra text requests

Use an API key from a group with access to `gpt-6.3-astra`. This example uses the `YUAPI_BASE_URL` and `YUAPI_API_KEY` variables defined earlier.

```bash
curl --fail-with-body "$YUAPI_BASE_URL/responses" \
  -H "Authorization: Bearer $YUAPI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-6.3-astra","input":"Introduce this model in three sentences","reasoning":{"effort":"low"},"max_output_tokens":512}'
```

| Endpoint | Text input | Reasoning effort | Output limit |
| --- | --- | --- | --- |
| `POST /v1/responses` | `input` | `reasoning.effort` | `max_output_tokens` |
| `POST /v1/chat/completions` | `messages` | `reasoning_effort` | `max_completion_tokens` |

Choose `low`, `medium`, `high`, `xhigh`, or `max` for reasoning effort. When migrating an older client, remove `reasoning.mode`. The context window is 1,050,000 tokens, with up to 922,000 input tokens and 128,000 output tokens.

### 7.1 Fast mode

Add `"service_tier": "fast"` at the top level of the request JSON for either endpoint. `"priority"` also requests Fast mode. The channel needs to support Fast and allow `service_tier` passthrough. When migrating an older client, change `"ultrafast"` to `"fast"` or omit the field to use the default tier.

Fast uses the model's current site pricing. A response with `"service_tier": "priority"` confirms that Fast handled the request.

### 7.2 Native Responses tools and media

Use `POST /v1/responses` with a native OpenAI channel supporting the requested feature. The gateway preserves native function, custom tool, `async`, Tool Search, MCP, and Apply Patch fields. The application or upstream runs tools according to their definitions. Availability varies by upstream.

- **Multi-agent beta** accepts `multi_agent: {"enabled":true,"max_concurrent_subagents":2}` over HTTP. The gateway adds the required OpenAI beta header. Return tool results after the response stream finishes.
- **Persistent reasoning** forwards `reasoning.experimental.persistent.deadline` to native channels. Background response polling and cancellation are unavailable on standard channels. Gateway connection timeouts still apply.
- **Audio understanding** accepts inline `input_audio` with `audio_url`. Upload WAV or MP3 with the same key to use a gateway `file_id`, which the gateway expands into inline audio.
- **Video understanding** passes through client-mode `video_read`, `input_video_reference`, and client-supplied frames and audio. The app reads the video. Server-side reads require an upstream Files integration.
- **Code Interpreter** requires the channel to enable `code_interpreter` in a group with hosted tool routing. Set a price per 1,000 containers. Submit inline text, `store: false`, and `{"type":"code_interpreter","container":{"type":"auto","memory_limit":"1g"}}`. The gateway counts distinct container IDs reported for the request. Container file downloads are unavailable.

## Document Upload and Search

Keys in groups with temporary files enabled can call `POST /v1/files`. Supported formats are UTF-8 TXT, Markdown, CSV, JSON, PDFs with a text layer, WAV, and MP3. Repeat the `file` field for multiple uploads. Each request and each account's active files have a 64 MiB total limit. Files expire after 24 hours.

```sh
curl "$BASE_URL/v1/files" -H "Authorization: Bearer $YUCORE_API_KEY" \
  -F purpose=user_data -F file=@report.pdf -F file=@notes.txt
```

A single file returns `id`; a batch returns `data[].id`. Use the same Key to call `POST /v1/responses`. Add `{"type":"input_file","file_id":"returned file ID"}` to the `content` array of a `user` message. Extracted PDF text follows normal moderation, billing, and model context limits. Apply OCR to scanned PDFs first. Call `DELETE /v1/files/{file_id}` to delete a file early.

For WAV and MP3, use `{"type":"input_audio","file_id":"returned file ID"}`. Select a channel and model that support Responses audio understanding. The expanded JSON must fit the request body limit.

For cross-document retrieval, `file_search` queries an upstream vector store authorized for the channel. Supply authorized `vector_store_ids`, inline `input`, and `store: false`. Temporary files aren't indexed automatically. The channel and the model must both support the tool.

### Native Token Counting and Web Search

Enabled models accept `POST /v1/responses/input_tokens` with `{"model":"model name","input":"text to count"}`. Claude uses `POST /v1/messages/count_tokens`. Gemini uses `POST /v1beta/models/{model}:countTokens`. Use the corresponding protocol's request body. Availability follows the Key's group and model permissions. Native counting does not incur generation charges.

For authorized models, submit the following JSON to `POST /v1/responses`. Search calls and model usage follow the configured prices.

```json
{
  "model": "gpt-6.3-astra",
  "input": "Search for the page title of example.com.",
  "tools": [{"type": "web_search"}],
  "tool_choice": {"type": "web_search"},
  "store": false
}
```

Native GPT and Claude channels accept function calls, token counts and temporary file inputs by default, subject to model support and Key permissions. Responses WebSocket requires a compatible GPT channel. Claude web fetch and tool search need no extra permission. Search and code execution require channel permission. Declare `{"type":"web_search_20250305","name":"web_search"}` or `{"type":"code_execution_20250825","name":"code_execution"}` in the tools array of `POST /v1/messages`. GPT search, file search, code interpreter, hosted shell and image generation require channel permission. Local shell does not. Hosted shell requires `store: false`, inline text and `{"type":"shell","environment":{"type":"container_auto"}}` without a prior container. Check API capabilities and examples for your Key.

### Gemini SDK Model Discovery

Use `GET /v1beta/models` to list Gemini SDK models available to your Key and `GET /v1beta/models/{model}` to retrieve one. Both requests accept `x-goog-api-key` or Bearer authentication. The returned `name` starts with `models/` and keeps the platform model name, including aliases such as `-c`. The `supportedGenerationMethods` list shows the configured generation, streaming, embedding, or native token counting methods for that model.

### Gemini tool calling

Native Gemini channels enable function calling, `countTokens`, Interactions, URL context and code execution by default. Standard model usage charges apply. Available combinations depend on the selected model.

| Tool | generateContent tools entry | Interactions tools entry | Channel requirement |
| --- | --- | --- | --- |
| URL context | `{"urlContext":{}}` | `{"type":"url_context"}` | Enabled by default |
| Code execution | `{"codeExecution":{}}` | `{"type":"code_execution"}` | Enabled by default |
| Google Search | `{"googleSearch":{}}` | `{"type":"google_search"}` | Search permission, possible extra charges |
| Google Maps | `{"googleMaps":{}}` | `{"type":"google_maps"}` | Maps permission, possible extra charges |
| File search | `{"fileSearch":{"fileSearchStoreNames":["fileSearchStores/example"]}}` | `{"type":"file_search","file_search_store_names":["fileSearchStores/example"]}` | Authorized shared stores only |

Chat clients can pass the generateContent tools array in `extra_body.google.tools`. One channel must allow all tools in a request. Continue a saved interaction on the same channel with the same Key.

Declare client functions in `tools[].functionDeclarations` on native `generateContent` or `streamGenerateContent` requests. After executing a `functionCall`, append the full model message to the history with its `thoughtSignature` and return the result as a `functionResponse`. Reuse the returned call `id` if present. Models that support streaming function arguments accept `toolConfig.functionCallingConfig.streamFunctionCallArguments`.

For `/v1/chat/completions`, replay the assistant's full `tool_calls`, including any returned `extra_content.google`, and send tool results with the matching `tool_call_id`. For `/v1/responses`, replay the full `function_call` item and a `function_call_output` with the same `call_id`. In a Responses stream, the complete call is available in `response.output_item.done`. Use a supported native Gemini channel for hosted tools such as Google Search and URL Context.

### Claude Files and Messages

In a group with Claude Files enabled, send `POST /v1/files` with one multipart `file` field, `anthropic-version: 2023-06-01`, and either `x-api-key` or Bearer authentication. The service enables groups through `CLAUDE_INPUT_FILE_GROUPS`. Supported formats include PDF, PNG, JPEG, GIF, WebP, and UTF-8 text. Active temporary input files share a 64 MiB account limit and expire after 24 hours.

With the same Key, attach `{"type":"document","source":{"type":"file","file_id":"returned file ID"}}` to a user message in `/v1/messages`. For an image, use `image` as the outer `type`. The gateway expands the file into native Claude input and selects a native Claude channel in the group. The expanded body remains subject to request and model context limits. On a channel with native counting enabled, the same reference works in `/v1/messages/count_tokens`.

### Gemini Interactions

Check your API Key's available endpoints for models that support `POST /v1beta/interactions`. Send `x-goog-api-key` or `Authorization: Bearer` and use the platform model name.

```json
{"model":"gemini-example-c","input":"Summarize this in one sentence.","store":true}
```

Text requests can declare `function` tools for the client to execute. Set `stream: true` for SSE deltas and read final usage from `interaction.completed`. With the same Key, retrieve a completed interaction at `GET /v1beta/interactions/{id}` or pass the returned `id` as `previous_interaction_id` in a later request to the same model. Use `DELETE /v1beta/interactions/{id}` to delete a saved interaction. `store: false` returns a one-time result. Creation follows the model's pricing and Token adjustments. Retrieval and deletion incur no generation charges. Background jobs, stream resumption and multimedia input are unavailable.

Use `GET /v1/files` to list files, `GET /v1/files/{id}` for metadata, and `DELETE /v1/files/{id}` to delete a file early. Use `next_page` to continue listing. Temporary input files support Messages attachments. Code execution containers and generated artifact downloads require separate upstream capabilities.

## Music and Audio API
Create an API key in the `MUSIC` group and export it as `YUAI_API_KEY`. Send the same JSON to `POST /v1/music/quote` for a free quote, then submit it to `POST /v1/music`. Save the returned `id` and poll `GET /v1/music/{id}` every five seconds. When the status is `completed`, download each `data[].url` with a key for the same account. If a submission times out, reuse the same `Idempotency-Key` and body to recover its task. `async: false` waits up to 25 seconds before returning the task ID.
```bash
curl https://vip.yuaiapi.com/v1/music \
  -H "Authorization: Bearer $YUAI_API_KEY" \
  -H "Idempotency-Key: demo-music-001" \
  -H "Content-Type: application/json" \
  -d '{"model":"elevenlabs-sound-effects-v2","prompt":"A soft wooden click","duration":"0.5"}'

curl "https://vip.yuaiapi.com/v1/music/$TASK_ID" \
  -H "Authorization: Bearer $YUAI_API_KEY"
```
### Billing
Completed tasks are charged `billing.charged_amount`. Failed tasks release the reservation. Prices use the same balance unit as the rest of the site. Input-minute prices use `duration_minutes`, which should match the real recording length.
| Model | Billing unit |
| --- | --- |
| `elevenlabs-audio-isolation` | 4.032 / input minute |
| `elevenlabs-music` | duration and format tier |
| `elevenlabs-sound-effects-v2` | duration and format tier |
| `elevenlabs-sound-effects-v3` | duration and format tier |
| `elevenlabs-voice-changer` | 4.032 / input minute |
| `lyria-3-pro` | 0.84 / successful task |
| `lyria-3.5` | 0.60 / successful task |
| `minimax-audio-music-3.0` | 0.588 / successful task |
| `suno-v6` | 0.84 / successful task |
| `suno-v6-mini` | 0.60 / successful task |
| `suno-v6-wild` | 0.84 / successful task |

#### `elevenlabs-music`
| Seconds | Format | Price / successful task |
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
| Seconds | Format | Price / successful task |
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
| Seconds | Format | Price / successful task |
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

### Model parameters

#### `elevenlabs-audio-isolation`
```json
{"model": "elevenlabs-audio-isolation", "audio_url": "https://example.com/recording.mp3", "duration_minutes": 1}
```

- `audio_url` · Required
- `duration_minutes` · Required · 0.077–…
- `n` · Optional · 1–1

#### `elevenlabs-music`
```json
{"model": "elevenlabs-music", "prompt": "Gentle rain on a window", "duration": "30"}
```

- `duration` · Optional · `10` · `30` · `60` · `120` · `180` · Default `"30"`
- `force_instrumental` · Optional · Default `false`
- `n` · Optional · 1–1
- `output_format` · Optional · `mp3` · `mp3_hq` · Default `"mp3"`
- `prompt` · Required · 1–4000 chars
- `seed` · Optional · 0–…

#### `elevenlabs-sound-effects-v2`
```json
{"model": "elevenlabs-sound-effects-v2", "prompt": "Gentle rain on a window", "duration": "5"}
```

- `duration` · Optional · `0.5` · `1` · `2` · `3` · `4` · `5` · `6` · `7` · `8` · `9` · `10` · `11` · `12` · `13` · `14` · `15` · `16` · `17` · `18` · `19` · `20` · `21` · `22` · Default `"5"`
- `loop` · Optional · Default `false`
- `n` · Optional · 1–1
- `output_format` · Optional · `mp3` · `mp3_hq` · Default `"mp3"`
- `prompt` · Required · 1–4000 chars
- `prompt_influence` · Optional · 0–1 · Default `0.3`

#### `elevenlabs-sound-effects-v3`
```json
{"model": "elevenlabs-sound-effects-v3", "prompt": "Gentle rain on a window", "duration": "5"}
```

- `duration` · Optional · `0.5` · `1` · `2` · `3` · `4` · `5` · `6` · `7` · `8` · `9` · `10` · `11` · `12` · `13` · `14` · `15` · `16` · `17` · `18` · `19` · `20` · `21` · `22` · `23` · `24` · `25` · `26` · `27` · `28` · `29` · `30` · Default `"5"`
- `loop` · Optional · Default `false`
- `n` · Optional · 1–1
- `output_format` · Optional · `mp3` · `mp3_hq` · Default `"mp3"`
- `prompt` · Required · 1–4000 chars
- `prompt_influence` · Optional · 0–1 · Default `0.3`

#### `elevenlabs-voice-changer`
```json
{"model": "elevenlabs-voice-changer", "audio_url": "https://example.com/recording.mp3", "duration_minutes": 1, "voice_id": "voice_..."}
```

- `audio_url` · Required
- `duration_minutes` · Required · 0.01–5
- `model_version` · Optional · `multilingual` · `english` · Default `"multilingual"`
- `n` · Optional · 1–1
- `remove_background_noise` · Optional · Default `false`
- `response_format` · Optional · `mp3` · `wav` · `opus` · `pcm` · Default `"mp3"`
- `sample_rate` · Optional · `8000` · `16000` · `22050` · `24000` · `32000` · `44100` · `48000`
- `seed` · Optional · 0–…
- `similarity_boost` · Optional · 0–1
- `stability` · Optional · 0–1
- `voice_id` · Required

#### `lyria-3-pro`
```json
{"model": "lyria-3-pro", "prompt": "Gentle rain on a window"}
```

- `audio_format` · Optional · `mp3` · `wav` · `m4a`
- `bpm` · Optional · 30–300
- `duration` · Optional · 5–300
- `instrumental` · Optional
- `lyrics` · Optional · …–20000 chars
- `n` · Optional · 1–1
- `prompt` · Required · 1–10000 chars
- `seed` · Optional · 0–2147483647
- `title` · Optional · …–160 chars

#### `lyria-3.5`
```json
{"model": "lyria-3.5", "prompt": "Gentle rain on a window"}
```

- `audio_format` · Optional · `mp3` · `wav` · `m4a`
- `bpm` · Optional · 30–300
- `duration` · Optional · 5–300
- `instrumental` · Optional
- `lyrics` · Optional · …–20000 chars
- `n` · Optional · 1–1
- `prompt` · Required · 1–10000 chars
- `seed` · Optional · 0–2147483647
- `title` · Optional · …–160 chars

#### `minimax-audio-music-3.0`
```json
{"model": "minimax-audio-music-3.0", "prompt": "Gentle rain on a window"}
```

- `instrumental` · Optional
- `lyrics` · Optional
- `prompt` · Required
- `title` · Optional

#### `suno-v6`
```json
{"model": "suno-v6", "prompt": "Gentle rain on a window"}
```

- `audio_url` · Optional
- `continue_at` · Optional · 0–3600
- `duration` · Optional · 10–360
- `instrumental` · Optional · Default `false`
- `lyrics` · Optional · …–3000 chars
- `n` · Optional · 1–1
- `negative_tags` · Optional · …–80 chars
- `prompt` · Required · 1–3000 chars
- `style_text` · Optional · …–200 chars
- `style_weight` · Optional · 0–1
- `suno_preview` · Optional · Default `false`
- `task_type` · Optional · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · Optional · …–80 chars
- `variety` · Optional · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · Optional · `male` · `female`
- `weirdness_constraint` · Optional · 0–1

#### `suno-v6-mini`
```json
{"model": "suno-v6-mini", "prompt": "Gentle rain on a window"}
```

- `audio_url` · Optional
- `continue_at` · Optional · 0–3600
- `duration` · Optional · 10–360
- `instrumental` · Optional · Default `false`
- `lyrics` · Optional · …–3000 chars
- `n` · Optional · 1–1
- `negative_tags` · Optional · …–80 chars
- `prompt` · Required · 1–3000 chars
- `style_text` · Optional · …–200 chars
- `style_weight` · Optional · 0–1
- `suno_preview` · Optional · Default `false`
- `task_type` · Optional · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · Optional · …–80 chars
- `variety` · Optional · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · Optional · `male` · `female`
- `weirdness_constraint` · Optional · 0–1

#### `suno-v6-wild`
```json
{"model": "suno-v6-wild", "prompt": "Gentle rain on a window"}
```

- `audio_url` · Optional
- `continue_at` · Optional · 0–3600
- `duration` · Optional · 10–360
- `instrumental` · Optional · Default `false`
- `lyrics` · Optional · …–3000 chars
- `n` · Optional · 1–1
- `negative_tags` · Optional · …–80 chars
- `prompt` · Required · 1–3000 chars
- `style_text` · Optional · …–200 chars
- `style_weight` · Optional · 0–1
- `suno_preview` · Optional · Default `false`
- `task_type` · Optional · `text_to_music` · `lyrics_to_music` · `upload_cover` · `upload_extend` · `reference_to_music`
- `title` · Optional · …–80 chars
- `variety` · Optional · `off` · `normal` · `high` · `extra` · `max`
- `vocal_gender` · Optional · `male` · `female`
- `weirdness_constraint` · Optional · 0–1

### Suno modes
Covers and continuations accept one MP3 or WAV sample. Reference generation accepts one to four samples. Each must be at most 10 MiB and 30 seconds, as a public URL or Base64 data URL. Continuations need `continue_at`; Wild also needs `suno_preview: true`. With `lyrics_to_music`, set `lyrics` and leave `instrumental` false. Enable `suno_preview` and provide lyrics or set `instrumental: true` to use preview controls. One Suno task may return multiple tracks for one charge.

### Voice registration
Use an authorized voice sample with `POST /v1/audio/voices` and send `model`, `name`, `url` and `consent: true`. Save the returned `voice_id` and send it with the voice changer request. The source recording must be MP3 or WAV and at most five minutes.

```json
{"model":"elevenlabs-voice-changer","name":"My voice","url":"https://example.com/sample.wav","consent":true}
```
