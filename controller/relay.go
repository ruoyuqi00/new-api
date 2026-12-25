package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var (
	inputModerationEnabled = service.InputModerationEnabled
	checkInputModeration   = service.CheckInputModeration
)

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {

	requestId := c.GetString(common.RequestIdKey)
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		ws          *websocket.Conn
		relayInfo   *relaycommon.RelayInfo
	)

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIError())
			return
		}
		defer ws.Close()
	}

	defer func() {
		if newAPIError != nil && shouldWriteRelayErrorBody(relayInfo) {
			logger.LogError(c, fmt.Sprintf("relay error: %s", common.LocalLogPreview(newAPIError.Error())))
			if relayFormat != types.RelayFormatOpenAIRealtime && relayInfo != nil && relayInfo.IsStream && c.Writer.Written() {
				publicError := newAPIError.ToPublicOpenAIError(requestId)
				switch relayFormat {
				case types.RelayFormatClaude:
					_ = helper.ClaudeData(c, dto.ClaudeResponse{Type: "error", Error: newAPIError.ToPublicClaudeError(requestId)})
				case types.RelayFormatOpenAIResponses, types.RelayFormatOpenAIResponsesCompaction:
					_ = helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "error"}, common.GetJsonString(gin.H{
						"type": "error", "code": publicError.Code, "message": publicError.Message,
					}))
				default:
					_ = helper.ObjectData(c, gin.H{"error": publicError})
				}
				return
			}
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, newAPIError.ToPublicOpenAIError(requestId))
			case types.RelayFormatClaude:
				c.JSON(newAPIError.StatusCode, gin.H{
					"type":  "error",
					"error": newAPIError.ToPublicClaudeError(requestId),
				})
			default:
				if relayInfo != nil && relayInfo.ResponsesStreamRetryActive {
					c.Writer.Header().Del("Content-Type")
					c.Writer.Header().Del("Transfer-Encoding")
				}
				c.JSON(newAPIError.StatusCode, gin.H{
					"error": newAPIError.ToPublicOpenAIError(requestId),
				})
			}
		}
	}()

	request, err := helper.GetAndValidateRequest(c, relayFormat)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest)
		}
		return
	}

	relayInfo, err = relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}
	annotateInteractionCapture(c, relayInfo)
	defer updateInteractionCaptureModels(c, relayInfo)

	effectiveGroup := helper.ResolveEffectiveGroup(c, relayInfo)
	needSensitiveCheck := setting.ShouldCheckPromptSensitiveForGroup(effectiveGroup)
	needInputModeration := relayFormat != types.RelayFormatOpenAIRealtime &&
		relayInfo.RelayMode != relayconstant.RelayModeModerations &&
		inputModerationEnabled()
	needCountToken := constant.CountToken
	// Avoid building huge CombineText (strings.Join) when token counting and sensitive check are both disabled.
	var meta *types.TokenCountMeta
	if needSensitiveCheck || needInputModeration || needCountToken {
		meta = request.GetTokenCountMeta()
	} else {
		meta = fastTokenCountMetaForPricing(request)
	}

	sensitiveWordsDetected := false
	var detectedSensitiveWords []string
	if needSensitiveCheck && meta != nil {
		contains, words := service.CheckSensitiveText(meta.CombineText)
		if contains {
			logger.LogWarn(c, fmt.Sprintf("user sensitive words detected: %d match(es)", len(words)))
			sensitiveWordsDetected = true
			detectedSensitiveWords = words
		}
	}

	tokens, err := service.EstimateRequestToken(c, meta, relayInfo)
	if err == nil && sensitiveWordsDetected && !constant.CountToken {
		tokens, err = service.EstimateRequestTokenForBilling(c, meta, relayInfo)
	}
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
		return
	}

	relayInfo.SetEstimatePromptTokens(tokens)

	priceData, err := helper.ModelPriceHelper(c, relayInfo, tokens, meta)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest))
		return
	}
	if sensitiveWordsDetected {
		newAPIError = types.NewErrorWithStatusCode(
			errors.New("sensitive words detected"),
			types.ErrorCodeSensitiveWordsDetected,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
		inputQuota, quotaErr := service.CalculateLocalSensitiveInputQuota(relayInfo, tokens)
		if quotaErr != nil {
			logger.LogError(c, fmt.Sprintf("failed to calculate local sensitive input quota: %s", quotaErr.Error()))
		}
		chargeResult := service.ChargeLocalViolationFee(c, relayInfo, newAPIError, inputQuota, tokens, meta.CombineText, detectedSensitiveWords)
		newAPIError.SetMessage(chargeResult.PublicMessage())
		types.ErrOptionWithPublicError(chargeResult.PublicError())(newAPIError)
		return
	}
	if needInputModeration && meta != nil && strings.TrimSpace(meta.CombineText) != "" {
		moderationResult, moderationErr := checkInputModeration(c.Request.Context(), meta.CombineText)
		if moderationErr != nil {
			logger.LogWarn(c, fmt.Sprintf("input moderation unavailable, failing open: %s", common.LocalLogPreview(moderationErr.Error())))
		} else if moderationResult.Flagged {
			newAPIError = types.NewErrorWithStatusCode(
				errors.New("input blocked by content policy"),
				types.ErrorCodeViolationFeeInputModeration,
				http.StatusBadRequest,
				types.ErrOptionWithSkipRetry(),
			)
			service.ChargeInputModerationViolation(c, relayInfo, newAPIError, priceData.QuotaToPreConsume, moderationResult)
			return
		}
	}

	// common.SetContextKey(c, constant.ContextKeyTokenCountMeta, meta)

	if priceData.FreeModel {
		logger.LogInfo(c, fmt.Sprintf("模型 %s 免费，跳过预扣费", relayInfo.OriginModelName))
	} else {
		newAPIError = service.PreConsumeBilling(c, priceData.QuotaToPreConsume, relayInfo)
		if newAPIError != nil {
			return
		}
	}

	defer func() {
		// Only return quota if downstream failed and quota was actually pre-consumed
		if newAPIError != nil {
			newAPIError = service.NormalizeViolationFeeError(newAPIError)
			if relayInfo.Billing != nil && shouldRefundRelayFailure(relayInfo) {
				relayInfo.Billing.Refund(c)
			}
			service.ChargeViolationFeeIfNeeded(c, relayInfo, newAPIError)
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}
	if requirements, _ := common.GetContextKey(c, constant.ContextKeyImageSelectionRequirements); requirements != nil {
		retryParam.ImageRequirements, _ = requirements.(*model.ImageSelectionRequirements)
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil
	gatewayRetry := newGPTGatewayRetry()

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		if gatewayRetry.active && (!gatewayRetry.canDispatch(time.Now()) || c.Request.Context().Err() != nil) {
			break
		}
		relayInfo.RetryIndex = retryParam.GetRetry()
		previousAutoGroup := common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
		channel, channelErr := getChannel(c, relayInfo, retryParam)
		if channelErr != nil && gatewayRetry.active && gatewayRetry.originRetryAllowed &&
			gatewayRetry.canDispatch(time.Now()) && c.Request.Context().Err() == nil &&
			model.IsChannelEnabledForGroupModel(gatewayRetry.group, relayInfo.OriginModelName, gatewayRetry.originID) {
			// No alternate channel: repeat the origin within the same budget.
			// getChannel rechecks enabled state and reacquires concurrency capacity.
			common.SetContextKey(c, constant.ContextKeyAutoGroup, previousAutoGroup)
			retryParam.PrepareForRetry(gatewayRetry.originID, true)
			channel, channelErr = getChannel(c, relayInfo, retryParam)
		}
		if channelErr != nil {
			logger.LogError(c, channelErr.Error())
			newAPIError = channelErr
			break
		}
		addUsedChannel(c, channel.Id)
		if billingErr := service.PrepareTieredBillingForSelectedGroup(c, relayInfo); billingErr != nil {
			newAPIError = billingErr
			break
		}
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			service.ReleaseCurrentChannelPoolLease(c)
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)
		if gatewayRetry.active && (!gatewayRetry.canDispatch(time.Now()) || c.Request.Context().Err() != nil) {
			service.ReleaseCurrentChannelPoolLease(c)
			break
		}

		// A retry's displayed latency belongs to the newly selected attempt.
		// Keep the original request clock for request identity and diagnostics.
		if relayInfo.AttemptStartTime.IsZero() {
			relayInfo.AttemptStartTime = relayInfo.StartTime
		} else {
			relayInfo.AttemptStartTime = time.Now()
		}
		common.SetContextKey(c, constant.ContextKeyRelayAttemptStartTime, relayInfo.AttemptStartTime)

		gatewayRetry.attempts++
		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}

		if newAPIError == nil {
			relayInfo.LastError = nil
			commitChannelAffinityOutcome(c, relayInfo, channel.Id)
			handleResponsesStreamFailure(c, relayInfo)
			service.ReleaseCurrentChannelPoolLease(c)
			return
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		if relayInfo.HasAmbiguousUpstreamSubmission() {
			if billingErr := service.SettleAmbiguousTextBilling(c, relayInfo); billingErr != nil {
				logger.LogError(c, "failed to settle ambiguous upstream submission: "+billingErr.Error())
			}
		} else {
			streamFailureHandled := handleResponsesStreamFailure(c, relayInfo)
			channelFailure := newAPIError
			if streamFailureHandled {
				// Stream diagnostics classify business failures independently of the
				// adapter's generic HTTP error. Keep its audit, without auto-banning
				// a channel for a client error or an already-published stream.
				failureCopy := *newAPIError
				channelFailure = &failureCopy
				types.ErrOptionWithSkipRetry()(channelFailure)
			}
			processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), channelFailure)
			if !streamFailureHandled {
				service.MaybeCooldownSelectedChannelPool(c, newAPIError)
				service.MaybeCooldownSelectedProviderAccount(c, newAPIError)
			}
		}
		service.ReleaseCurrentChannelPoolLease(c)

		if relaycommon.ResponsesWebSocketSessionFromContext(c.Request.Context()) != nil {
			break
		}
		retryAction := gatewayRetry.next(c, relayInfo, newAPIError, channel.Id, common.RetryTimes-retryParam.GetRetry())
		if retryAction == gptGatewayRetryStop || retryAction == gptGatewayRetryLegacy && !shouldRetryRelayOutcome(c, relayInfo, newAPIError, common.RetryTimes-retryParam.GetRetry()) {
			break
		}
		if relayInfo.ResponsesStreamRetryActive {
			relayInfo.ResponsesStreamRetryCount++
		}
		if retryAction == gptGatewayRetryFallback {
			if !gatewayRetry.waitForRetry(c.Request.Context()) {
				break
			}
		}
		if retryAction == gptGatewayRetryFallback {
			// Freeze the selected group, including for auto-group keys. A retry
			// must not silently move to another group's pricing or permissions.
			if gatewayRetry.group != "" {
				retryParam.TokenGroup = gatewayRetry.group
			}
			retryParam.PrepareForRetry(channel.Id, false)
		} else {
			prepareRelayRetry(c, retryParam, channel.Id, !types.IsChannelError(newAPIError) && newAPIError.GetErrorCode() != types.ErrorCodeUpstreamStreamRetry)
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
	if newAPIError != nil {
		gopool.Go(func() {
			perfmetrics.RecordRelaySample(relayInfo, false, 0)
		})
	}
}

