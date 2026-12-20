package sora

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
	"github.com/tidwall/sjson"
)

// ============================
// Request / Response structures
// ============================

type ContentItem struct {
	Type     string    `json:"type"`                // "text" or "image_url"
	Text     string    `json:"text,omitempty"`      // for text type
	ImageURL *ImageURL `json:"image_url,omitempty"` // for image_url type
}

type ImageURL struct {
	URL string `json:"url"`
}

type responseTask struct {
	ID                 string `json:"id"`
	TaskID             string `json:"task_id,omitempty"` //兼容旧接口
	Object             string `json:"object"`
	Model              string `json:"model"`
	Status             string `json:"status"`
	Progress           int    `json:"progress"`
	CreatedAt          int64  `json:"created_at"`
	CompletedAt        int64  `json:"completed_at,omitempty"`
	ExpiresAt          int64  `json:"expires_at,omitempty"`
	Seconds            string `json:"seconds,omitempty"`
	Size               string `json:"size,omitempty"`
	RemixedFromVideoID string `json:"remixed_from_video_id,omitempty"`
	Error              *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error,omitempty"`
}

const (
	moonRequestContextKey        = "moon_video_request"
	moonRateRatioKey             = "moon_token_rate"
	moonTokenReservationRatioKey = "moon_token_reservation"
	moonResolutionRatioKey       = "moon_resolution"
)

type moonVideoRequest struct {
	Model           string                   `json:"model"`
	Prompt          string                   `json:"prompt"`
	Content         []map[string]interface{} `json:"content"`
	Duration        interface{}              `json:"duration"`
	Seconds         interface{}              `json:"seconds"`
	Resolution      string                   `json:"resolution"`
	Size            string                   `json:"size"`
	Videos          []moonVideoMedia         `json:"videos"`
	ReferenceVideos []moonVideoMedia         `json:"reference_videos"`
	Materials       []moonVideoMedia         `json:"materials"`
	Input           struct {
		Videos []moonVideoMedia `json:"videos"`
	} `json:"input"`
}

type moonVideoMedia struct {
	URL             string      `json:"url"`
	Type            string      `json:"type"`
	Role            string      `json:"role"`
	DurationSeconds interface{} `json:"durationSeconds"`
	DurationSnake   interface{} `json:"duration_seconds"`
	Duration        interface{} `json:"duration"`
}

func (m *moonVideoMedia) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return common.Unmarshal(data, &m.URL)
	}
	type media moonVideoMedia
	return common.Unmarshal(data, (*media)(m))
}

type moonStatusResponse struct {
	Status   string `json:"status"`
	Model    string `json:"model"`
	URL      string `json:"url"`
	Metadata struct {
		URL string `json:"url"`
	} `json:"metadata"`
	Output struct {
		ContentURL string `json:"content_url"`
	} `json:"output"`
	Data []struct {
		URL string `json:"url"`
	} `json:"data"`
	Usage struct {
		TotalTokens *int `json:"total_tokens"`
	} `json:"usage"`
	Billing struct {
		Mode  string `json:"mode"`
		State string `json:"state"`
	} `json:"billing"`
	Error *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

// ============================
// Adaptor implementation
// ============================

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
	cangyuan    bool
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType
	a.baseURL = info.ChannelBaseUrl
	a.apiKey = info.ApiKey
	a.cangyuan = common.IsCangyuanVideoChannel(a.ChannelType, a.baseURL)
}

func validateRemixRequest(c *gin.Context) *dto.TaskError {
	var req relaycommon.TaskSubmitReq
	if err := common.UnmarshalBodyReusable(c, &req); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("field prompt is required"), "invalid_request", http.StatusBadRequest)
	}
	// 存储原始请求到 context，与 ValidateMultipartDirect 路径保持一致
	c.Set("task_request", req)
	return nil
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) (taskErr *dto.TaskError) {
	if a.cangyuan {
		mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if info.Action == constant.TaskActionRemix {
			return service.TaskErrorWrapperLocal(errors.New("remix is unavailable for this model"), "remix_not_supported", http.StatusBadRequest)
		}
		if err != nil || mediaType != "application/json" {
			return service.TaskErrorWrapperLocal(errors.New("a JSON request body is required"), "invalid_request", http.StatusUnsupportedMediaType)
		}
		var request struct {
			Model string `json:"model"`
		}
		if err := common.UnmarshalBodyReusable(c, &request); err != nil || strings.TrimSpace(request.Model) == "" {
			return service.TaskErrorWrapperLocal(errors.New("a video model is required"), "invalid_request", http.StatusBadRequest)
		}
		info.Action = constant.TaskActionGenerate
		return nil
	}
	if a.isMoonGateway() {
		return validateMoonVideoRequest(c, info)
	}
	if info.Action == constant.TaskActionRemix {
		return validateRemixRequest(c)
	}
	return relaycommon.ValidateMultipartDirect(c, info)
}

