package music

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cangyuanmusic"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const quoteContext = "music_quote"

type TaskAdaptor struct{ taskcommon.BaseBilling }

func (*TaskAdaptor) Init(*relaycommon.RelayInfo) {}
func (*TaskAdaptor) GetModelList() []string      { return nil }
func (*TaskAdaptor) GetChannelName() string      { return "music" }

func (*TaskAdaptor) ValidateRequestAndSetAction(_ *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if !cangyuanmusic.IsChannel(info.ChannelType, info.ChannelBaseUrl) || info.UsingGroup != cangyuanmusic.Group || !cangyuanmusic.Supports(info.OriginModelName) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("music model is unavailable for this group"), "music_model_unavailable", http.StatusBadRequest)
	}
	info.Action = constant.TaskActionMusic
	return nil
}

func (*TaskAdaptor) Quote(c *gin.Context, info *relaycommon.RelayInfo) (cangyuanmusic.Quote, *dto.TaskError) {
	bad := func(err error) (cangyuanmusic.Quote, *dto.TaskError) {
		return cangyuanmusic.Quote{}, service.TaskErrorWrapperLocal(err, "invalid_music_request", http.StatusBadRequest)
	}
	if info.OriginModelName != info.UpstreamModelName {
		return bad(fmt.Errorf("music model mapping is not available"))
	}
	if !strings.HasPrefix(strings.ToLower(c.ContentType()), "application/json") {
		return bad(fmt.Errorf("Content-Type must be application/json"))
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return bad(err)
	}
	body, err := storage.Bytes()
	if err != nil {
		return bad(err)
	}
	if err := common.ValidateJSONTopLevelObjectUniqueKeys(body); err != nil {
		return bad(fmt.Errorf("expected a JSON object with unique fields"))
	}
	quote, err := cangyuanmusic.Prepare(info.UpstreamModelName, body)
	if err != nil {
		return bad(err)
	}
	if voice := quote.Params["voice_id"]; len(voice) > 0 {
		var id string
		_ = common.Unmarshal(voice, &id)
		upstream, err := cangyuanmusic.ResolveVoiceID(info.UserId, info.ChannelId, id)
		if err != nil {
			return bad(err)
		}
		quote.Params["voice_id"], _ = common.Marshal(upstream)
	}
	c.Set(quoteContext, quote)
	c.Set("music_wait", quote.Wait)
	return quote, nil
}

func (*TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	return strings.TrimRight(info.ChannelBaseUrl, "/") + "/v1/music", nil
}
func (*TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "YuAI-Music/1.0")
	if key := c.GetString("moon_upstream_idempotency_key"); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return nil
}
func (*TaskAdaptor) BuildRequestBody(c *gin.Context, _ *relaycommon.RelayInfo) (io.Reader, error) {
	value, _ := c.Get(quoteContext)
	quote, ok := value.(cangyuanmusic.Quote)
	if !ok {
		return nil, fmt.Errorf("missing music quote")
	}
	body, err := common.Marshal(quote.Params)
	return bytes.NewReader(body), err
}
func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, body)
}

func (*TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (string, []byte, *dto.TaskError) {
	defer resp.Body.Close()
	var upstream cangyuanmusic.UpstreamTask
	if err := common.DecodeJson(io.LimitReader(resp.Body, 1<<20), &upstream); err != nil || !strings.HasPrefix(upstream.ID, "task_") || len(upstream.ID) > 128 {
		return "", nil, service.TaskErrorWrapper(fmt.Errorf("invalid music submission response"), "invalid_response", http.StatusBadGateway)
	}
	task := &model.Task{TaskID: info.PublicTaskID, Status: model.TaskStatusQueued, Progress: "0%", SubmitTime: common.GetTimestamp(), Quota: info.PriceData.Quota, Properties: model.Properties{OriginModelName: info.OriginModelName}}
	c.JSON(http.StatusOK, task.PublicMusicTask())
	return upstream.ID, nil, nil
}

func (a *TaskAdaptor) FetchTask(base, key string, body map[string]any, proxy string) (*http.Response, error) {
	return a.FetchTaskWithContext(context.Background(), base, key, body, proxy)
}
func (*TaskAdaptor) FetchTaskWithContext(ctx context.Context, base, key string, body map[string]any, proxy string) (*http.Response, error) {
	id, ok := body["task_id"].(string)
	if !ok || !strings.HasPrefix(id, "task_") {
		return nil, fmt.Errorf("invalid music task identity")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/music/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "YuAI-Music/1.0")
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, err
	}
	scoped := *client
	scoped.Timeout = 10 * time.Second
	scoped.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return scoped.Do(req)
}

func (*TaskAdaptor) ParseTaskResult(body []byte) (*relaycommon.TaskInfo, error) {
	var report cangyuanmusic.UpstreamTask
	if err := common.Unmarshal(body, &report); err != nil {
		return nil, fmt.Errorf("invalid music task response")
	}
	result := &relaycommon.TaskInfo{}
	switch report.Status {
	case "queued", "pending":
		result.Status = model.TaskStatusQueued
	case "in_progress", "processing", "running":
		result.Status = model.TaskStatusInProgress
	case "completed", "succeeded", "success":
		assets, err := report.Assets()
		if err != nil {
			return nil, err
		}
		result.Status = model.TaskStatusSuccess
		result.Url = assets[0]
	case "failed", "cancelled", "canceled":
		result.Status = model.TaskStatusFailure
		result.Reason = "Audio task failed"
	default:
		return nil, fmt.Errorf("unrecognized music task status")
	}
	return result, nil
}