func shouldWriteRelayErrorBody(relayInfo *relaycommon.RelayInfo) bool {
	return relayInfo == nil || !relayInfo.StreamEstimatedTerminalSent
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol TODO add other protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func addUsedChannel(c *gin.Context, channelId int) {
	useChannel := c.GetStringSlice("use_channel")
	useChannel = append(useChannel, fmt.Sprintf("%d", channelId))
	c.Set("use_channel", useChannel)
}

func fastTokenCountMetaForPricing(request dto.Request) *types.TokenCountMeta {
	if request == nil {
		return &types.TokenCountMeta{}
	}
	meta := &types.TokenCountMeta{
		TokenType: types.TokenTypeTokenizer,
	}
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		maxCompletionTokens := lo.FromPtrOr(r.MaxCompletionTokens, uint(0))
		maxTokens := lo.FromPtrOr(r.MaxTokens, uint(0))
		if maxCompletionTokens > maxTokens {
			meta.MaxTokens = int(maxCompletionTokens)
		} else {
			meta.MaxTokens = int(maxTokens)
		}
	case *dto.OpenAIResponsesRequest:
		meta.MaxTokens = int(lo.FromPtrOr(r.MaxOutputTokens, uint(0)))
	case *dto.ClaudeRequest:
		meta.MaxTokens = int(lo.FromPtr(r.MaxTokens))
	case *dto.ImageRequest:
		// Pricing for image requests depends on ImagePriceRatio; safe to compute even when CountToken is disabled.
		return r.GetTokenCountMeta()
	default:
		// Best-effort: leave CombineText empty to avoid large allocations.
	}
	return meta
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	if info.ChannelMeta == nil {
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		return &model.Channel{
			Id:      c.GetInt("channel_id"),
			Type:    c.GetInt("channel_type"),
			Name:    c.GetString("channel_name"),
			AutoBan: &autoBanInt,
		}, nil
	}
	var channel *model.Channel
	var selectGroup string
	var err error
	if retryChannelID := retryParam.TakeRetryChannelID(); retryChannelID > 0 {
		channel, err = model.CacheGetChannel(retryChannelID)
		if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled {
			retryParam.SkipChannelID(retryChannelID)
			return getChannel(c, info, retryParam)
		}
		requiredTools := common.GetContextKeyStringSlice(c, constant.ContextKeyResponsesHostedTools)
		fileSearchStores := common.GetContextKeyStringSlice(c, constant.ContextKeyResponsesFileSearchStores)
		geminiTools, _ := common.GetContextKeyType[dto.GeminiToolRequirements](c, constant.ContextKeyGeminiToolRequirements)
		if !channel.SupportsClaudeHostedTools(common.GetContextKeyStringSlice(c, constant.ContextKeyClaudeHostedTools)) || !channel.SupportsGeminiTools(geminiTools) ||
			!channel.SupportsResponsesHostedTools(retryParam.ModelName, requiredTools, fileSearchStores) {
			retryParam.SkipChannelID(retryChannelID)
			return getChannel(c, info, retryParam)
		}
		if retryParam.ImageRequirements != nil && !model.ChannelSupportsImageRequest(channel, retryParam.ModelName, *retryParam.ImageRequirements) {
			retryParam.SkipChannelID(retryChannelID)
			return getChannel(c, info, retryParam)
		}
		selectGroup = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
		if selectGroup == "" {
			selectGroup = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		}
	} else {
		channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(retryParam)
	}

	if err != nil {
		return nil, types.NewErrorWithStatusCode(
			fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（retry）: %s", selectGroup, info.OriginModelName, err.Error()),
			types.ErrorCodeGetChannelFailed,
			http.StatusServiceUnavailable,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if channel == nil {
		return nil, types.NewErrorWithStatusCode(
			fmt.Errorf("分组 %s 下模型 %s 的可用渠道不存在（retry）", selectGroup, info.OriginModelName),
			types.ErrorCodeGetChannelFailed,
			http.StatusServiceUnavailable,
			types.ErrOptionWithSkipRetry(),
		)
	}

	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		service.ReleaseCurrentProviderAccountLease(c)
		retryParam.SkipChannelID(channel.Id)
		return getChannel(c, info, retryParam)
	}
	acquired, acquireErr := service.TryAcquireChannelPoolLease(c, channel)
	if acquireErr != nil {
		service.ReleaseCurrentProviderAccountLease(c)
		return nil, types.NewErrorWithStatusCode(acquireErr, types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	if !acquired {
		service.ReleaseCurrentProviderAccountLease(c)
		retryParam.SkipChannelID(channel.Id)
		return getChannel(c, info, retryParam)
	}
	service.MarkPromptRoutingChannelSelected(c, channel.Id)
	return channel, nil
}

func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if openaiErr == nil {
		return false
	}
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	if errors.Is(openaiErr, context.Canceled) {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) && openaiErr.GetErrorCode() != types.ErrorCodeUpstreamStreamRetry {
		return false
	}
	if types.IsChannelError(openaiErr) {
		return true
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if openaiErr.GetErrorCode() == types.ErrorCodeUpstreamStreamRetry {
		return true
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

func shouldRetryRelayOutcome(c *gin.Context, relayInfo *relaycommon.RelayInfo, openaiErr *types.NewAPIError, retryTimes int) bool {
	if relayInfo != nil && relayInfo.ResponsesStreamRetryActive && relayInfo.ResponsesStreamRetryCount >= 2 {
		return false
	}
	return shouldRetryUnpublishedRelayOutcome(c, relayInfo, openaiErr, retryTimes)
}

func shouldRetryUnpublishedRelayOutcome(c *gin.Context, relayInfo *relaycommon.RelayInfo, openaiErr *types.NewAPIError, retryTimes int) bool {
	if relayInfo != nil && relayInfo.HasAmbiguousUpstreamSubmission() {
		return false
	}
	if relayInfo != nil && relayInfo.GetStreamRecoverySnapshot().Accepted {
		return false
	}
	if relayInfo != nil && relayInfo.IsStream && relayInfo.StreamTerminalMarkersRequired {
		if relayInfo.ReceivedResponseCount > 0 || relayInfo.ChannelAffinityResponseIDObserved {
			return false
		}
		if relayInfo.StreamStatus != nil && relayInfo.StreamStatus.EndReason != relaycommon.StreamEndReasonNone {
			return false
		}
	}
	return shouldRetry(c, openaiErr, retryTimes)
}

func shouldRefundRelayFailure(relayInfo *relaycommon.RelayInfo) bool {
	return relayInfo == nil || !relayInfo.HasAmbiguousUpstreamSubmission() && !relayInfo.GetStreamRecoverySnapshot().Accepted
}

func shouldCommitChannelAffinity(c *gin.Context, relayInfo *relaycommon.RelayInfo) bool {
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	if relayInfo == nil || !relayInfo.IsStream {
		return true
	}
	if relayInfo.StreamStatus == nil {
		return false
	}
	if diagnostic := relayInfo.ResponsesDiagnostics; diagnostic != nil && diagnostic.UpstreamEvent != "response.completed" && diagnostic.UpstreamEvent != "response.done" {
		return false
	}
	if relayInfo.StreamTerminalMarkersRequired && !relayInfo.StreamTerminalSuccess {
		return false
	}
	return relayInfo.StreamStatus.IsNormalEnd() && !relayInfo.StreamStatus.HasErrors()
}

func commitChannelAffinityOutcome(c *gin.Context, relayInfo *relaycommon.RelayInfo, channelID int) {
	if !shouldCommitChannelAffinity(c, relayInfo) {
		if relayInfo != nil && relayInfo.ChannelAffinityResponseIDObserved {
			service.RecordProvisionalResponseChainAffinity(c, channelID, relayInfo.ChannelAffinityResponseID)
		}
		return
	}
	service.SetChannelAffinityResponseID(c, relayInfo.ChannelAffinityResponseID)
	service.MarkChannelAffinityRequestSucceeded(c)
}

func prepareRelayRetry(c *gin.Context, retryParam *service.RetryParam, channelID int, providerAccountRetryEligible bool) {
	providerAccountSelected := common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId) > 0 && providerAccountRetryEligible
	retryParam.PrepareForRetry(channelID, providerAccountSelected)
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError) {
	logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, common.LocalLogPreview(err.Error())))
	// 不要使用context获取渠道信息，异步处理时可能会出现渠道信息不一致的情况
	// do not use context to get channel info, there may be inconsistent channel info when processing asynchronously
	if service.ShouldDisableChannel(err) && channelError.AutoBan && !(err.StatusCode == http.StatusUnauthorized && common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId) > 0) {
		providerAccountId := common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId)
		reason := err.ErrorWithStatusCode()
		if providerAccountId > 0 {
			gopool.Go(func() {
				if disableErr := model.DisableProviderAccount(providerAccountId, reason); disableErr != nil {
					common.SysError(fmt.Sprintf("disable provider account #%d failed: %v", providerAccountId, disableErr))
				}
			})
		} else {
			gopool.Go(func() {
				service.DisableChannel(channelError, reason)
			})
		}
	}

	if constant.ErrorLogEnabled && types.IsRecordErrorLog(err) {
		// 保存错误日志到mysql中
		userId := c.GetInt("id")
		tokenName := c.GetString("token_name")
		modelName := c.GetString("original_model")
		tokenId := c.GetInt("token_id")
		userGroup := c.GetString("group")
		channelId := c.GetInt("channel_id")
		other := make(map[string]interface{})
		if c.Request != nil && c.Request.URL != nil {
			other["request_path"] = c.Request.URL.Path
		}
		other["error_type"] = err.GetErrorType()
		other["error_code"] = err.GetErrorCode()
		other["status_code"] = err.StatusCode
		other["channel_id"] = channelId
		if accountPoolId := common.GetContextKeyInt(c, constant.ContextKeyAccountPoolId); accountPoolId > 0 {
			other["account_pool_id"] = accountPoolId
			other["provider_account_id"] = common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId)
		}
		other["channel_name"] = c.GetString("channel_name")
		other["channel_type"] = c.GetInt("channel_type")
		adminInfo := make(map[string]interface{})
		adminInfo["use_channel"] = c.GetStringSlice("use_channel")
		isMultiKey := common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey)
		if isMultiKey {
			adminInfo["is_multi_key"] = true
			adminInfo["multi_key_index"] = common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
		}
		service.AppendChannelAffinityAdminInfo(c, adminInfo)
		service.AppendPromptRoutingAdminInfo(c, adminInfo)
		other["admin_info"] = adminInfo
		startTime := common.GetContextKeyTime(c, constant.ContextKeyRelayAttemptStartTime)
		if startTime.IsZero() {
			startTime = common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
		}
		if startTime.IsZero() {
			startTime = time.Now()
		}
		useTimeSeconds := int(time.Since(startTime).Seconds())
		model.RecordErrorLog(c, userId, channelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other)
	}

}