// EstimateBilling 根据用户请求的 seconds 和 size 计算 OtherRatios。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	if a.cangyuan {
		return nil
	}
	if a.isMoonGateway() {
		return estimateMoonVideoBilling(c, info)
	}
	// remix 路径的 OtherRatios 已在 ResolveOriginTask 中设置
	if info.Action == constant.TaskActionRemix {
		return nil
	}

	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil
	}

	seconds, _ := strconv.Atoi(req.Seconds)
	if seconds == 0 {
		seconds = req.Duration
	}
	if seconds <= 0 {
		seconds = 4
	}

	size := req.Size
	if size == "" {
		size = "720x1280"
	}

	ratios := map[string]float64{
		"seconds": float64(seconds),
		"size":    1,
	}
	if size == "1792x1024" || size == "1024x1792" {
		ratios["size"] = 1.666667
	}
	return ratios
}

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.Action == constant.TaskActionRemix {
		return fmt.Sprintf("%s/v1/videos/%s/remix", a.baseURL, info.OriginTaskID), nil
	}
	return strings.TrimRight(a.baseURL, "/") + "/v1/videos", nil
}

// BuildRequestHeader sets required headers.
func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", c.Request.Header.Get("Content-Type"))
	if a.isMoonGateway() {
		idempotencyKey := c.GetString("moon_upstream_idempotency_key")
		if idempotencyKey == "" {
			idempotencyKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		}
		if idempotencyKey == "" && info.TaskRelayInfo != nil {
			idempotencyKey = info.PublicTaskID
		}
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Moon-API/1.0")
	}
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, errors.Wrap(err, "get_request_body_failed")
	}
	cachedBody, err := storage.Bytes()
	if err != nil {
		return nil, errors.Wrap(err, "read_body_bytes_failed")
	}
	contentType := c.GetHeader("Content-Type")
	if a.cangyuan {
		body, err := sjson.SetBytes(cachedBody, "model", info.UpstreamModelName)
		return bytes.NewReader(body), err
	}

	if strings.HasPrefix(contentType, "application/json") {
		if a.isMoonGateway() {
			modelName := info.UpstreamModelName
			if modelName == "" {
				modelName = info.OriginModelName
			}
			if modelName == "" {
				return bytes.NewReader(cachedBody), nil
			}
			body, err := sjson.SetBytes(cachedBody, "model", modelName)
			if err != nil {
				return nil, errors.Wrap(err, "set Moon model failed")
			}
			return bytes.NewReader(body), nil
		}
		var bodyMap map[string]interface{}
		if err := common.Unmarshal(cachedBody, &bodyMap); err == nil {
			bodyMap["model"] = info.UpstreamModelName
			upstreamModel := info.UpstreamModelName
			if upstreamModel == "" {
				upstreamModel = info.OriginModelName
			}
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(upstreamModel)), "veo-3-1") {
				if resolution, ok := bodyMap["resolution"].(string); ok && strings.EqualFold(strings.TrimSpace(resolution), "auto") {
					bodyMap["resolution"] = "720p"
				}
			}
			if newBody, err := common.Marshal(bodyMap); err == nil {
				return bytes.NewReader(newBody), nil
			}
		}
		return bytes.NewReader(cachedBody), nil
	}

	if strings.Contains(contentType, "multipart/form-data") {
		formData, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return bytes.NewReader(cachedBody), nil
		}
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		writer.WriteField("model", info.UpstreamModelName)
		for key, values := range formData.Value {
			if key == "model" {
				continue
			}
			for _, v := range values {
				writer.WriteField(key, v)
			}
		}
		for fieldName, fileHeaders := range formData.File {
			for _, fh := range fileHeaders {
				f, err := fh.Open()
				if err != nil {
					continue
				}
				ct := fh.Header.Get("Content-Type")
				if ct == "" || ct == "application/octet-stream" {
					buf512 := make([]byte, 512)
					n, _ := io.ReadFull(f, buf512)
					ct = http.DetectContentType(buf512[:n])
					// Re-open after sniffing so the full content is copied below
					f.Close()
					f, err = fh.Open()
					if err != nil {
						continue
					}
				}
				h := make(textproto.MIMEHeader)
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, fh.Filename))
				h.Set("Content-Type", ct)
				part, err := writer.CreatePart(h)
				if err != nil {
					f.Close()
					continue
				}
				io.Copy(part, f)
				f.Close()
			}
		}
		writer.Close()
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())
		return &buf, nil
	}

	return common.NewReplayableBodyReader(storage), nil
}

