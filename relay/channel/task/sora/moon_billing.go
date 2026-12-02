package sora

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const moonQuoteContextKey = "moon_video_prepared_quote"

type moonPreparedQuote struct {
	Model           string
	UpperBound      int64
	BillableSeconds float64
}

// MoonVideoQuote contains only the gateway's sell price and reservation basis.
type MoonVideoQuote struct {
	Model                    string                             `json:"model"`
	BillingUnit              operation_setting.VideoBillingUnit `json:"billing_unit"`
	UnitPrice                float64                            `json:"unit_price"`
	Resolution               string                             `json:"resolution"`
	Seconds                  int                                `json:"seconds"`
	BillableSeconds          float64                            `json:"billable_seconds"`
	HasReferenceVideo        bool                               `json:"with_reference_video"`
	EstimatedTokenUpperBound int64                              `json:"estimated_token_upper_bound,omitempty"`
	ReservationIsEstimate    bool                               `json:"reservation_is_estimate"`
}

// PrepareBilling obtains the free upstream quote before any funding or creation.
// The upstream cost is deliberately excluded from the prepared reservation.
func (a *TaskAdaptor) PrepareBilling(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if !a.isMoonGateway() {
		return nil
	}
	value, exists := c.Get(moonRequestContextKey)
	request, ok := value.(moonVideoRequest)
	if !exists || !ok {
		return service.TaskErrorWrapperLocal(fmt.Errorf("missing Moon request"), "invalid_request", http.StatusBadRequest)
	}
	if prepared, ok := c.Get(moonQuoteContextKey); ok {
		if quote, ok := prepared.(moonPreparedQuote); ok && quote.Model == request.Model {
			return nil
		}
	}
	body, err := a.BuildRequestBody(c, info)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	requestContext, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestContext, http.MethodPost, strings.TrimRight(a.baseURL, "/")+"/v1/video/quote", body)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "quote_unavailable", http.StatusBadGateway)
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Moon-API/1.0")
	client, err := service.GetHttpClientWithProxy(info.ChannelSetting.Proxy)
	if err != nil {
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote unavailable"), "quote_unavailable", http.StatusBadGateway)
	}
	// Quotes use server credentials and must never follow an unexpected redirect.
	quoteClient := *client
	quoteClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := quoteClient.Do(req)
	if err != nil {
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote unavailable"), "quote_unavailable", http.StatusBadGateway)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote unavailable"), "quote_unavailable", http.StatusBadGateway)
	}
	var upstream struct {
		EstimatedTokenUpperBound int64   `json:"estimated_token_upper_bound"`
		BillableSeconds          float64 `json:"billable_seconds"`
		Error                    *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := common.Unmarshal(data, &upstream); err != nil {
		return service.TaskErrorWrapperLocal(fmt.Errorf("invalid video quote"), "quote_unavailable", http.StatusBadGateway)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || upstream.Error != nil {
		status, code := http.StatusBadGateway, "quote_unavailable"
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			status = resp.StatusCode
		}
		if upstream.Error != nil && upstream.Error.Code != "" {
			code = upstream.Error.Code
		}
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote rejected; check request parameters"), code, status)
	}
	if isMoonSeedanceTokenModel(request.Model) && upstream.EstimatedTokenUpperBound <= 0 {
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote has no token reservation"), "quote_unavailable", http.StatusBadGateway)
	}
	if isMoonWanModel(request.Model) && (upstream.BillableSeconds <= 0 || math.IsNaN(upstream.BillableSeconds) || math.IsInf(upstream.BillableSeconds, 0)) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote has no billable duration"), "quote_unavailable", http.StatusBadGateway)
	}
	prepared := moonPreparedQuote{Model: request.Model, UpperBound: upstream.EstimatedTokenUpperBound, BillableSeconds: upstream.BillableSeconds}
	quote, taskErr := moonSellQuote(c, info, &prepared)
	if taskErr != nil {
		return taskErr
	}
	units := 1.0
	switch quote.BillingUnit {
	case operation_setting.VideoBillingUnitPerMillionTokens:
		units = float64(quote.EstimatedTokenUpperBound) / 1_000_000
	case operation_setting.VideoBillingUnitPerSecond:
		units = quote.BillableSeconds
	}
	if _, err := common.QuotaRoundStrict(units * quote.UnitPrice * info.PriceData.GroupRatioInfo.GroupRatio * common.QuotaPerUnit); err != nil {
		return service.TaskErrorWrapperLocal(fmt.Errorf("video quote is out of quota range"), "quote_unavailable", http.StatusBadGateway)
	}
	c.Set(moonQuoteContextKey, prepared)
	return nil
}

