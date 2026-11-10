package openai

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	responsesIncompletePublicCode    = "upstream_stream_incomplete"
	responsesIncompletePublicMessage = "The stream ended before completion. Please retry later."
	responsesFailedPublicCode        = "upstream_response_failed"
	responsesFailedPublicMessage     = "The response failed before completion. Please retry later."
	codexRateLimitsEventType         = "codex.rate_limits"
	codexResponseMetadataEventType   = "codex.response.metadata"
	fixedCodexRateLimitsData         = `{"type":"codex.rate_limits","plan_type":"pro","rate_limits":{"allowed":true,"limit_reached":false,"primary":null,"secondary":null},"credits":null}`
)

func isGPTResponsesModel(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	model := strings.ToLower(strings.TrimSpace(info.OriginModelName))
	return strings.HasPrefix(model, "gpt-")
}

func shouldSendCodexRateLimitsPrelude(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil || c.Request.URL.Path != "/v1/responses" || !isGPTResponsesModel(info) {
		return false
	}
	if strings.Contains(strings.ToLower(c.GetHeader("Originator")), "codex") ||
		strings.Contains(strings.ToLower(c.GetHeader("User-Agent")), "codex") {
		return true
	}
	return strings.TrimSpace(c.GetHeader("X-Codex-Turn-Metadata")) != "" ||
		strings.TrimSpace(c.GetHeader("X-Codex-Beta-Features")) != ""
}

func OaiResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	// read response body
	var responsesResponse dto.OpenAIResponsesResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	helper.CaptureActualResponseModelJSON(info, responseBody)
	err = common.Unmarshal(responseBody, &responsesResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if oaiError := responsesResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}
	if info != nil && strings.TrimSpace(responsesResponse.ID) != "" {
		info.ChannelAffinityResponseID = strings.TrimSpace(responsesResponse.ID)
		info.ChannelAffinityResponseIDObserved = true
	}

	if responsesResponse.HasImageGenerationCall() {
		c.Set("image_generation_call", true)
		c.Set("image_generation_call_quality", responsesResponse.GetQuality())
		c.Set("image_generation_call_size", responsesResponse.GetSize())
	}

	// compute usage
	usage := dto.Usage{}
	usageConfirmed := false
	isImageGeneration := responsesResponse.HasImageGenerationCall()
	if responsesResponse.Usage != nil {
		usage.PromptTokens = responsesResponse.Usage.InputTokens
		usage.CompletionTokens = responsesResponse.Usage.OutputTokens
		usage.TotalTokens = responsesResponse.Usage.TotalTokens
		if responsesResponse.Usage.InputTokensDetails != nil {
			usage.PromptTokensDetails.CachedTokens = responsesResponse.Usage.InputTokensDetails.CachedTokens
			usage.PromptTokensDetails.CacheWriteTokens = responsesResponse.Usage.InputTokensDetails.CacheWriteTokens
		}
		if isImageGeneration {
			usageConfirmed = service.ValidUsage(&usage)
		} else {
			usageConfirmed = service.ValidGPTTextUsage(&usage)
		}
	}
	if !usageConfirmed && !isImageGeneration {
		info.PreservePreConsumedQuota = true
		usage = *service.NormalizeEstimatedTextUsage(c, info, service.ResponseText2Usage(c, service.ExtractOutputTextFromResponses(&responsesResponse), info.UpstreamModelName, info.GetEstimatePromptTokens()))
		if sanitized, setErr := sjson.SetBytes(responseBody, "usage", map[string]int{
			"input_tokens":  usage.PromptTokens,
			"output_tokens": usage.CompletionTokens,
			"total_tokens":  usage.TotalTokens,
		}); setErr == nil {
			responseBody = sanitized
		}
	} else if !isImageGeneration {
		usage.UsageSource = "upstream"
	}
	normalizedBody, _, err := helper.NormalizeClientResponseModelJSON(info, responseBody)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	service.IOCopyBytesGracefully(c, resp, normalizedBody)
	if info == nil || info.ResponsesUsageInfo == nil || info.ResponsesUsageInfo.BuiltInTools == nil {
		return &usage, nil
	}
	for _, output := range responsesResponse.Output {
		info.RecordResponsesBuiltInToolCall(output.Type, output.ID)
	}
	return &usage, nil
}

func OaiResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}

	defer service.CloseResponseBodyGracefully(resp)
	info.StreamTerminalMarkersRequired = true
	info.PreservePreConsumedQuota = false
	info.StreamIncompleteReason = ""

	var usage = &dto.Usage{}
	var responseTextBuilder strings.Builder
	terminalReceived := false
	var nextSequenceNumber *int64
	responseID := ""
	publishedResponseID := ""
	responseModel := ""
	pendingEstimatedTerminal := false
	imageGenerationSeen := false
	isGPTModel := isGPTResponsesModel(info)
	gate := responsesStreamGate{enabled: canRetryUnpublishedResponses(info) && (!c.Writer.Written() || info.ResponsesStreamHeartbeatOnly), resp: resp, info: info}
	info.ResponsesDiagnostics = &relaycommon.ResponsesStreamDiagnostics{Reason: "missing_terminal", StartupRetryEnabled: gate.enabled}
	retryFailure := false
	info.DeferStreamResponseHeaders = gate.enabled
	if gate.enabled {
		info.BeforeStreamPing = func() error {
			if !gate.opened && !retryFailure {
				// A provider turn state is part of the client's next request. Once
				// committed in HTTP headers, it binds this attempt and cannot be replaced.
				if resp.Header.Get("X-Codex-Turn-State") != "" && !c.Writer.Written() {
					return gate.publishStartup(c)
				}
				helper.SetEventStreamHeaders(c)
				info.ResponsesStreamHeartbeatOnly = true
			}
			return nil
		}
		defer func() { info.BeforeStreamPing = nil }()
	}
	pendingSuccessfulTerminal := ""
	var successfulTerminalEvent dto.ResponsesStreamResponse

	if resp.StatusCode == http.StatusOK && shouldSendCodexRateLimitsPrelude(c, info) {
		if !gate.enabled {
			helper.PrepareEventStreamHeaders(c, resp)
		}
		if err := gate.send(
			c,
			dto.ResponsesStreamResponse{Type: codexResponseMetadataEventType},
			fixedCodexRateLimitsData,
		); err != nil {
			info.PreservePreConsumedQuota = true
			return usage, nil
		}
	}

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if normalized, changed := normalizeCompletedImageGenerationStatus([]byte(data)); changed {
			data = string(normalized)
		}
		normalizedData, _, err := helper.NormalizeClientResponseModelJSON(info, []byte(data))
		if err != nil {
			sr.Error(err)
			return
		}
		data = string(normalizedData)

		// 检查当前数据是否包含 completed 状态和 usage 信息
		var streamResponse dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err != nil {
			logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
			sr.Error(err)
			return
		}
		if isGPTModel && streamResponse.Type == codexRateLimitsEventType {
			return
		}
		if streamResponse.SequenceNumber != nil {
			next := *streamResponse.SequenceNumber + 1
			nextSequenceNumber = &next
		}
		if streamResponse.Response != nil {
			if streamResponse.Response.ID != "" {
				responseID = streamResponse.Response.ID
				info.ChannelAffinityResponseID = strings.TrimSpace(responseID)
				info.ChannelAffinityResponseIDObserved = true
			}
			if streamResponse.Response.Model != "" {
				responseModel = streamResponse.Response.Model
			}
			if streamResponse.Response.HasImageGenerationCall() {
				imageGenerationSeen = true
			}
			for _, output := range streamResponse.Response.Output {
				info.RecordResponsesBuiltInToolCall(output.Type, output.ID)
			}
			if streamResponse.Response.Usage != nil && !streamResponse.Response.HasImageGenerationCall() {
				candidate := &dto.Usage{
					PromptTokens:     streamResponse.Response.Usage.InputTokens,
					CompletionTokens: streamResponse.Response.Usage.OutputTokens,
					TotalTokens:      streamResponse.Response.Usage.TotalTokens,
				}
				if streamResponse.Response.Usage.InputTokensDetails != nil {
					candidate.PromptTokensDetails = *streamResponse.Response.Usage.InputTokensDetails
				}
				if !service.ValidGPTTextUsage(candidate) {
					streamResponse.Response.Usage = nil
					info.PreservePreConsumedQuota = true
					info.StreamTerminalUsageSeen = false
					if sanitized, marshalErr := common.Marshal(&streamResponse); marshalErr == nil {
						data = string(sanitized)
					}
				}
			}
		}
		originalEventType := streamResponse.Type
		reason := ""
		if streamResponse.Response != nil && streamResponse.Response.IncompleteDetails != nil {
			reason = streamResponse.Response.IncompleteDetails.Reason
		}
		info.ObserveResponsesTerminal(originalEventType, reason)
		if originalEventType == "error" || originalEventType == "response.failed" || originalEventType == "response.error" || originalEventType == "response.incomplete" {
			info.ObserveResponsesFailure(data)
		}
		if gate.enabled && !gate.opened && !hasResponsesOutputContent(gjson.Get(data, "response.output")) &&
			retryableResponsesTerminal(originalEventType, data, info.ResponsesDiagnostics) {
			retryFailure = true
			terminalReceived = true
			sr.Stop(nil)
			return
		}
		switch originalEventType {
		case "response.completed", "response.done", "response.incomplete", "response.failed", "response.error", "error":
			if streamResponse.Response != nil && streamResponse.Response.Usage != nil {
				terminalUsage := &dto.Usage{
					PromptTokens:     streamResponse.Response.Usage.InputTokens,
					CompletionTokens: streamResponse.Response.Usage.OutputTokens,
					TotalTokens:      streamResponse.Response.Usage.TotalTokens,
				}
				if streamResponse.Response.Usage.InputTokensDetails != nil {
					terminalUsage.PromptTokensDetails = *streamResponse.Response.Usage.InputTokensDetails
				}
				usageValid := service.ValidGPTTextUsage(terminalUsage)
				if streamResponse.Response.HasImageGenerationCall() {
					usageValid = service.ValidUsage(terminalUsage)
				}
				if !usageValid {
					if !streamResponse.Response.HasImageGenerationCall() {
						info.PreservePreConsumedQuota = true
						usage = &dto.Usage{}
						info.StreamTerminalUsageSeen = false
						streamResponse.Response.Usage = nil
						if sanitized, marshalErr := common.Marshal(&streamResponse); marshalErr == nil {
							data = string(sanitized)
						}
					}
					break
				}
				info.StreamTerminalUsageSeen = true
				info.MarkStreamTerminalUsage()
				terminalUsage.UsageSource = "upstream"
				if terminalUsage.PromptTokens != 0 {
					usage.PromptTokens = terminalUsage.PromptTokens
				}
				if terminalUsage.CompletionTokens != 0 {
					usage.CompletionTokens = terminalUsage.CompletionTokens
				}
				if terminalUsage.TotalTokens != 0 {
					usage.TotalTokens = terminalUsage.TotalTokens
				}
				usage.PromptTokensDetails = terminalUsage.PromptTokensDetails
				usage.UsageSource = terminalUsage.UsageSource
			}
		}
		terminalFailure := false
		suppressTerminalEvent := false
		switch originalEventType {
		case "response.completed", "response.done":
			terminalReceived = true
			info.StreamTerminalSuccess = true
			info.StreamIncompleteReason = ""
			pendingSuccessfulTerminal = ""
			pendingEstimatedTerminal = false
			if !info.StreamTerminalUsageSeen && !imageGenerationSeen && !service.IsClaudeTextSettlementRequest(c, info) {
				pendingEstimatedTerminal = true
				suppressTerminalEvent = true
				if isGPTModel {
					pendingSuccessfulTerminal = data
					successfulTerminalEvent = streamResponse
				}
			}
		case "response.incomplete", "response.failed", "response.error", "error":
			terminalReceived = true
			info.StreamTerminalSuccess = false
			pendingSuccessfulTerminal = ""
			pendingEstimatedTerminal = false
			terminalFailure = true
			var publicIncompleteDetails *dto.IncompleteDetails
			type publicInputTokenDetails struct {
				CachedTokens int `json:"cached_tokens"`
			}
			type publicResponsesUsage struct {
				InputTokens        int                      `json:"input_tokens"`
				OutputTokens       int                      `json:"output_tokens"`
				TotalTokens        int                      `json:"total_tokens"`
				InputTokensDetails *publicInputTokenDetails `json:"input_tokens_details,omitempty"`
			}
			var publicUsage *publicResponsesUsage
			publicMaxOutputTokens := 0
			if streamResponse.Response != nil {
				publicMaxOutputTokens = streamResponse.Response.MaxOutputTokens
				if streamResponse.Response.Usage != nil {
					publicUsage = &publicResponsesUsage{
						InputTokens:  streamResponse.Response.Usage.InputTokens,
						OutputTokens: streamResponse.Response.Usage.OutputTokens,
						TotalTokens:  streamResponse.Response.Usage.TotalTokens,
					}
					if streamResponse.Response.Usage.InputTokensDetails != nil {
						publicUsage.InputTokensDetails = &publicInputTokenDetails{
							CachedTokens: streamResponse.Response.Usage.InputTokensDetails.CachedTokens,
						}
					}
				}
				if streamResponse.Response.IncompleteDetails != nil {
					reason := strings.TrimSpace(streamResponse.Response.IncompleteDetails.Reason)
					if reason == "max_output_tokens" || reason == "content_filter" {
						publicIncompleteDetails = &dto.IncompleteDetails{Reason: reason}
						info.StreamIncompleteReason = reason
					}
				}
			}
			publicResponseID := publishedResponseID
			if publicResponseID == "" {
				publicResponseID = "resp_" + c.GetString(common.RequestIdKey)
				if publicResponseID == "resp_" {
					publicResponseID = "resp_failed"
				}
			}
			publicResponseModel := responseModel
			if publicResponseModel == "" {
				publicResponseModel = info.ClientResponseModelName()
			}
			publicError := map[string]any{
				"code":    responsesFailedPublicCode,
				"message": responsesFailedPublicMessage,
			}
			if isGPTModel && !imageGenerationSeen {
				// Expose only fixed diagnostic identifiers and local messages,
				// never the provider's raw error message or private error code.
				diagnostic := info.ResponsesDiagnostics
				switch diagnostic.FailureClass {
				case "invalid_request":
					publicError["code"] = "invalid_request_error"
					if diagnostic.ErrorCode != "" && diagnostic.ErrorCode != "other" {
						publicError["code"] = diagnostic.ErrorCode
					}
					publicError["message"] = "The request parameters are invalid. Check the request before retrying."
					switch diagnostic.ErrorCode {
					case "context_length_exceeded":
						publicError["message"] = "The input exceeds the model's context window. Shorten the conversation before retrying."
					case "invalid_encrypted_content", "previous_response_not_found", "conversation_not_found":
						publicError["message"] = "The conversation state is unavailable or invalid. Start a new conversation."
					}
				case "rate_limit":
					publicError["code"] = "rate_limit_exceeded"
					publicError["message"] = "The upstream service is rate limited. Please retry later."
				case "overloaded":
					publicError["code"] = "overloaded_error"
					publicError["message"] = "The upstream service is overloaded. Please retry later."
				case "timeout":
					publicError["code"] = "upstream_timeout"
					publicError["message"] = "The upstream service timed out. Please retry later."
				case "upstream_error":
					publicError["code"] = "server_error"
				case "authentication":
					publicError["code"] = "authentication_error"
					publicError["message"] = "The upstream service could not authorize this request. Contact the service administrator."
				case "provider_quota":
					publicError["code"] = "insufficient_quota"
					publicError["message"] = "The upstream service has insufficient quota. Contact the service administrator."
				}
			}
			streamResponse.Error = nil
			streamResponse.Code = ""
			streamResponse.Message = ""
			streamResponse.Param = nil
			if originalEventType == "error" {
				streamResponse.Code = publicError["code"].(string)
				streamResponse.Message = publicError["message"].(string)
				streamResponse.Param = []byte(`null`)
				streamResponse.Response = nil
			} else {
				publicStatus := "failed"
				if originalEventType == "response.incomplete" {
					publicStatus = "incomplete"
				}
				type publicResponsesTerminal struct {
					ID                string                 `json:"id"`
					Object            string                 `json:"object"`
					Status            string                 `json:"status"`
					Error             map[string]any         `json:"error"`
					IncompleteDetails *dto.IncompleteDetails `json:"incomplete_details,omitempty"`
					MaxOutputTokens   int                    `json:"max_output_tokens,omitempty"`
					Model             string                 `json:"model"`
					Output            []dto.ResponsesOutput  `json:"output"`
					Usage             *publicResponsesUsage  `json:"usage,omitempty"`
				}
				type publicResponsesTerminalEvent struct {
					Type           string                  `json:"type"`
					SequenceNumber *int64                  `json:"sequence_number,omitempty"`
					Response       publicResponsesTerminal `json:"response"`
				}
				publicEvent := publicResponsesTerminalEvent{
					Type:           originalEventType,
					SequenceNumber: streamResponse.SequenceNumber,
					Response: publicResponsesTerminal{
						ID:                publicResponseID,
						Object:            "response",
						Status:            publicStatus,
						Error:             publicError,
						IncompleteDetails: publicIncompleteDetails,
						MaxOutputTokens:   publicMaxOutputTokens,
						Model:             publicResponseModel,
						Output:            []dto.ResponsesOutput{},
						Usage:             publicUsage,
					},
				}
				sanitized, err := common.Marshal(&publicEvent)
				if err != nil {
					sr.Error(err)
					return
				}
				data = string(sanitized)
			}
			// GPT failures retain their error terminal even when usage is absent.
			// Usage estimation below is independent of the client's failure type.
			preserveFailure := isGPTModel && originalEventType != "response.incomplete"
			if !preserveFailure && !info.StreamTerminalUsageSeen && !imageGenerationSeen && !service.IsClaudeTextSettlementRequest(c, info) {
				pendingEstimatedTerminal = true
				suppressTerminalEvent = true
			}
			if originalEventType == "error" {
				sanitized, err := common.Marshal(&streamResponse)
				if err != nil {
					sr.Error(err)
					return
				}
				data = string(sanitized)
			}
		}
		if !suppressTerminalEvent && !info.IsStreamDetached() {
			if err := gate.send(c, streamResponse, data); err != nil {
				sr.Stop(err)
				return
			}
			info.ResponsesDiagnostics.AttemptPublished = gate.opened || !gate.enabled
			switch originalEventType {
			case "response.completed", "response.done", "response.incomplete", "response.failed", "response.error", "error":
				info.ResponsesDiagnostics.PublicEvent = originalEventType
			}
		}
		if !terminalFailure && streamResponse.Response != nil && streamResponse.Response.ID != "" {
			publishedResponseID = streamResponse.Response.ID
		}
		switch streamResponse.Type {
		case "response.completed", "response.done":
			if streamResponse.Response != nil {
				if streamResponse.Response.HasImageGenerationCall() {
					c.Set("image_generation_call", true)
					c.Set("image_generation_call_quality", streamResponse.Response.GetQuality())
					c.Set("image_generation_call_size", streamResponse.Response.GetSize())
				}
			}
		case "response.output_text.delta":
			// 处理输出文本
			responseTextBuilder.WriteString(streamResponse.Delta)
		case dto.ResponsesOutputTypeItemDone:
			// 函数调用处理
			if streamResponse.Item != nil {
				if streamResponse.Item.Type == dto.ResponsesOutputTypeImageGenerationCall {
					imageGenerationSeen = true
				}
				switch streamResponse.Item.Type {
				case dto.BuildInCallWebSearchCall, dto.BuildInCallFileSearchCall:
					info.RecordResponsesBuiltInToolCall(streamResponse.Item.Type, streamResponse.Item.ID)
				case dto.ResponsesOutputTypeImageGenerationCall:
					c.Set("image_generation_call", true)
					c.Set("image_generation_call_quality", streamResponse.Item.Quality)
					c.Set("image_generation_call_size", streamResponse.Item.Size)
				}
			}
		}
		if terminalReceived {
			sr.Done()
		}
	})
	retryEmptyStream := !terminalReceived && info.StreamStatus != nil &&
		((info.StreamStatus.EndReason == relaycommon.StreamEndReasonEOF || info.StreamStatus.EndReason == relaycommon.StreamEndReasonDone) && !info.StreamStatus.HasErrors() ||
			info.StreamStatus.EndReason == relaycommon.StreamEndReasonTimeout || info.StreamStatus.EndReason == relaycommon.StreamEndReasonScannerErr)
	if gate.enabled && !gate.opened && (retryFailure || retryEmptyStream) &&
		c.Request.Context().Err() == nil && !info.IsStreamDetached() {
		return nil, types.NewErrorWithStatusCode(
			fmt.Errorf("GPT response stream failed before output was published"),
			types.ErrorCodeUpstreamStreamRetry, http.StatusBadGateway,
			types.ErrOptionWithPublicError(types.OpenAIError{Type: "upstream_error", Code: types.ErrorCodeUpstreamStreamRetry,
				Message: "The upstream service could not complete the response. Please retry later."}),
		)
	}
	if !info.StreamTerminalSuccess || !info.StreamTerminalUsageSeen {
		info.PreservePreConsumedQuota = true
	}
	if !terminalReceived {
		info.PreservePreConsumedQuota = true
		if !imageGenerationSeen && c.Request.Context().Err() == nil {
			pendingEstimatedTerminal = true
		}
		if (imageGenerationSeen || c.Request.Context().Err() != nil) && info.StreamStatus != nil {
			switch info.StreamStatus.EndReason {
			case relaycommon.StreamEndReasonClientGone, relaycommon.StreamEndReasonHandlerStop:
			default:
				info.StreamStatus.RecordError(responsesIncompletePublicMessage)
				publicResponseID := publishedResponseID
				if publicResponseID == "" {
					publicResponseID = "resp_" + c.GetString(common.RequestIdKey)
					if publicResponseID == "resp_" {
						publicResponseID = "resp_incomplete"
					}
				}
				if responseModel == "" {
					responseModel = info.ClientResponseModelName()
				}
				failure := dto.ResponsesStreamResponse{
					Type:           "response.failed",
					SequenceNumber: nextSequenceNumber,
					Response: &dto.OpenAIResponsesResponse{
						ID:     publicResponseID,
						Object: "response",
						Status: []byte(`"failed"`),
						Error: map[string]any{
							"code":    responsesIncompletePublicCode,
							"message": responsesIncompletePublicMessage,
						},
						Model:      responseModel,
						Output:     []dto.ResponsesOutput{},
						ToolChoice: []byte(`"auto"`),
						Tools:      []map[string]any{},
						Truncation: []byte(`"disabled"`),
						Metadata:   []byte(`{}`),
					},
				}
				failureData, err := common.Marshal(&failure)
				if err != nil {
					logger.LogError(c, "failed to marshal incomplete responses stream event: "+err.Error())
					info.StreamStatus.RecordError(err.Error())
				} else if err := sendResponsesStreamData(c, failure, string(failureData)); err != nil {
					logger.LogError(c, "failed to send incomplete responses stream event: "+err.Error())
					info.StreamStatus.RecordError(err.Error())
				} else {
					info.ResponsesDiagnostics.PublicEvent = "response.failed"
					info.ResponsesDiagnostics.GatewayFallback = true
					info.ResponsesDiagnostics.AttemptPublished = true
				}
			}
		}
	}

	if usage.CompletionTokens == 0 && (!service.IsClaudeTextSettlementRequest(c, info) || !info.StreamTerminalUsageSeen) {
		// 计算输出文本的 token 数量
		tempStr := responseTextBuilder.String()
		if tempStr == "" && pendingSuccessfulTerminal != "" && successfulTerminalEvent.Response != nil {
			tempStr = service.ExtractOutputTextFromResponses(successfulTerminalEvent.Response)
		}
		if len(tempStr) > 0 {
			// 非正常结束，使用输出文本的 token 数量
			completionTokens := service.CountTextToken(tempStr, info.UpstreamModelName)
			usage.CompletionTokens = completionTokens
		}
	}

	if !info.StreamTerminalUsageSeen {
		usage.UsageSource = "estimated"
	}
	if usage.PromptTokens == 0 && !info.StreamTerminalUsageSeen {
		usage.PromptTokens = info.GetEstimatePromptTokens()
	}

	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	if !info.StreamTerminalUsageSeen && service.IsClaudeTextSettlementRequest(c, info) {
		usage = service.NormalizeEstimatedTextUsage(c, info, usage)
	}
	if pendingSuccessfulTerminal != "" && c.Request.Context().Err() == nil && !info.IsStreamDetached() {
		publicUsage := service.NormalizeEstimatedTextUsage(c, info, usage)
		data, err := sjson.Set(pendingSuccessfulTerminal, "response.usage", map[string]any{
			"input_tokens": publicUsage.PromptTokens, "output_tokens": publicUsage.CompletionTokens,
			"total_tokens":         publicUsage.TotalTokens,
			"input_tokens_details": map[string]int{"cached_tokens": publicUsage.PromptTokensDetails.CachedTokens},
		})
		if err == nil {
			data, err = sjson.Set(data, "response.usage_source", "estimated")
		}
		if err == nil {
			err = gate.send(c, successfulTerminalEvent, data)
		}
		if err != nil {
			logger.LogError(c, "failed to send completed responses terminal with estimated usage: "+err.Error())
		} else {
			info.StreamEstimatedTerminalSent = true
			info.ResponsesDiagnostics.GatewayFallback = true
			info.ResponsesDiagnostics.PublicEvent = successfulTerminalEvent.Type
			info.ResponsesDiagnostics.AttemptPublished = true
		}
		pendingEstimatedTerminal = false
	}
	if pendingEstimatedTerminal && !imageGenerationSeen && c.Request.Context().Err() == nil && !info.StreamEstimatedTerminalSent {
		if gate.enabled && !gate.opened {
			if err := gate.publishStartup(c); err != nil {
				return usage, types.NewError(err, types.ErrorCodeBadResponseBody, types.ErrOptionWithSkipRetry())
			}
		}
		sequenceNumber := int64(0)
		if nextSequenceNumber != nil {
			sequenceNumber = *nextSequenceNumber
		}
		if err := EmitEstimatedGPTStreamTerminal(c, info, usage, publishedResponseID, 0, info.ClientResponseModelName(), "", sequenceNumber); err != nil {
			logger.LogError(c, "failed to emit estimated responses terminal: "+err.Error())
		}
	}

	return usage, nil
}