// DoRequest delegates to common helper.
func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

// DoResponse handles upstream response, returns taskID etc.
func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *dto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	if a.cangyuan {
		var upstream struct {
			ID     string `json:"id"`
			TaskID string `json:"task_id"`
		}
		if err := common.Unmarshal(responseBody, &upstream); err != nil || (upstream.ID == "" && upstream.TaskID == "") {
			return "", nil, service.TaskErrorWrapperLocal(errors.New("invalid video submission response"), "invalid_response", http.StatusBadGateway)
		}
		upstreamID := upstream.ID
		if upstreamID == "" {
			upstreamID = upstream.TaskID
		}
		video := dto.NewOpenAIVideo()
		video.ID = info.PublicTaskID
		video.TaskID = info.PublicTaskID
		video.Model = info.OriginModelName
		video.CreatedAt = time.Now().Unix()
		body, err := common.Marshal(video)
		if err != nil {
			return "", nil, service.TaskErrorWrapperLocal(errors.New("invalid video submission response"), "invalid_response", http.StatusBadGateway)
		}
		c.Data(http.StatusOK, "application/json", body)
		return upstreamID, body, nil
	}

	// Parse Sora response
	var dResp responseTask
	if err := common.Unmarshal(responseBody, &dResp); err != nil {
		taskErr = service.TaskErrorWrapper(errors.Wrap(err, "upstream response parse failed"), "unmarshal_response_body_failed", http.StatusInternalServerError)
		return
	}

	upstreamID := dResp.ID
	if upstreamID == "" {
		upstreamID = dResp.TaskID
	}
	if upstreamID == "" {
		taskErr = service.TaskErrorWrapper(fmt.Errorf("task_id is empty"), "invalid_response", http.StatusInternalServerError)
		return
	}

	// 使用公开 task_xxxx ID 返回给客户端
	dResp.ID = info.PublicTaskID
	dResp.TaskID = info.PublicTaskID
	c.JSON(http.StatusOK, dResp)
	return upstreamID, common.SanitizeVideoTaskResponse(responseBody, info.PublicTaskID), nil
}

// FetchTask fetch task status
func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	return a.FetchTaskWithContext(context.Background(), baseUrl, key, body, proxy)
}

func (a *TaskAdaptor) FetchTaskWithContext(ctx context.Context, baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid task_id")
	}

	uri := strings.TrimRight(baseUrl, "/") + "/v1/videos/" + url.PathEscape(taskID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+key)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	if a.cangyuan {
		req.Header.Set("Accept", "application/json")
		scopedClient := *client
		scopedClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
		if scopedClient.Timeout <= 0 || scopedClient.Timeout > 30*time.Second {
			scopedClient.Timeout = 30 * time.Second
		}
		return scopedClient.Do(req)
	}
	base, err := url.Parse(baseUrl)
	if err == nil && strings.EqualFold(base.Hostname(), "moon.sixai.cc") {
		req.Header.Set("User-Agent", "Moon-API/1.0")
		moonClient := *client
		if moonClient.Timeout <= 0 || moonClient.Timeout > 30*time.Second {
			moonClient.Timeout = 30 * time.Second
		}
		return moonClient.Do(req)
	}
	return client.Do(req)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	if a.cangyuan {
		return parseCangyuanTaskResult(respBody)
	}
	if a.isMoonGateway() {
		return parseMoonTaskResult(respBody)
	}
	resTask := responseTask{}
	if err := common.Unmarshal(respBody, &resTask); err != nil {
		return nil, errors.Wrap(err, "unmarshal task result failed")
	}

	taskResult := relaycommon.TaskInfo{
		Code: 0,
	}

	switch resTask.Status {
	case "queued", "pending":
		taskResult.Status = model.TaskStatusQueued
	case "processing", "in_progress":
		taskResult.Status = model.TaskStatusInProgress
	case "completed":
		taskResult.Status = model.TaskStatusSuccess
		// Url intentionally left empty — the caller constructs the proxy URL using the public task ID
	case "failed", "cancelled":
		taskResult.Status = model.TaskStatusFailure
		if resTask.Error != nil {
			taskResult.Reason = resTask.Error.Message
		} else {
			taskResult.Reason = "task failed"
		}
	default:
	}
	if resTask.Progress > 0 && resTask.Progress < 100 {
		taskResult.Progress = fmt.Sprintf("%d%%", resTask.Progress)
	}

	return &taskResult, nil
}