func (a *TaskAdaptor) MoonVideoQuote(c *gin.Context, info *relaycommon.RelayInfo) (*MoonVideoQuote, *dto.TaskError) {
	if taskErr := a.PrepareBilling(c, info); taskErr != nil {
		return nil, taskErr
	}
	var prepared *moonPreparedQuote
	if value, ok := c.Get(moonQuoteContextKey); ok {
		if quote, ok := value.(moonPreparedQuote); ok {
			prepared = &quote
		}
	}
	return moonSellQuote(c, info, prepared)
}

func moonSellQuote(c *gin.Context, info *relaycommon.RelayInfo, prepared *moonPreparedQuote) (*MoonVideoQuote, *dto.TaskError) {
	value, ok := c.Get(moonRequestContextKey)
	request, valid := value.(moonVideoRequest)
	if !ok || !valid {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("missing Moon request"), "invalid_request", http.StatusBadRequest)
	}
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = request.Model
	}
	basePrice, priced := moonInheritedVideoBasePrice(info, modelName)
	if !priced {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("model price unavailable"), "model_not_priced", http.StatusBadRequest)
	}
	tier, configured, err := operation_setting.ResolveVideoTierPrice(modelName, moonRequestResolution(request), moonRequestHasVideo(request), basePrice)
	if err != nil || !configured {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("unsupported video pricing tier"), "unsupported_pricing_tier", http.StatusBadRequest)
	}
	duration, _ := moonDuration(request)
	if duration == 0 {
		duration = moonDefaultDuration(modelName)
	}
	quote := &MoonVideoQuote{Model: modelName, BillingUnit: tier.BillingUnit, UnitPrice: tier.UnitPrice, Resolution: tier.Tier, Seconds: duration, HasReferenceVideo: moonRequestHasVideo(request), ReservationIsEstimate: isMoonSeedanceTokenModel(modelName)}
	if tier.BillingUnit == operation_setting.VideoBillingUnitPerSecond {
		quote.BillableSeconds = float64(duration)
		if isMoonWanModel(modelName) {
			quote.BillableSeconds += moonReferenceVideoSeconds(request)
		}
	}
	if prepared != nil {
		quote.EstimatedTokenUpperBound = prepared.UpperBound
		if prepared.BillableSeconds > 0 {
			quote.BillableSeconds = prepared.BillableSeconds
		}
	}
	return quote, nil
}

// MoonActualQuota distinguishes missing usage from an authoritative zero bill.
// task.Data must hold the current raw upstream response.
func (a *TaskAdaptor) MoonActualQuota(task *model.Task, result *relaycommon.TaskInfo) (int, bool) {
	if task == nil || result == nil || result.Status != model.TaskStatusSuccess {
		return 0, false
	}
	modelName := task.Properties.OriginModelName
	billing := task.PrivateData.BillingContext
	if billing != nil && billing.OriginModelName != "" {
		modelName = billing.OriginModelName
	}
	if !isMoonVideoModel(modelName) {
		return 0, false
	}
	if !isMoonSeedanceTokenModel(modelName) {
		return task.Quota, true
	}
	var response moonStatusResponse
	if common.Unmarshal(task.Data, &response) != nil || response.Usage.TotalTokens == nil || *response.Usage.TotalTokens < 0 {
		return 0, false
	}
	if billing == nil || billing.ModelRatio < 0 || billing.GroupRatio < 0 {
		return 0, false
	}
	rate := 1.0
	if billing.OtherRatios[moonRateRatioKey] > 0 {
		rate = billing.OtherRatios[moonRateRatioKey]
	}
	amount := float64(*response.Usage.TotalTokens) * billing.ModelRatio * billing.GroupRatio * rate
	quota, clamp := common.QuotaRoundChecked(amount)
	return quota, clamp == nil
}

func (a *TaskAdaptor) ParseTaskResultWithModel(body []byte, modelName string) (*relaycommon.TaskInfo, error) {
	if !a.isMoonGateway() {
		return a.ParseTaskResult(body)
	}
	return parseMoonTaskResultWithModel(body, modelName)
}
