package sora

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cangyuanvideo"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func (a *TaskAdaptor) CangyuanQuote(c *gin.Context, info *relaycommon.RelayInfo) (cangyuanvideo.VideoQuote, *dto.TaskError) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return cangyuanvideo.VideoQuote{}, service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	body, err := storage.Bytes()
	if err != nil {
		return cangyuanvideo.VideoQuote{}, service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	quote, err := cangyuanvideo.QuoteDetails(info.UpstreamModelName, body)
	if err != nil {
		return cangyuanvideo.VideoQuote{}, service.TaskErrorWrapperLocal(err, "video_price_unavailable", http.StatusBadRequest)
	}
	return quote, nil
}

func parseCangyuanTaskResult(body []byte) (*relaycommon.TaskInfo, error) {
	var response struct {
		Status   string      `json:"status"`
		VideoURL string      `json:"video_url"`
		Progress interface{} `json:"progress"`
		Data     []struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := common.Unmarshal(body, &response); err != nil {
		return nil, errors.New("invalid video status response")
	}
	result := &relaycommon.TaskInfo{}
	switch strings.ToLower(strings.TrimSpace(response.Status)) {
	case "queued", "pending":
		result.Status = model.TaskStatusQueued
	case "in_progress", "processing", "running":
		result.Status = model.TaskStatusInProgress
	case "completed", "success", "succeeded":
		result.Status = model.TaskStatusSuccess
		result.Url = strings.TrimSpace(response.VideoURL)
		if result.Url == "" && len(response.Data) > 0 {
			result.Url = strings.TrimSpace(response.Data[0].URL)
		}
		destination, err := url.Parse(result.Url)
		if err != nil || destination.Scheme != "https" || destination.Hostname() == "" || destination.User != nil {
			return nil, errors.New("video result URL is unavailable")
		}
	case "failed", "canceled", "cancelled":
		result.Status = model.TaskStatusFailure
		result.Reason = "Video generation failed"
	default:
		return nil, errors.New("unrecognized video status")
	}
	if response.Progress != nil {
		progress, err := strconv.Atoi(strings.TrimSuffix(fmt.Sprint(response.Progress), "%"))
		if err == nil && progress >= 0 && progress <= 100 {
			result.Progress = strconv.Itoa(progress) + "%"
		}
	}
	return result, nil
}

// CangyuanActualQuota reads the consumption entry for this exact upstream task.
// The public task response does not carry price or usage for every video model.
func (a *TaskAdaptor) CangyuanActualQuota(ctx context.Context, key, proxy string, task *model.Task) (int, bool) {
	billing := task.PrivateData.BillingContext
	if !a.cangyuan || billing == nil || task.PrivateData.UpstreamTaskID == "" || task.Properties.UpstreamModelName == "" {
		return 0, false
	}
	requestContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestContext, http.MethodGet, strings.TrimRight(a.baseURL, "/")+"/api/log/token", nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return 0, false
	}
	scopedClient := *client
	scopedClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := scopedClient.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	return cangyuanLogQuota(io.LimitReader(resp.Body, 8<<20), task)
}

func cangyuanLogQuota(body io.Reader, task *model.Task) (int, bool) {
	var response struct {
		Success bool `json:"success"`
		Data    []struct {
			Type  int    `json:"type"`
			Model string `json:"model_name"`
			Quota *int64 `json:"quota"`
			Other string `json:"other"`
		} `json:"data"`
	}
	if err := common.DecodeJson(body, &response); err != nil || !response.Success {
		return 0, false
	}
	quota, matched := 0, false
	for _, row := range response.Data {
		if row.Type != model.LogTypeConsume || row.Model != task.Properties.UpstreamModelName || row.Quota == nil || *row.Quota < 0 {
			continue
		}
		var other struct {
			TaskID      string  `json:"task_id"`
			ActualQuota *int64  `json:"actual_quota"`
			GroupRatio  float64 `json:"group_ratio"`
			ActualUsage struct {
				Known         bool     `json:"known"`
				OutputSeconds float64  `json:"vs"`
				InputSeconds  *float64 `json:"ivs"`
			} `json:"actual_usage"`
		}
		if err := common.UnmarshalJsonStr(row.Other, &other); err != nil || other.TaskID != task.PrivateData.UpstreamTaskID {
			continue
		}
		if matched || other.GroupRatio <= 0 || other.ActualQuota == nil || *other.ActualQuota != *row.Quota {
			return 0, false
		}
		amount := float64(*row.Quota) / cangyuanvideo.UpstreamQuotaPerUnit / other.GroupRatio
		settled, err := common.QuotaRoundStrict(amount * cangyuanvideo.SellMultiplier * common.QuotaPerUnit * task.PrivateData.BillingContext.GroupRatio)
		if err != nil {
			return 0, false
		}
		if *row.Quota > 0 {
			if task.PrivateData.CangyuanQuotedQuota != nil {
				settled = *task.PrivateData.CangyuanQuotedQuota
			} else if price := task.PrivateData.CangyuanMeterUnitPrice; price != nil && other.ActualUsage.Known &&
				other.ActualUsage.OutputSeconds > 0 && other.ActualUsage.InputSeconds != nil && *other.ActualUsage.InputSeconds >= 0 {
				seconds := other.ActualUsage.OutputSeconds + *other.ActualUsage.InputSeconds
				settled, err = common.QuotaRoundStrict(seconds * *price * common.QuotaPerUnit)
				if err != nil {
					return 0, false
				}
			}
		}
		quota, matched = settled, true
	}
	return quota, matched
}