func (a *TaskAdaptor) AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int {
	if !a.isMoonGateway() || task == nil || taskResult == nil || taskResult.TotalTokens <= 0 {
		return 0
	}
	modelName := task.Properties.OriginModelName
	if task.PrivateData.BillingContext != nil && task.PrivateData.BillingContext.OriginModelName != "" {
		modelName = task.PrivateData.BillingContext.OriginModelName
	}
	if !isMoonSeedanceTokenModel(modelName) {
		return 0
	}
	billing := task.PrivateData.BillingContext
	if billing == nil || billing.ModelRatio <= 0 || billing.GroupRatio <= 0 {
		return 0
	}
	rateRatio := 1.0
	if billing.OtherRatios != nil && billing.OtherRatios[moonRateRatioKey] > 0 {
		rateRatio = billing.OtherRatios[moonRateRatioKey]
	}
	quota, _ := common.QuotaRoundChecked(float64(taskResult.TotalTokens) * billing.ModelRatio * billing.GroupRatio * rateRatio)
	return quota
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	if task.PrivateData.CangyuanVideo {
		return common.Marshal(task.ToOpenAIVideo())
	}
	if a.isMoonGateway() || isMoonVideoModel(task.Properties.OriginModelName) {
		video := task.ToOpenAIVideo()
		if task.Status == model.TaskStatusFailure {
			video.Error = &dto.OpenAIVideoError{Message: common.SanitizeTaskFailureReason(task.FailReason), Code: "moon_video_failed"}
		}
		return common.Marshal(video)
	}
	data := task.Data
	var err error
	if data, err = sjson.SetBytes(data, "id", task.TaskID); err != nil {
		return nil, errors.Wrap(err, "set id failed")
	}
	return data, nil
}

func (a *TaskAdaptor) isMoonGateway() bool {
	parsed, err := url.Parse(a.baseURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), "moon.sixai.cc")
}

