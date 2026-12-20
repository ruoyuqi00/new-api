package controller

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cangyuanmusic"
	"github.com/QuantumNous/new-api/relay/channel/task/music"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func RelayMusic(c *gin.Context) {
	if len(c.Request.Header.Values("Idempotency-Key")) == 0 {
		c.Request.Header.Set("Idempotency-Key", common.NewRequestId())
	}
	RelayTask(c)
}

func musicQuoteContext(c *gin.Context) (*relaycommon.RelayInfo, *dto.TaskError) {
	info, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		return nil, service.TaskErrorWrapperLocal(errors.New("cannot prepare audio request"), "invalid_request", http.StatusBadRequest)
	}
	info.InitChannelMeta(c)
	adaptor := &music.TaskAdaptor{}
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return nil, taskErr
	}
	info.UpstreamModelName = info.OriginModelName
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		return nil, service.TaskErrorWrapperLocal(errors.New("cannot resolve music model"), "invalid_request", http.StatusBadRequest)
	}
	return info, nil
}

func MusicQuote(c *gin.Context) {
	defer service.ReleaseCurrentChannelPoolLease(c)
	defer service.ReleaseCurrentProviderAccountLease(c)
	info, taskErr := musicQuoteContext(c)
	if taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	adaptor := &music.TaskAdaptor{}
	quote, taskErr := adaptor.Quote(c, info)
	if taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	group := helper.HandleGroupRatio(c, info)
	quota, err := common.QuotaRoundStrict(quote.Amount * group.GroupRatio * common.QuotaPerUnit)
	if err != nil || quota <= 0 {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("audio price is unavailable"), "music_price_unavailable", http.StatusBadRequest))
		return
	}
	quote.Amount = float64(quota) / common.QuotaPerUnit
	quote.UnitPrice *= group.GroupRatio
	c.JSON(http.StatusOK, quote)
}

func MusicTask(c *gin.Context) {
	task, exists, err := model.GetByTaskId(c.GetInt("id"), c.Param("task_id"))
	if err != nil {
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Could not load audio task")
		return
	}
	if !exists || !task.IsMusicTask() {
		videoProxyError(c, http.StatusNotFound, "invalid_request_error", "Audio task not found")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, task.PublicMusicTask())
}

func respondMusicReplay(c *gin.Context, replay *service.MoonVideoIdempotencyReplay) {
	if replay.Task != nil && replay.Task.IsMusicTask() {
		c.JSON(http.StatusOK, replay.Task.PublicMusicTask())
		return
	}
	task := &model.Task{TaskID: replay.PublicTaskID, Platform: "music", Status: model.TaskStatusUnknown}
	c.JSON(http.StatusAccepted, task.PublicMusicTask())
}