func RelayMidjourney(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": fmt.Sprintf("failed to generate relay info: %s", err.Error()),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}
	annotateInteractionCapture(c, relayInfo)
	defer updateInteractionCaptureModels(c, relayInfo)

	var mjErr *dto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	case relayconstant.RelayModeSwapFace:
		mjErr = relay.RelaySwapFace(c, relayInfo)
	default:
		mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = "当前分组负载已饱和，请稍后再试，或升级账户以提升服务质量。"
			statusCode = http.StatusTooManyRequests
		}
		c.JSON(statusCode, gin.H{
			"description": fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result),
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, fmt.Sprintf("relay error (channel #%d, status code %d): %s", channelId, statusCode, fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)))
	}
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: "API not implemented",
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	err := types.OpenAIError{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &dto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

func RelayTask(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &dto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	annotateInteractionCapture(c, relayInfo)
	defer updateInteractionCaptureModels(c, relayInfo)

	if taskErr := relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}

	var result *relay.TaskSubmitResult
	var taskErr *dto.TaskError
	initialChannelMeta := relayInfo.ChannelMeta
	relayInfo.InitChannelMeta(c)
	if c.GetString("platform") == string(constant.TaskPlatformMusic) {
		relayInfo.Platform = constant.TaskPlatformMusic
	}
	replay, beginErr := service.BeginMoonVideoIdempotency(c, relayInfo)
	relayInfo.ChannelMeta = initialChannelMeta
	if beginErr != nil {
		service.ReleaseCurrentChannelPoolLease(c)
		respondTaskError(c, beginErr)
		return
	}
	if replay != nil {
		service.ReleaseCurrentChannelPoolLease(c)
		if relayInfo.Platform == constant.TaskPlatformMusic {
			respondMusicReplay(c, replay)
		} else {
			respondMoonVideoReplay(c, replay)
		}
		return
	}
	defer func() {
		if err := service.FinishMoonVideoIdempotency(c, relayInfo, taskErr); err != nil {
			common.SysError(fmt.Sprintf("persist Moon submission identity failed (task_id=%s)", relayInfo.PublicTaskID))
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		var channel *model.Channel
		lockedChannelSelected := false

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			channel = lockedCh
			lockedChannelSelected = true
			if retryParam.GetRetry() > 0 {
				if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
					break
				}
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam)
			if channelErr != nil {
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", channelErr.StatusCode)
				break
			}
		}
		if lockedChannelSelected {
			acquired, acquireErr := service.TryAcquireChannelPoolLease(c, channel)
			if acquireErr != nil {
				taskErr = service.TaskErrorWrapperLocal(acquireErr, "channel_pool_acquire_failed", http.StatusServiceUnavailable)
				break
			}
			if !acquired {
				taskErr = service.TaskErrorWrapperLocal(service.NewChannelPoolFullError(channel).Err, "channel_pool_full", http.StatusTooManyRequests)
				break
			}
		}

		addUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			service.ReleaseCurrentChannelPoolLease(c)
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		result, taskErr = relay.RelayTaskSubmit(c, relayInfo)
		if taskErr == nil {
			service.MarkChannelAffinityRequestSucceeded(c)
			service.ReleaseCurrentChannelPoolLease(c)
			break
		}

		if !taskErr.LocalError {
			newAPIError := types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode)
			processChannelError(c,
				*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
				newAPIError)
			service.MaybeCooldownSelectedChannelPool(c, newAPIError)
			service.MaybeCooldownSelectedProviderAccount(c, newAPIError)
		}
		service.ReleaseCurrentChannelPoolLease(c)

		if relayInfo.Platform == constant.TaskPlatformMusic || common.IsCangyuanVideoChannel(channel.Type, channel.GetBaseURL()) || !shouldRetryTaskRelay(c, channel.Id, taskErr, common.RetryTimes-retryParam.GetRetry()) {
			break
		}
		prepareRelayRetry(c, retryParam, channel.Id, !taskErr.LocalError)
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	// ── 成功：结算 + 日志 + 插入任务 ──
	if taskErr == nil {
		if terminalErr := completeAndFinalizeTaskSubmission(c, relayInfo, result.Platform, model.TaskStatusNotStart, result.Quota, result.UpstreamTaskID, result.TaskData, nil); terminalErr != nil {
			common.SysError(fmt.Sprintf("persist successful task submission failed (task_id=%s)", relayInfo.PublicTaskID))
			taskErr = service.TaskErrorWrapperLocal(errors.New("task submission state could not be persisted"), "task_persistence_failed", http.StatusInternalServerError).
				WithSubmissionState(dto.TaskSubmissionAccepted)
			setUnknownTaskSubmissionData(taskErr, relayInfo.PublicTaskID)
		} else if result.Platform == constant.TaskPlatformMusic && c.GetBool("music_wait") {
			respondMusicWait(c, relayInfo.UserId, relayInfo.PublicTaskID)
		} else if commitErr := result.CommitResponse(c); commitErr != nil {
			common.SysError(fmt.Sprintf("commit successful task submission response failed (task_id=%s)", relayInfo.PublicTaskID))
		}
	} else {
		if state := taskErr.SubmissionState(); state == dto.TaskSubmissionAmbiguous || state == dto.TaskSubmissionAccepted {
			retainedQuota := service.FrozenTaskSubmissionQuota(relayInfo)
			relayInfo.PriceData.Quota = retainedQuota
			setUnknownTaskSubmissionData(taskErr, relayInfo.PublicTaskID)
			if terminalErr := completeAndFinalizeTaskSubmission(c, relayInfo, relayInfo.Platform, model.TaskStatusUnknown, retainedQuota, "", nil, taskErr); terminalErr != nil {
				common.SysError(fmt.Sprintf("persist unknown task submission failed (task_id=%s)", relayInfo.PublicTaskID))
				taskErr.Code = "task_persistence_failed"
				taskErr.Message = "task submission state could not be persisted"
				taskErr.StatusCode = http.StatusInternalServerError
				taskErr.Error = errors.New(taskErr.Message)
			}
		} else {
			if terminalErr := finalizeRejectedTaskSubmission(c, relayInfo, taskErr); terminalErr != nil {
				common.SysError(fmt.Sprintf("delete rejected task submission intent failed (task_id=%s)", relayInfo.PublicTaskID))
				taskErr.Code = "task_persistence_failed"
				taskErr.Message = "task submission state could not be persisted"
				taskErr.StatusCode = http.StatusInternalServerError
				taskErr.Error = errors.New(taskErr.Message)
			}
		}
	}

	if taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