func validateMoonVideoRequest(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	var request moonVideoRequest
	if err := common.UnmarshalBodyReusable(c, &request); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if strings.TrimSpace(request.Model) == "" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("model field is required"), "missing_model", http.StatusBadRequest)
	}
	if !isMoonVideoModel(request.Model) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("model %s is not priced yet", request.Model), "model_not_priced", http.StatusBadRequest)
	}
	if request.Model == "seedance2.0-fast-PT" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("model is not accepting new generations"), "model_not_ready", http.StatusServiceUnavailable)
	}
	if (request.Model == "seedance2.0-9-3-3-PT" || request.Model == "seedance2.5-30-10-10-PT") && moonRequestHasVideo(request) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("this PT model does not support reference video"), "reference_video_unsupported", http.StatusBadRequest)
	}
	if strings.TrimSpace(request.Prompt) == "" && !moonContentHasText(request.Content) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("prompt or text content is required"), "invalid_request", http.StatusBadRequest)
	}
	duration, err := moonDuration(request)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_seconds", http.StatusBadRequest)
	}
	if request.Model == "minimax-h3" {
		if request.Duration == nil && request.Seconds == nil {
			return service.TaskErrorWrapperLocal(fmt.Errorf("H3 duration is required"), "invalid_seconds", http.StatusBadRequest)
		}
		if duration < 4 || duration > 15 {
			return service.TaskErrorWrapperLocal(fmt.Errorf("H3 duration must be between 4 and 15 seconds"), "invalid_seconds", http.StatusBadRequest)
		}
		if _, configured, priceErr := operation_setting.ResolveVideoTierPrice(request.Model, moonRequestResolution(request), false, 1); !configured || priceErr != nil {
			return service.TaskErrorWrapperLocal(fmt.Errorf("unsupported H3 pricing tier"), "unsupported_pricing_tier", http.StatusBadRequest)
		}
	} else if isMoonSeedanceTokenModel(request.Model) {
		maxDuration := 15
		if request.Model == "seedance-2-5-official" {
			maxDuration = 30
		}
		if (request.Duration != nil || request.Seconds != nil) && duration != -1 && (duration < 4 || duration > maxDuration) {
			return service.TaskErrorWrapperLocal(fmt.Errorf("Seedance duration must be -1 or between 4 and %d seconds", maxDuration), "invalid_seconds", http.StatusBadRequest)
		}
		if _, configured, priceErr := operation_setting.ResolveVideoTierPrice(request.Model, moonRequestResolution(request), moonRequestHasVideo(request), 1); !configured || priceErr != nil {
			return service.TaskErrorWrapperLocal(fmt.Errorf("unsupported Seedance pricing tier"), "unsupported_pricing_tier", http.StatusBadRequest)
		}
	} else {
		if request.Duration == nil && request.Seconds == nil {
			duration = moonDefaultDuration(request.Model)
		}
		if !moonDurationSupported(request.Model, duration) {
			return service.TaskErrorWrapperLocal(fmt.Errorf("unsupported %s duration", request.Model), "invalid_seconds", http.StatusBadRequest)
		}
		if _, configured, priceErr := operation_setting.ResolveVideoTierPrice(request.Model, moonRequestResolution(request), moonRequestHasVideo(request), 1); !configured || priceErr != nil {
			return service.TaskErrorWrapperLocal(fmt.Errorf("unsupported %s pricing tier", request.Model), "unsupported_pricing_tier", http.StatusBadRequest)
		}
	}
	action := constant.TaskActionTextGenerate
	if moonRequestHasReference(request) {
		action = constant.TaskActionGenerate
	}
	info.Action = action
	c.Set(moonRequestContextKey, request)
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model:    request.Model,
		Prompt:   request.Prompt,
		Duration: duration,
	})
	return nil
}

func moonContentHasText(content []map[string]interface{}) bool {
	for _, item := range content {
		if item["type"] == "text" {
			if text, ok := item["text"].(string); ok && strings.TrimSpace(text) != "" {
				return true
			}
		}
	}
	return false
}

func moonRequestHasReference(request moonVideoRequest) bool {
	if len(request.Videos) > 0 || len(request.ReferenceVideos) > 0 || len(request.Materials) > 0 {
		return true
	}
	for _, item := range request.Content {
		itemType, _ := item["type"].(string)
		if itemType != "" && itemType != "text" {
			return true
		}
	}
	return false
}

func moonRequestResolution(request moonVideoRequest) string {
	if request.Model == "minimax-h3" && strings.TrimSpace(request.Size) != "" {
		return request.Size
	}
	if strings.TrimSpace(request.Resolution) != "" {
		return request.Resolution
	}
	return request.Size
}

func moonInheritedVideoBasePrice(info *relaycommon.RelayInfo, modelName string) (float64, bool) {
	if isMoonSeedanceTokenModel(modelName) {
		if info != nil && info.PriceData.ModelRatio > 0 {
			return info.PriceData.ModelRatio * 2, true
		}
		modelRatio, ok, _ := ratio_setting.GetModelRatio(modelName)
		if !ok {
			modelRatio, ok = ratio_setting.GetDefaultModelRatioMap()[modelName]
		}
		return modelRatio * 2, ok && modelRatio > 0
	}
	if info != nil && info.PriceData.ModelPrice > 0 {
		return info.PriceData.ModelPrice, true
	}
	modelPrice, ok := ratio_setting.GetModelPrice(modelName, false)
	if !ok {
		modelPrice, ok = ratio_setting.GetDefaultModelPriceMap()[modelName]
	}
	return modelPrice, ok && modelPrice > 0
}

func estimateMoonVideoBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	value, ok := c.Get(moonRequestContextKey)
	if !ok {
		return nil
	}
	request, ok := value.(moonVideoRequest)
	if !ok {
		return nil
	}
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = request.Model
	}
	basePrice, ok := moonInheritedVideoBasePrice(info, modelName)
	if !ok {
		return nil
	}
	quote, configured, err := operation_setting.ResolveVideoTierPrice(
		modelName,
		moonRequestResolution(request),
		moonRequestHasVideo(request),
		basePrice,
	)
	if err != nil || !configured {
		return nil
	}
	priceRatio := quote.UnitPrice / basePrice
	var videoRate *dto.VideoTaskRate
	if info.TaskRelayInfo != nil {
		unitPrice, err := common.QuotaRoundStrict(quote.UnitPrice * info.PriceData.GroupRatioInfo.GroupRatio * common.QuotaPerUnit)
		if err == nil {
			videoRate = &dto.VideoTaskRate{Unit: string(quote.BillingUnit), UnitPriceQuota: int64(unitPrice)}
		}
		info.VideoRate = videoRate
	}
	if quote.BillingUnit == operation_setting.VideoBillingUnitPerSuccessfulTask {
		if priceRatio == 1 {
			return nil
		}
		return map[string]float64{relaycommon.TaskPriceTierRatioKey: priceRatio}
	}

	duration, _ := moonDuration(request)
	if quote.BillingUnit == operation_setting.VideoBillingUnitPerSecond {
		if duration <= 0 {
			duration = moonDefaultDuration(modelName)
		}
		billableSeconds := float64(duration)
		if isMoonWanModel(modelName) {
			billableSeconds += moonReferenceVideoSeconds(request)
			if value, ok := c.Get(moonQuoteContextKey); ok {
				if prepared, ok := value.(moonPreparedQuote); ok && prepared.Model == modelName && prepared.BillableSeconds > 0 {
					billableSeconds = prepared.BillableSeconds
				}
			}
		}
		if videoRate != nil {
			videoRate.Seconds = billableSeconds
		}
		return map[string]float64{
			"seconds":              billableSeconds,
			moonResolutionRatioKey: priceRatio,
		}
	}
	if quote.BillingUnit != operation_setting.VideoBillingUnitPerMillionTokens {
		return nil
	}
	if duration == -1 {
		if modelName == "seedance-2-5-official" {
			duration = 30
		} else {
			duration = 15
		}
	} else if duration <= 0 {
		duration = 5
	}
	// Real submissions prepare an authoritative free quote before estimating.
	// Keep direct adaptor callers conservative without trusting self-reported
	// reference durations: each input video can consume its model maximum.
	referenceMaxSeconds := 15
	if modelName == "seedance-2-5-official" {
		referenceMaxSeconds = 30
	}
	totalSeconds := float64(duration + moonReferenceVideoCount(request)*referenceMaxSeconds)
	estimatedTokens := totalSeconds * moonResolutionPixels(quote.Tier) * 60 / 1024
	if prepared, ok := c.Get(moonQuoteContextKey); ok {
		if upper, ok := prepared.(moonPreparedQuote); ok && upper.Model == modelName && upper.UpperBound > 0 {
			estimatedTokens = float64(upper.UpperBound)
		}
	}
	reservationRatio := estimatedTokens * 2 / common.QuotaPerUnit
	if reservationRatio <= 0 {
		reservationRatio = 1
	}
	return map[string]float64{
		moonRateRatioKey:             priceRatio,
		moonTokenReservationRatioKey: reservationRatio,
	}
}

func isMoonSeedanceTokenModel(modelName string) bool {
	switch modelName {
	case "seedance-2-0-mini-official", "seedance-2-0-fast-official", "seedance-2-0-official", "seedance-2-5-official":
		return true
	default:
		return false
	}
}

func isMoonVideoModel(modelName string) bool {
	switch modelName {
	case "minimax-h3",
		"wan3.0-video",
		"wan3.0-video-prime",
		"grok-v1.5-video",
		"seedance2.0-9-3-3-PT",
		"seedance2.5-30-10-10-PT",
		"SD2.5-30-10-10-PT-5.5",
		"seedance2.5-30-10-10-6",
		"seedance2.0-fast-PT":
		return true
	default:
		return isMoonSeedanceTokenModel(modelName)
	}
}