func respondMusicWait(c *gin.Context, userID int, taskID string) {
	deadline := time.NewTimer(25 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var latest *model.Task
	for {
		if task, ok, err := model.GetByTaskId(userID, taskID); err == nil && ok {
			latest = task
			if task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure {
				c.JSON(http.StatusOK, task.PublicMusicTask())
				return
			}
		}
		select {
		case <-c.Request.Context().Done():
			return
		case <-deadline.C:
			if latest == nil {
				latest = &model.Task{TaskID: taskID, Platform: "music", Status: model.TaskStatusQueued}
			}
			c.JSON(http.StatusAccepted, latest.PublicMusicTask())
			return
		case <-ticker.C:
		}
	}
}

func MusicContent(c *gin.Context) {
	task, exists, err := model.GetByTaskId(c.GetInt("id"), c.Param("task_id"))
	if err != nil {
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Could not load audio task")
		return
	}
	index, indexErr := strconv.Atoi(c.Param("index"))
	if !exists || !task.IsMusicTask() || task.Status != model.TaskStatusSuccess || indexErr != nil || index < 0 || index >= len(task.MusicAssetURLs()) {
		videoProxyError(c, http.StatusNotFound, "invalid_request_error", "Audio result not found")
		return
	}
	target := task.MusicAssetURLs()[index]
	fetchSetting := system_setting.GetFetchSetting()
	if !cangyuanmusic.IsAssetURL(target) || common.ValidateURLWithFetchSetting(target, true, false, fetchSetting.DomainFilterMode, fetchSetting.IpFilterMode, fetchSetting.DomainList, fetchSetting.IpList, fetchSetting.AllowedPorts, true) != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Audio result unavailable")
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, target, nil)
	if err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Audio result unavailable")
		return
	}
	if rangeValue := c.GetHeader("Range"); rangeValue != "" {
		if !strings.HasPrefix(rangeValue, "bytes=") || strings.Contains(rangeValue, ",") {
			c.Status(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		req.Header.Set("Range", rangeValue)
	}
	client := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Audio result unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.ContentLength > 128<<20 {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Audio result is too large")
		return
	}
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		c.Status(resp.StatusCode)
		return
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Audio result unavailable")
		return
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(mediaType, "audio/") {
		mediaType = "application/octet-stream"
	}
	for _, key := range []string{"Content-Range", "Content-Length", "Accept-Ranges"} {
		if value := resp.Header.Get(key); value != "" {
			c.Header(key, value)
		}
	}
	c.Header("Content-Type", mediaType)
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if mediaType == "application/octet-stream" || c.Query("download") == "1" {
		c.Header("Content-Disposition", "attachment")
	}
	c.Status(resp.StatusCode)
	if c.Request.Method != http.MethodHead {
		_, _ = io.Copy(c.Writer, io.LimitReader(resp.Body, 128<<20))
	}
}

func RegisterMusicVoice(c *gin.Context) {
	defer service.ReleaseCurrentChannelPoolLease(c)
	defer service.ReleaseCurrentProviderAccountLease(c)
	info, taskErr := musicQuoteContext(c)
	if taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	var input struct {
		Model   string `json:"model"`
		Name    string `json:"name"`
		URL     string `json:"url"`
		Consent bool   `json:"consent"`
	}
	if err := common.UnmarshalBodyReusable(c, &input); err != nil || input.Model != "elevenlabs-voice-changer" || info.UpstreamModelName != input.Model || !input.Consent || len(strings.TrimSpace(input.Name)) == 0 || len(input.Name) > 200 {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error", "Provide model=elevenlabs-voice-changer, name, url and consent=true")
		return
	}
	source, err := url.Parse(input.URL)
	if err != nil || source.Hostname() == "" || source.User != nil || (source.Scheme != "https" && source.Scheme != "http") {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error", "url must be a public HTTP(S) audio URL")
		return
	}
	body, err := common.Marshal(input)
	if err != nil {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error", "Invalid voice registration")
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, strings.TrimRight(info.ChannelBaseUrl, "/")+"/v1/audio/voices", bytes.NewReader(body))
	if err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Voice registration unavailable")
		return
	}
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "YuAI-Music/1.0")
	client, err := service.GetHttpClientWithProxy(info.ChannelSetting.Proxy)
	if err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Voice registration unavailable")
		return
	}
	scoped := *client
	scoped.Timeout = 25 * time.Second
	scoped.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := scoped.Do(req)
	if err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Voice registration unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		status := http.StatusBadGateway
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
			status = http.StatusBadRequest
		}
		videoProxyError(c, status, "invalid_request_error", "Voice registration did not succeed. Check the sample URL and audio format.")
		return
	}
	var output struct {
		VoiceID string `json:"voice_id"`
		ID      string `json:"id"`
	}
	if err := common.DecodeJson(io.LimitReader(resp.Body, 1<<20), &output); err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Voice registration response unavailable")
		return
	}
	if output.VoiceID == "" {
		output.VoiceID = output.ID
	}
	voiceID, err := cangyuanmusic.VoiceID(info.UserId, info.ChannelId, output.VoiceID)
	if err != nil {
		videoProxyError(c, http.StatusBadGateway, "server_error", "Voice registration response unavailable")
		return
	}
	c.JSON(http.StatusOK, gin.H{"voice_id": voiceID})
}
