package relay

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func ResponsesHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)
	socketSession := relaycommon.ResponsesWebSocketSessionFromContext(c.Request.Context())
	if socketSession != nil && (!info.ChannelSetting.AllowsResponsesWebSocket(info.OriginModelName) || info.ApiType != appconstant.APITypeOpenAI) {
		return types.NewErrorWithStatusCode(fmt.Errorf("Responses WebSocket is not enabled for this channel"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if info.RelayMode == relayconstant.RelayModeResponsesCompact {
		switch info.ApiType {
		case appconstant.APITypeOpenAI, appconstant.APITypeCodex:
		default:
			return types.NewErrorWithStatusCode(
				fmt.Errorf("unsupported endpoint %q for api type %d", "/v1/responses/compact", info.ApiType),
				types.ErrorCodeInvalidRequest,
				http.StatusBadRequest,
				types.ErrOptionWithSkipRetry(),
			)
		}
	}

	var responsesReq *dto.OpenAIResponsesRequest
	switch req := info.Request.(type) {
	case *dto.OpenAIResponsesRequest:
		responsesReq = req
	case *dto.OpenAIResponsesCompactionRequest:
		responsesReq = &dto.OpenAIResponsesRequest{
			Model:                req.Model,
			Input:                req.Input,
			Instructions:         req.Instructions,
			PreviousResponseID:   req.PreviousResponseID,
			Tools:                req.Tools,
			ParallelToolCalls:    req.ParallelToolCalls,
			Reasoning:            req.Reasoning,
			ServiceTier:          req.ServiceTier,
			PromptCacheKey:       req.PromptCacheKey,
			PromptCacheOptions:   req.PromptCacheOptions,
			PromptCacheRetention: req.PromptCacheRetention,
			Text:                 req.Text,
		}
	default:
		return types.NewErrorWithStatusCode(
			fmt.Errorf("invalid request type, expected dto.OpenAIResponsesRequest or dto.OpenAIResponsesCompactionRequest, got %T", info.Request),
			types.ErrorCodeInvalidRequest,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}

	request, err := common.DeepCopy(responsesReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to GeneralOpenAIRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	passthrough := model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled
	if err := configureResponsesExtensions(info, socketSession != nil,
		!passthrough && request.Background != nil && *request.Background,
		request.UsesMultiAgent(), request.UsesExperimentalReasoning()); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	var requestBody io.Reader
	continuationRestartAllowed := false
	info.ResponsesStreamRetryDisabled = true
	info.ResponsesProviderStateful = request.PreviousResponseID != "" || len(request.Conversation) > 0 && strings.TrimSpace(string(request.Conversation)) != "null"
	promptCacheKey, injectPromptCacheKeyEnabled := service.GetChannelAffinityPromptCacheKey(c)
	if passthrough {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
		}
		rewritePassthroughBody := injectPromptCacheKeyEnabled || info.ShouldIgnoreClientMaxOutputTokens()
		if !rewritePassthroughBody {
			// Memory-backed passthrough bodies can be inspected without copying a
			// potentially large disk-backed request into the heap.
			if !storage.IsDisk() {
				jsonData, err := storage.Bytes()
				if err != nil {
					return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
				}
				info.ResponsesStreamRetryDisabled = !replayableGPTTextBody(jsonData)
				info.ResponsesProviderStateful = responsesProviderStateful(jsonData)
			} else if info.CodexRemoteCompaction {
				reader, err := storage.NewReader()
				if err != nil {
					return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
				}
				info.ResponsesStreamRetryDisabled = !replayableGPTTextReader(reader, info)
				_ = reader.Close()
			}
			requestBody = common.NewReplayableBodyReader(storage)
		} else {
			jsonData, err := storage.Bytes()
			if err != nil {
				return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
			}
			jsonData, err = relaycommon.RemoveClientMaxOutputTokens(jsonData, info)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
			if injectPromptCacheKeyEnabled {
				jsonData, err = injectPromptCacheKey(jsonData, promptCacheKey)
				if err != nil {
					return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
				}
			}
			info.ResponsesStreamRetryDisabled = !replayableGPTTextBody(jsonData)
			info.ResponsesProviderStateful = responsesProviderStateful(jsonData)
			body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
			defer closer.Close()
			requestBody = body
		}
	} else {
		convertedRequest, err := adaptor.ConvertOpenAIResponsesRequest(c, info, *request)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)
		jsonData, err := common.Marshal(convertedRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for OpenAI Responses API
		jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		if injectPromptCacheKeyEnabled {
			jsonData, err = injectPromptCacheKey(jsonData, promptCacheKey)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
		}

		// apply param override
		if len(info.ParamOverride) > 0 {
			jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
			if err != nil {
				return newAPIErrorFromParamOverride(err)
			}
			if common.GetContextKeyBool(c, appconstant.ContextKeyResponsesHostedToolRouting) {
				required, stores, err := relaycommon.ResponsesHostedToolRequirements(jsonData)
				if err != nil {
					return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
				}
				originalTools := common.GetContextKeyStringSlice(c, appconstant.ContextKeyResponsesHostedTools)
				if len(required) != len(originalTools) ||
					slices.ContainsFunc(originalTools, func(tool string) bool { return !slices.Contains(required, tool) }) ||
					(len(required) > 0 && (info.ChannelType != appconstant.ChannelTypeOpenAI ||
						!info.ChannelOtherSettings.SupportsResponsesHostedTools(info.OriginModelName, required, stores))) {
					return types.NewErrorWithStatusCode(fmt.Errorf("channel parameter overrides changed the requested Responses tools or require an unavailable vector store"),
						types.ErrorCodeResponsesToolsUnavailable, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
				}
			}
		}

		logger.LogDebug(c, "request bytes: %d", len(jsonData))
		if err := configureResponsesExtensions(info, socketSession != nil,
			gjson.GetBytes(jsonData, "background").Type == gjson.True,
			gjson.GetBytes(jsonData, "multi_agent.enabled").Type == gjson.True,
			gjson.GetBytes(jsonData, "reasoning.experimental").IsObject()); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		continuationRestartAllowed = request.PreviousResponseID != "" &&
			gjson.GetBytes(jsonData, "previous_response_id").String() == responsesReq.PreviousResponseID &&
			restartableResponsesContinuationBody(jsonData)
		info.ResponsesStreamRetryDisabled = !replayableGPTTextBody(jsonData)
		info.ResponsesProviderStateful = responsesProviderStateful(jsonData)
		body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		defer closer.Close()
		jsonData = nil
		requestBody = body
	}

	if socketSession != nil {
		// A response.create accepted by a persistent upstream must never be
		// retried against another connection or account.
		info.ResponsesStreamRetryDisabled = true
	}
	var httpResp *http.Response
	if appconstant.StreamUsageDrainEnabled && info.IsStream {
		info.EnableStreamRecovery()
	}
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")

	if resp != nil {
		httpResp = resp.(*http.Response)

		if httpResp.StatusCode != http.StatusOK {
			defer info.FinishStreamRecovery()
			newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			if continuationRestartAllowed && restartUnavailableResponsesContinuation(c, info, newAPIError) {
				return ResponsesHelper(c, info)
			}
			// reset status code 重置状态码
			service.ResetStatusCode(newAPIError, statusCodeMappingStr)
			return newAPIError
		}
		info.MarkStreamAccepted()
		defer info.FinishStreamRecovery()
	}

	if socketSession != nil && relaycommon.ResponsesWebSocketWarmup(c.Request) && httpResp != nil {
		warmupData, readErr := io.ReadAll(io.LimitReader(httpResp.Body, relaycommon.ResponsesWebSocketMaxMessageBytes+1))
		_ = httpResp.Body.Close()
		if readErr != nil || len(warmupData) > relaycommon.ResponsesWebSocketMaxMessageBytes {
			return types.NewErrorWithStatusCode(fmt.Errorf("Responses WebSocket warmup did not complete"), types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
		}
		confirmedEmpty := false
		for _, line := range strings.Split(string(warmupData), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			frame := strings.TrimPrefix(line, "data: ")
			if event := gjson.Get(frame, "type").String(); event != "response.completed" && event != "response.done" {
				continue
			}
			response := gjson.Get(frame, "response")
			confirmedEmpty = response.Get("usage.input_tokens").Int() == 0 && response.Get("usage.output_tokens").Int() == 0 && response.Get("usage.total_tokens").Int() == 0 && len(response.Get("output").Array()) == 0
		}
		if confirmedEmpty {
			if info.Billing != nil {
				info.Billing.Refund(c)
			}
			for _, line := range strings.Split(string(warmupData), "\n") {
				if strings.HasPrefix(line, "data: ") {
					if err := helper.StringData(c, strings.TrimPrefix(line, "data: ")); err != nil {
						return types.NewError(err, types.ErrorCodeBadResponseBody, types.ErrOptionWithSkipRetry())
					}
				}
			}
			return nil
		}
		// Unexpected positive usage still goes through normal settlement.
		httpResp.Body = io.NopCloser(strings.NewReader(string(warmupData)))
	}
	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if newAPIError != nil {
		if newAPIError.GetErrorCode() == types.ErrorCodeUpstreamStreamRetry {
			info.DiscardUnpublishedResponsesAttempt()
			c.Set(common.UpstreamRequestIdKey, "")
			return newAPIError
		}
		newAPIError.SetPublicUpstreamError()
		// reset status code 重置状态码
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return settleAcceptedStreamError(c, info, usage, newAPIError)
	}

	usageDto := usage.(*dto.Usage)
	if info.RelayMode == relayconstant.RelayModeResponsesCompact {
		originModelName := info.OriginModelName
		originPriceData := info.PriceData

		_, err := helper.ModelPriceHelper(c, info, info.GetEstimatePromptTokens(), &types.TokenCountMeta{})
		if err != nil {
			info.OriginModelName = originModelName
			info.PriceData = originPriceData
			return types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithSkipRetry(), types.ErrOptionWithStatusCode(http.StatusBadRequest))
		}
		service.PostTextConsumeQuota(c, info, usageDto, nil)

		info.OriginModelName = originModelName
		info.PriceData = originPriceData
		return nil
	}

	if strings.HasPrefix(info.OriginModelName, "gpt-4o-audio") {
		service.PostAudioConsumeQuota(c, info, usageDto, "")
	} else {
		service.PostTextConsumeQuota(c, info, usageDto, nil)
	}
	return nil
}

func configureResponsesExtensions(info *relaycommon.RelayInfo, websocket, background, multiAgent, experimentalReasoning bool) error {
	if background {
		return fmt.Errorf("background Responses require a response status and cancellation endpoint")
	}
	if (multiAgent || experimentalReasoning) &&
		(info.RelayMode != relayconstant.RelayModeResponses || info.ApiType != appconstant.APITypeOpenAI) {
		return fmt.Errorf("multi_agent and experimental reasoning require a native OpenAI Responses channel")
	}
	if multiAgent && websocket {
		return fmt.Errorf("multi_agent requires HTTP Responses on this gateway")
	}
	info.ResponsesMultiAgent = multiAgent
	return nil
}

// replayableGPTTextReader checks disk-backed passthrough bodies without retaining
// another copy of the input or instructions. The capability header never
// overrides the final body's stateful or side-effecting replay restrictions.
func replayableGPTTextReader(reader io.Reader, info *relaycommon.RelayInfo) bool {
	var envelope struct {
		Model              json.RawMessage `json:"model,omitempty"`
		PreviousResponseID json.RawMessage `json:"previous_response_id,omitempty"`
		Background         json.RawMessage `json:"background,omitempty"`
		Conversation       json.RawMessage `json:"conversation,omitempty"`
		MultiAgent         json.RawMessage `json:"multi_agent,omitempty"`
		Reasoning          json.RawMessage `json:"reasoning,omitempty"`
		Audio              json.RawMessage `json:"audio,omitempty"`
		WebSearchOptions   json.RawMessage `json:"web_search_options,omitempty"`
		Modalities         json.RawMessage `json:"modalities,omitempty"`
		Tools              json.RawMessage `json:"tools,omitempty"`
	}
	if err := common.DecodeJson(reader, &envelope); err != nil {
		return false
	}
	data, err := common.Marshal(envelope)
	if err != nil {
		return false
	}
	info.ResponsesProviderStateful = responsesProviderStateful(data)
	return replayableGPTTextBody(data)
}

func responsesProviderStateful(data []byte) bool {
	conversation := gjson.GetBytes(data, "conversation")
	return gjson.GetBytes(data, "previous_response_id").String() != "" || conversation.Exists() && conversation.Type != gjson.Null
}

// replayableGPTTextBody checks the final body, including passthrough and channel
// overrides, before enabling extra retries for text-only GPT requests.
func replayableGPTTextBody(data []byte) bool {
	if gjson.GetBytes(data, "previous_response_id").String() != "" {
		return false
	}
	return replayableGPTTextOptions(data)
}

// replayableGPTTextOptions checks provider-side state and side effects. A
// missing-parent recovery separately verifies the rejected reference and input.
func replayableGPTTextOptions(data []byte) bool {
	if !gjson.ValidBytes(data) {
		return false
	}
	background := gjson.GetBytes(data, "background")
	if background.Exists() && background.Type != gjson.Null && background.Type != gjson.False {
		return false
	}
	if gjson.GetBytes(data, "multi_agent.enabled").Type == gjson.True ||
		gjson.GetBytes(data, "reasoning.experimental").IsObject() {
		return false
	}
	model := strings.ToLower(gjson.GetBytes(data, "model").String())
	if strings.Contains(model, "audio") || strings.Contains(model, "image") {
		return false
	}
	for _, field := range []string{"audio", "web_search_options"} {
		value := gjson.GetBytes(data, field)
		if value.Exists() && value.Type != gjson.Null {
			return false
		}
	}
	modalities := gjson.GetBytes(data, "modalities")
	if modalities.Exists() && modalities.Type != gjson.Null && !modalities.IsArray() {
		return false
	}
	for _, modality := range modalities.Array() {
		if modality.String() != "text" {
			return false
		}
	}
	conversation := gjson.GetBytes(data, "conversation")
	if conversation.Exists() && conversation.Type != gjson.Null {
		return false
	}
	tools := gjson.GetBytes(data, "tools")
	if tools.Exists() && tools.Type != gjson.Null && !tools.IsArray() {
		return false
	}
	for _, tool := range tools.Array() {
		if tool.Get("type").String() != "function" && tool.Get("type").String() != "custom" {
			return false
		}
	}
	for _, item := range gjson.GetBytes(data, "input").Array() {
		switch item.Get("type").Str {
		case "input_audio", "input_video_reference", "video_metadata_call_output", "video_read_call_output", "program_output":
			return false
		}
		for _, part := range item.Get("content").Array() {
			switch part.Get("type").Str {
			case "input_audio", "input_video_reference":
				return false
			}
		}
	}
	return true
}