func isMoonWanModel(modelName string) bool {
	return modelName == "wan3.0-video" || modelName == "wan3.0-video-prime"
}

func isMoonPerSecondModel(modelName string) bool {
	return isMoonWanModel(modelName) ||
		modelName == "seedance2.0-9-3-3-PT" ||
		modelName == "seedance2.5-30-10-10-PT" ||
		modelName == "seedance2.0-fast-PT"
}

func moonDefaultDuration(modelName string) int {
	if modelName == "grok-v1.5-video" {
		return 6
	}
	return 5
}

func moonDurationSupported(modelName string, duration int) bool {
	switch modelName {
	case "wan3.0-video", "wan3.0-video-prime":
		return duration >= 2 && duration <= 30
	case "seedance2.0-9-3-3-PT", "seedance2.0-fast-PT":
		return duration >= 5 && duration <= 15
	case "seedance2.5-30-10-10-PT":
		return duration >= 4 && duration <= 30
	case "SD2.5-30-10-10-PT-5.5":
		return duration >= 4 && duration <= 30
	case "seedance2.5-30-10-10-6":
		return duration >= 5 && duration <= 30
	case "grok-v1.5-video":
		return duration >= 4 && duration <= 15
	default:
		return false
	}
}

func moonSeedanceTokenRate(modelName, resolution string, hasVideo bool) (float64, float64, bool) {
	basePrice, ok := moonInheritedVideoBasePrice(nil, modelName)
	if !ok {
		return 0, 0, false
	}
	quote, configured, err := operation_setting.ResolveVideoTierPrice(modelName, resolution, hasVideo, basePrice)
	if err != nil || !configured {
		return 0, 0, false
	}
	return quote.UnitPrice, basePrice, true
}

func moonDuration(request moonVideoRequest) (int, error) {
	duration, hasDuration, err := moonDurationValue(request.Duration)
	if err != nil {
		return 0, err
	}
	seconds, hasSeconds, err := moonDurationValue(request.Seconds)
	if err != nil {
		return 0, err
	}
	if hasDuration && hasSeconds && duration != seconds {
		return 0, fmt.Errorf("duration and seconds must match when both are provided")
	}
	if hasDuration {
		return duration, nil
	}
	if hasSeconds {
		return seconds, nil
	}
	return 0, nil
}

func moonDurationValue(value interface{}) (int, bool, error) {
	if value == nil {
		return 0, false, nil
	}
	switch duration := value.(type) {
	case float64:
		if duration != float64(int(duration)) {
			return 0, true, fmt.Errorf("duration must be an integer")
		}
		return int(duration), true, nil
	case string:
		seconds, err := strconv.Atoi(strings.TrimSpace(duration))
		if err != nil {
			return 0, true, fmt.Errorf("duration must be an integer")
		}
		return seconds, true, nil
	default:
		return 0, true, fmt.Errorf("duration must be an integer")
	}
}

func moonRequestHasVideo(request moonVideoRequest) bool {
	return moonReferenceVideoCount(request) > 0
}

func moonReferenceVideoCount(request moonVideoRequest) int {
	count := len(request.Videos) + len(request.ReferenceVideos) + len(request.Input.Videos)
	for _, media := range request.Materials {
		if strings.EqualFold(media.Type, "video") || strings.EqualFold(media.Type, "video_url") || strings.EqualFold(media.Type, "reference_video") || strings.EqualFold(media.Role, "reference_video") {
			count++
		}
	}
	for _, item := range request.Content {
		itemType, _ := item["type"].(string)
		_, hasURL := item["video_url"]
		if itemType == "video_url" || itemType == "reference_video" || hasURL {
			count++
		}
	}
	return count
}

func moonReferenceVideoSeconds(request moonVideoRequest) float64 {
	total := 0.0
	for _, media := range append(append(append([]moonVideoMedia{}, request.Videos...), request.ReferenceVideos...), request.Input.Videos...) {
		total += media.durationSeconds()
	}
	for _, media := range request.Materials {
		if strings.EqualFold(media.Type, "video") || strings.EqualFold(media.Type, "video_url") || strings.EqualFold(media.Type, "reference_video") || strings.EqualFold(media.Role, "reference_video") {
			total += media.durationSeconds()
		}
	}
	for _, item := range request.Content {
		itemType, _ := item["type"].(string)
		if itemType == "video_url" {
			total += moonNumericValue(item["durationSeconds"])
		}
	}
	return total
}