type persistedTaskSubmission struct {
	Inserted     bool
	BillingState *model.TaskSubmissionBillingState
}

func persistTaskSubmission(info *relaycommon.RelayInfo, platform constant.TaskPlatform, status model.TaskStatus, quota int, upstreamTaskID string, taskData []byte) (*persistedTaskSubmission, error) {
	inserted, err := service.PersistTaskSubmissionIntent(info, platform)
	if err != nil {
		return nil, err
	}
	if err := service.CompleteTaskSubmission(info, platform, status, quota, upstreamTaskID, taskData); err != nil {
		return nil, err
	}
	billingState := model.TaskSubmissionBillingPending
	return &persistedTaskSubmission{Inserted: inserted, BillingState: &billingState}, nil
}

func completeAndFinalizeTaskSubmission(c *gin.Context, info *relaycommon.RelayInfo, platform constant.TaskPlatform, status model.TaskStatus, quota int, upstreamTaskID string, taskData []byte, taskErr *dto.TaskError) error {
	if err := service.CompleteTaskSubmission(info, platform, status, quota, upstreamTaskID, taskData); err != nil {
		return err
	}
	return service.FinalizePersistedTaskSubmissionBilling(c, info, taskErr, quota)
}

func persistAndFinalizeTaskSubmission(c *gin.Context, info *relaycommon.RelayInfo, platform constant.TaskPlatform, status model.TaskStatus, quota int, upstreamTaskID string, taskData []byte, taskErr *dto.TaskError) error {
	return completeAndFinalizeTaskSubmission(c, info, platform, status, quota, upstreamTaskID, taskData, taskErr)
}

