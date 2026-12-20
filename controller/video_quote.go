package controller

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel/task/sora"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// VideoQuote returns the gateway's selling price without reserving funds or
// creating a task. Upstream quote costs are deliberately never returned.
func VideoQuote(c *gin.Context) {
	defer service.ReleaseCurrentChannelPoolLease(c)
	defer service.ReleaseCurrentProviderAccountLease(c)
	info, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("cannot prepare video quote"), "quote_failed", http.StatusInternalServerError))
		return
	}
	info.InitChannelMeta(c)
	base, _ := url.Parse(info.ChannelBaseUrl)
	cangyuan := common.IsCangyuanVideoChannel(info.ChannelType, info.ChannelBaseUrl)
	if !cangyuan && (base == nil || !strings.EqualFold(base.Hostname(), "moon.sixai.cc")) {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("video quote is unavailable for this model"), "quote_unsupported", http.StatusBadRequest))
		return
	}
	adaptor := &sora.TaskAdaptor{}
	adaptor.Init(info)
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	info.UpstreamModelName = info.OriginModelName
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("video quote model mapping failed"), "model_mapping_failed", http.StatusBadRequest))
		return
	}
	if cangyuan {
		quote, taskErr := adaptor.CangyuanQuote(c, info)
		if taskErr != nil {
			respondTaskError(c, taskErr)
			return
		}
		group := helper.HandleGroupRatio(c, info)
		quota, err := common.QuotaRoundStrict(quote.Amount * common.QuotaPerUnit * group.GroupRatio)
		if err != nil {
			respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("video quote is out of range"), "quote_failed", http.StatusBadRequest))
			return
		}
		response := gin.H{
			"model": info.OriginModelName, "currency": "credits", "billing_unit": quote.Rate.Unit,
			"resolution": quote.Resolution, "seconds": quote.Rate.Seconds,
			"total_credits":  float64(quota) / common.QuotaPerUnit,
			"reserved_quota": quota, "quota_per_credit": common.QuotaPerUnit,
			"with_reference_video": quote.HasReferenceVideo, "reservation_is_estimate": quote.Estimate,
		}
		if quote.Rate.Unit != "recorded_usage" {
			response["unit_price"] = quote.UnitPrice * group.GroupRatio
		}
		if quote.Rate.Unit == string(operation_setting.VideoBillingUnitPerSecond) && !quote.Estimate {
			response["billable_seconds"] = quote.Rate.Seconds
		}
		c.JSON(http.StatusOK, response)
		return
	}
	info.PriceData, err = helper.ModelPriceHelperPerCall(c, info)
	if err != nil {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("video price is unavailable"), "model_price_error", http.StatusBadRequest))
		return
	}
	quote, taskErr := adaptor.MoonVideoQuote(c, info)
	if taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	units := 1.0
	switch quote.BillingUnit {
	case operation_setting.VideoBillingUnitPerSecond:
		units = quote.BillableSeconds
	case operation_setting.VideoBillingUnitPerMillionTokens:
		units = float64(quote.EstimatedTokenUpperBound) / 1_000_000
	}
	unitPrice := quote.UnitPrice * info.PriceData.GroupRatioInfo.GroupRatio
	quota, err := common.QuotaFromFloatStrict(units * unitPrice * common.QuotaPerUnit)
	if err != nil || math.IsNaN(unitPrice) || math.IsInf(unitPrice, 0) || unitPrice < 0 {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("video quote is out of range"), "quote_failed", http.StatusBadRequest))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"model":                       info.OriginModelName,
		"currency":                    "credits",
		"billing_unit":                quote.BillingUnit,
		"resolution":                  quote.Resolution,
		"seconds":                     quote.Seconds,
		"billable_seconds":            quote.BillableSeconds,
		"unit_price":                  unitPrice,
		"total_credits":               float64(quota) / common.QuotaPerUnit,
		"reserved_quota":              quota,
		"quota_per_credit":            common.QuotaPerUnit,
		"estimated_token_upper_bound": quote.EstimatedTokenUpperBound,
		"with_reference_video":        quote.HasReferenceVideo,
		"reservation_is_estimate":     quote.ReservationIsEstimate,
	})
}