func (m moonVideoMedia) durationSeconds() float64 {
	if m.DurationSeconds != nil {
		return moonNumericValue(m.DurationSeconds)
	}
	if m.DurationSnake != nil {
		return moonNumericValue(m.DurationSnake)
	}
	return moonNumericValue(m.Duration)
}

func moonNumericValue(value interface{}) float64 {
	switch number := value.(type) {
	case float64:
		return number
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(number), 64)
		return parsed
	default:
		return 0
	}
}

func moonResolutionPixels(resolution string) float64 {
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "480p":
		return 854 * 480
	case "1080p":
		return 1920 * 1080
	case "4k":
		return 3840 * 2160
	default:
		return 1280 * 720
	}
}

func moonH3ResolutionRate(size, resolution string) float64 {
	basePrice, ok := moonInheritedVideoBasePrice(nil, "minimax-h3")
	if !ok {
		return 0
	}
	requested := size
	if strings.TrimSpace(requested) == "" {
		requested = resolution
	}
	quote, configured, err := operation_setting.ResolveVideoTierPrice("minimax-h3", requested, false, basePrice)
	if err != nil || !configured {
		return 0
	}
	return quote.UnitPrice
}

func parseMoonTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	return parseMoonTaskResultWithModel(respBody, "")
}

func parseMoonTaskResultWithModel(respBody []byte, modelName string) (*relaycommon.TaskInfo, error) {
	var response moonStatusResponse
	if err := common.Unmarshal(respBody, &response); err != nil {
		return nil, errors.Wrap(err, "unmarshal Moon video response failed")
	}
	if modelName != "" {
		response.Model = modelName
	}
	result := &relaycommon.TaskInfo{Code: 0}
	if response.Usage.TotalTokens != nil && *response.Usage.TotalTokens >= 0 {
		result.TotalTokens = *response.Usage.TotalTokens
	}
	result.Url = strings.TrimSpace(response.URL)
	if result.Url == "" {
		result.Url = strings.TrimSpace(response.Metadata.URL)
	}
	if result.Url == "" {
		result.Url = strings.TrimSpace(response.Output.ContentURL)
	}
	if result.Url == "" && len(response.Data) > 0 {
		result.Url = strings.TrimSpace(response.Data[0].URL)
	}
	switch strings.ToLower(strings.TrimSpace(response.Status)) {
	case "pending", "queued", "reserving", "submitted":
		result.Status = model.TaskStatusQueued
		result.Progress = taskcommon.ProgressQueued
	case "processing", "running", "in_progress", "usage_pending", "funding_pending", "settlement_balance_required", "commit_pending", "refund_pending", "release_pending", "submitting_unknown", "reservation_unknown":
		result.Status = model.TaskStatusInProgress
		result.Progress = taskcommon.ProgressInProgress
	case "done", "completed", "success", "succeeded":
		tokenModel := isMoonSeedanceTokenModel(response.Model) || response.Billing.Mode == "video_tokens" || response.Model == ""
		pendingBilling := response.Billing.State != "" && response.Billing.State != "settled" && response.Billing.State != "committed"
		if pendingBilling || (tokenModel && (response.Usage.TotalTokens == nil || *response.Usage.TotalTokens < 0)) {
			result.Status = model.TaskStatusInProgress
			result.Progress = taskcommon.ProgressInProgress
			return result, nil
		}
		result.Status = model.TaskStatusSuccess
		result.Progress = taskcommon.ProgressComplete
	case "failed", "cancelled", "canceled", "expired":
		result.Status = model.TaskStatusFailure
		result.Progress = taskcommon.ProgressComplete
		result.Reason = "Moon video task " + strings.ToLower(strings.TrimSpace(response.Status))
		if response.Error != nil && strings.TrimSpace(response.Error.Message) != "" {
			result.Reason = response.Error.Message
		}
	default:
		return nil, fmt.Errorf("unknown Moon video status: %s", response.Status)
	}
	return result, nil
}