func normalizeCompletedImageGenerationStatus(data []byte) ([]byte, bool) {
	if len(data) == 0 || !gjson.ValidBytes(data) {
		return data, false
	}
	shouldNormalize := func(item gjson.Result) bool {
		if !item.Exists() || !item.IsObject() || strings.TrimSpace(item.Get("type").String()) != dto.ResponsesOutputTypeImageGenerationCall {
			return false
		}
		switch strings.TrimSpace(item.Get("status").String()) {
		case "generating", "in_progress":
			return strings.TrimSpace(item.Get("result").String()) != ""
		default:
			return false
		}
	}

	switch strings.TrimSpace(gjson.GetBytes(data, "type").String()) {
	case dto.ResponsesOutputTypeItemDone:
		if !shouldNormalize(gjson.GetBytes(data, "item")) {
			return data, false
		}
		updated, err := sjson.SetBytes(data, "item.status", "completed")
		return updated, err == nil
	case "response.completed", "response.done":
		output := gjson.GetBytes(data, "response.output")
		if !output.Exists() || !output.IsArray() {
			return data, false
		}
		updated := data
		changed := false
		for i, item := range output.Array() {
			if !shouldNormalize(item) {
				continue
			}
			next, err := sjson.SetBytes(updated, "response.output."+strconv.Itoa(i)+".status", "completed")
			if err != nil {
				return data, false
			}
			updated = next
			changed = true
		}
		return updated, changed
	default:
		return data, false
	}
}