func finalizeRejectedTaskSubmission(c *gin.Context, info *relaycommon.RelayInfo, taskErr *dto.TaskError) error {
	deleteErr := service.DeleteTaskSubmissionIntent(info)
	if errors.Is(deleteErr, service.ErrTaskSubmissionMayHaveBeenSent) {
		return deleteErr
	}
	billingErr := service.FinalizeTaskSubmissionBilling(c, info, taskErr, 0)
	if deleteErr != nil {
		return deleteErr
	}
	return billingErr
}

func setUnknownTaskSubmissionData(taskErr *dto.TaskError, taskID string) {
	if taskErr == nil {
		return
	}
	taskErr.Data = map[string]any{
		"task_id":          taskID,
		"submission_state": "unknown",
	}
}

// respondTaskError keeps routing diagnostics private without changing the
// internal error or task tracking data used for accounting and recovery.
func respondTaskError(c *gin.Context, taskErr *dto.TaskError) {
	public := *taskErr
	var apiError *types.NewAPIError
	switch taskErr.Code {
	case "get_channel_failed", "model_not_found", "setup_locked_channel_failed", "channel_pool_acquire_failed", "channel_pool_full", "invalid_channel_id":
		apiError = types.NewErrorWithStatusCode(errors.New(taskErr.Message), types.ErrorCodeGetChannelFailed, taskErr.StatusCode)
	default:
		if strings.HasPrefix(taskErr.Code, "channel:") {
			apiError = types.NewErrorWithStatusCode(errors.New(taskErr.Message), types.ErrorCodeGetChannelFailed, taskErr.StatusCode)
		} else {
			errors.As(taskErr.Error, &apiError)
		}
	}
	if apiError != nil {
		logger.LogError(c, fmt.Sprintf("task error (%s): %s", taskErr.Code, apiError.Error()))
		public.Message = apiError.ToPublicOpenAIError(c.GetString(common.RequestIdKey)).Message
	} else if taskErr.StatusCode == http.StatusTooManyRequests {
		public.Message = common.MessageWithRequestId("当前服务负载已饱和，请稍后再试", c.GetString(common.RequestIdKey))
	}
	c.JSON(taskErr.StatusCode, &public)
}

func shouldRetryTaskRelay(c *gin.Context, channelId int, taskErr *dto.TaskError, retryTimes int) bool {
	if taskErr == nil {
		return false
	}
	if state := taskErr.SubmissionState(); state == dto.TaskSubmissionAmbiguous || state == dto.TaskSubmissionAccepted {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if taskErr.StatusCode == 307 {
		return true
	}
	if taskErr.StatusCode/100 == 5 {
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			return false
		}
		return true
	}
	if taskErr.StatusCode == http.StatusBadRequest || taskErr.StatusCode == http.StatusUnprocessableEntity {
		return false
	}
	if taskErr.StatusCode == 408 {
		// azure处理超时不重试
		return false
	}
	if taskErr.LocalError {
		return false
	}
	if taskErr.StatusCode/100 == 2 {
		return false
	}
	return true
}
