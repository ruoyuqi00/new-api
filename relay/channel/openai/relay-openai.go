package openai

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/openrouter"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func sendStreamData(c *gin.Context, info *relaycommon.RelayInfo, data string, forceFormat bool, thinkToContent bool) error {
	if data == "" {
		return nil
	}
	normalizedData, _, err := helper.NormalizeClientResponseModelJSON(info, []byte(data))
	if err != nil {
		return err
	}
	data = string(normalizedData)

	if !forceFormat && !thinkToContent {
		return helper.StringData(c, data)
	}

	var lastStreamResponse dto.ChatCompletionsStreamResponse
	if err := common.UnmarshalJsonStr(data, &lastStreamResponse); err != nil {
		return err
	}

	if !thinkToContent {
		return helper.ObjectData(c, lastStreamResponse)
	}

	hasThinkingContent := false
	hasContent := false
	var thinkingContent strings.Builder
	for _, choice := range lastStreamResponse.Choices {
		if len(choice.Delta.GetReasoningContent()) > 0 {
			hasThinkingContent = true
			thinkingContent.WriteString(choice.Delta.GetReasoningContent())
		}
		if len(choice.Delta.GetContentString()) > 0 {
			hasContent = true
		}
	}

	// Handle think to content conversion
	if info.ThinkingContentInfo.IsFirstThinkingContent {
		if hasThinkingContent {
			response := lastStreamResponse.Copy()
			for i := range response.Choices {
				// send `think` tag with thinking content
				response.Choices[i].Delta.SetContentString("<think>\n" + thinkingContent.String())
				response.Choices[i].Delta.ReasoningContent = nil
				response.Choices[i].Delta.Reasoning = nil
			}
			info.ThinkingContentInfo.IsFirstThinkingContent = false
			info.ThinkingContentInfo.HasSentThinkingContent = true
			return helper.ObjectData(c, response)
		}
	}

	if lastStreamResponse.Choices == nil || len(lastStreamResponse.Choices) == 0 {
		return helper.ObjectData(c, lastStreamResponse)
	}

	// Process each choice
	for i, choice := range lastStreamResponse.Choices {
		// Handle transition from thinking to content
		// only send `</think>` tag when previous thinking content has been sent
		if hasContent && !info.ThinkingContentInfo.SendLastThinkingContent && info.ThinkingContentInfo.HasSentThinkingContent {
			response := lastStreamResponse.Copy()
			for j := range response.Choices {
				response.Choices[j].Delta.SetContentString("\n</think>\n")
				response.Choices[j].Delta.ReasoningContent = nil
				response.Choices[j].Delta.Reasoning = nil
			}
			info.ThinkingContentInfo.SendLastThinkingContent = true
			helper.ObjectData(c, response)
		}

		// Convert reasoning content to regular content if any
		if len(choice.Delta.GetReasoningContent()) > 0 {
			lastStreamResponse.Choices[i].Delta.SetContentString(choice.Delta.GetReasoningContent())
			lastStreamResponse.Choices[i].Delta.ReasoningContent = nil
			lastStreamResponse.Choices[i].Delta.Reasoning = nil
		} else if !hasThinkingContent && !hasContent {
			// flush thinking content
			lastStreamResponse.Choices[i].Delta.ReasoningContent = nil
			lastStreamResponse.Choices[i].Delta.Reasoning = nil
		}
	}

	return helper.ObjectData(c, lastStreamResponse)
}

func oaiStreamChunkHasSignal(resp *dto.ChatCompletionsStreamResponse) bool {
	if resp == nil {
		return false
	}
	if service.ValidUsage(resp.Usage) {
		return true
	}
	for _, choice := range resp.Choices {
		if choice.Delta.GetContentString() != "" || choice.Delta.GetReasoningContent() != "" || len(choice.Delta.ToolCalls) > 0 {
			return true
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			return true
		}
	}
	return false
}

func oaiTextResponseHasSignal(resp dto.OpenAITextResponse) bool {
	if service.ValidUsage(&resp.Usage) {
		return true
	}
	for _, choice := range resp.Choices {
		if choice.Text != "" || choice.Message.StringContent() != "" || choice.Message.GetReasoningContent() != "" || len(choice.Message.ParseToolCalls()) > 0 {
			return true
		}
		if choice.FinishReason != "" {
			return true
		}
	}
	return false
}

func parseOaiStreamError(data string) *types.NewAPIError {
	var envelope dto.GeneralErrorResponse
	if err := common.UnmarshalJsonStr(data, &envelope); err != nil {
		return nil
	}
	rawError := strings.TrimSpace(string(envelope.Error))
	if rawError == "" || rawError == "null" || rawError == "{}" {
		return nil
	}
	message := envelope.ToMessage()
	if message == "" {
		message = "upstream stream returned an error"
	}
	apiError := types.NewOpenAIError(errors.New(message), types.ErrorCodeBadResponse, http.StatusBadGateway)
	if openAIError := envelope.TryToOpenAIError(); openAIError != nil {
		apiError = types.WithOpenAIError(*openAIError, http.StatusBadGateway)
	}
	apiError.SetPublicUpstreamError()
	return apiError
}

func OaiStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)

	model := info.UpstreamModelName
	var responseId string
	var publishedResponseID string
	var createAt int64 = 0
	var systemFingerprint string
	var containStreamUsage bool
	var responseTextBuilder strings.Builder
	var toolCount int
	var usage = &dto.Usage{}
	var lastStreamData string
	var hasStreamSignal bool
	var streamError *types.NewAPIError
	var secondLastStreamData string // 存储倒数第二个stream data，用于音频模型
	var toolUsage chatToolUsageAccumulator

	// 检查是否为音频模型
	isAudioModel := strings.Contains(strings.ToLower(model), "audio")

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if lastStreamData != "" && !info.IsStreamDetached() {
			if err := HandleStreamFormat(c, info, lastStreamData, info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent); err != nil {
				common.SysLog("error handling stream format: " + err.Error())
				sr.Error(err)
			} else if publishedResponseID == "" && info.RelayFormat == types.RelayFormatOpenAI {
				var publishedChunk dto.ChatCompletionsStreamResponse
				if common.UnmarshalJsonStr(lastStreamData, &publishedChunk) == nil {
					publishedResponseID = publishedChunk.Id
				}
			}
		}
		if upstreamError := parseOaiStreamError(data); upstreamError != nil {
			streamError = upstreamError
			sr.Stop(errors.New("upstream stream returned an error"))
			return
		}
		if len(data) > 0 {
			// 对音频模型，保存倒数第二个stream data
			if isAudioModel && lastStreamData != "" {
				secondLastStreamData = lastStreamData
			}

			lastStreamData = data
			if isGPTTextRelayMode(info.RelayMode) && !isAudioModel {
				var usageEnvelope struct {
					Usage *dto.Usage `json:"usage"`
				}
				if err := common.UnmarshalJsonStr(data, &usageEnvelope); err == nil && usageEnvelope.Usage != nil {
					if service.ValidGPTTextUsage(usageEnvelope.Usage, info) {
						usage = usageEnvelope.Usage
						usage.UsageSource = "upstream"
						containStreamUsage = true
						info.MarkStreamTerminalUsage()
					} else {
						usage = &dto.Usage{}
						containStreamUsage = false
						info.StreamTerminalUsageSeen = false
						var bodyMap map[string]any
						if unmarshalErr := common.UnmarshalJsonStr(data, &bodyMap); unmarshalErr == nil {
							delete(bodyMap, "usage")
							if sanitized, marshalErr := common.Marshal(bodyMap); marshalErr == nil {
								data = string(sanitized)
								lastStreamData = data
							}
						}
						info.PreservePreConsumedQuota = true
					}
				}
			}
			if err := processTokenData(info.RelayMode, data, &responseTextBuilder, &toolCount); err != nil {
				logger.LogError(c, "error processing stream token data: "+err.Error())
				sr.Error(err)
			}
			if info.RelayMode == relayconstant.RelayModeChatCompletions {
				var streamResponse dto.ChatCompletionsStreamResponse
				if err := common.UnmarshalJsonStr(data, &streamResponse); err == nil {
					toolUsage.Observe([]byte(data), info)
					if oaiStreamChunkHasSignal(&streamResponse) {
						hasStreamSignal = true
					}
				}
			} else if responseTextBuilder.Len() > 0 {
				hasStreamSignal = true
			}
		}
	})
	if info.StreamStatus != nil && info.StreamStatus.EndReason == relaycommon.StreamEndReasonDone && !info.StreamStatus.HasErrors() && streamError == nil {
		toolUsage.Commit(info)
	}

	if streamError != nil {
		if !containStreamUsage {
			usage = service.ResponseText2Usage(c, responseTextBuilder.String(), info.UpstreamModelName, info.GetEstimatePromptTokens())
			usage.CompletionTokens += toolCount * 7
			usage = service.NormalizeEstimatedTextUsage(c, info, usage)
		}
		applyUsagePostProcessing(info, usage, nil)
		if !containStreamUsage && info.IsStream && !info.StreamEstimatedTerminalSent {
			createdAt := int64(0)
			var lastResponse dto.ChatCompletionsStreamResponse
			if lastStreamData != "" && common.UnmarshalJsonStr(lastStreamData, &lastResponse) == nil {
				createdAt = lastResponse.Created
			}
			if err := EmitEstimatedGPTStreamTerminal(c, info, usage, publishedResponseID, createdAt, info.ClientResponseModelName(), systemFingerprint, 0); err != nil {
				logger.LogError(c, "failed to emit estimated GPT stream terminal: "+err.Error())
			}
		}
		return usage, streamError
	}

	if !hasStreamSignal && !containStreamUsage {
		return nil, types.NewOpenAIError(fmt.Errorf("empty OpenAI-compatible stream response"), types.ErrorCodeEmptyResponse, http.StatusBadGateway)
	}

	// 对音频模型，从倒数第二个stream data中提取usage信息
	if isAudioModel && secondLastStreamData != "" {
		var streamResp struct {
			Usage *dto.Usage `json:"usage"`
		}
		err := common.Unmarshal([]byte(secondLastStreamData), &streamResp)
		if err == nil && streamResp.Usage != nil && service.ValidUsage(streamResp.Usage) {
			usage = streamResp.Usage
			usage.UsageSource = "upstream"
			containStreamUsage = true
			info.MarkStreamTerminalUsage()

			if common.DebugEnabled {
				logger.LogDebug(c, "Audio model usage extracted from second last SSE: PromptTokens=%d, CompletionTokens=%d, TotalTokens=%d, InputTokens=%d, OutputTokens=%d",
					usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens,
					usage.InputTokens, usage.OutputTokens)
			}
		}
	}

	// 处理最后的响应
	shouldSendLastResp := true
	if err := handleLastResponse(lastStreamData, &responseId, &createAt, &systemFingerprint, &model, &usage,
		&containStreamUsage, info, &shouldSendLastResp); err != nil {
		logger.LogError(c, fmt.Sprintf("error handling last response: %s, stream bytes: %d", err.Error(), len(lastStreamData)))
	}
	if containStreamUsage {
		usage.UsageSource = "upstream"
		info.MarkStreamTerminalUsage()
	}

	if info.RelayFormat == types.RelayFormatOpenAI && !info.IsStreamDetached() {
		if !containStreamUsage && info.RelayMode == relayconstant.RelayModeChatCompletions && publishedResponseID == "" {
			var terminalChunk dto.ChatCompletionsStreamResponse
			if common.UnmarshalJsonStr(lastStreamData, &terminalChunk) == nil && len(terminalChunk.Choices) == 0 && terminalChunk.Usage == nil {
				shouldSendLastResp = false
			}
		}
		if shouldSendLastResp {
			if err := sendStreamData(c, info, lastStreamData, info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent); err == nil && publishedResponseID == "" {
				var publishedChunk dto.ChatCompletionsStreamResponse
				if common.UnmarshalJsonStr(lastStreamData, &publishedChunk) == nil {
					publishedResponseID = publishedChunk.Id
				}
			}
		}
	}

	if !containStreamUsage {
		usage = service.ResponseText2Usage(c, responseTextBuilder.String(), info.UpstreamModelName, info.GetEstimatePromptTokens())
		usage.CompletionTokens += toolCount * 7
		usage = service.NormalizeEstimatedTextUsage(c, info, usage)
	}

	applyUsagePostProcessing(info, usage, common.StringToByteSlice(lastStreamData))

	if !containStreamUsage && !service.IsClaudeTextSettlementRequest(c, info) && !info.IsStreamDetached() && info.RelayFormat == types.RelayFormatOpenAI && info.RelayMode == relayconstant.RelayModeChatCompletions && !info.StreamEstimatedTerminalSent {
		if err := EmitEstimatedGPTStreamTerminal(c, info, usage, publishedResponseID, createAt, info.ClientResponseModelName(), systemFingerprint, 0); err != nil {
			logger.LogError(c, "failed to emit estimated GPT stream terminal: "+err.Error())
		}
	} else if !info.IsStreamDetached() {
		HandleFinalResponse(c, info, lastStreamData, responseId, createAt, model, systemFingerprint, usage, containStreamUsage)
	}

	return usage, nil
}

func OpenaiHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	var simpleResponse dto.OpenAITextResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	logger.LogDebug(c, "upstream response bytes: %d", len(responseBody))
	// Unmarshal to simpleResponse
	if info.ChannelType == constant.ChannelTypeOpenRouter && info.ChannelOtherSettings.IsOpenRouterEnterprise() {
		// 尝试解析为 openrouter enterprise
		var enterpriseResponse openrouter.OpenRouterEnterpriseResponse
		err = common.Unmarshal(responseBody, &enterpriseResponse)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		if enterpriseResponse.Success {
			responseBody = enterpriseResponse.Data
		} else {
			logger.LogError(c, fmt.Sprintf("openrouter enterprise response success=false, response bytes: %d", len(enterpriseResponse.Data)))
			return nil, types.NewOpenAIError(fmt.Errorf("openrouter response success=false"), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
	}
	helper.CaptureActualResponseModelJSON(info, responseBody)

	err = common.Unmarshal(responseBody, &simpleResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if oaiError := simpleResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}
	if info.IsModelMapped {
		simpleResponse.Model = info.ClientResponseModelName()
	}

	if !oaiTextResponseHasSignal(simpleResponse) {
		return nil, types.NewOpenAIError(fmt.Errorf("empty OpenAI-compatible response"), types.ErrorCodeEmptyResponse, http.StatusBadGateway)
	}
	if info.RelayMode == relayconstant.RelayModeChatCompletions {
		var toolUsage chatToolUsageAccumulator
		toolUsage.Observe(responseBody, info)
		toolUsage.Commit(info)
	}

	for _, choice := range simpleResponse.Choices {
		if choice.FinishReason == constant.FinishReasonContentFilter {
			common.SetContextKey(c, constant.ContextKeyAdminRejectReason, "openai_finish_reason=content_filter")
			break
		}
	}

	forceFormat := false
	if info.ChannelSetting.ForceFormat {
		forceFormat = true
	}

	usageModified := false
	isAudioModel := strings.Contains(strings.ToLower(info.UpstreamModelName), "audio")
	if isGPTTextRelayMode(info.RelayMode) && !isAudioModel && !service.ValidGPTTextUsage(&simpleResponse.Usage, info) {
		completionTokens := 0
		for _, choice := range simpleResponse.Choices {
			completionTokens += service.CountTextToken(choice.Text+choice.Message.StringContent()+choice.Message.GetReasoningContent(), info.UpstreamModelName)
		}
		simpleResponse.Usage = dto.Usage{
			PromptTokens:     info.GetEstimatePromptTokens(),
			CompletionTokens: completionTokens,
			TotalTokens:      info.GetEstimatePromptTokens() + completionTokens,
			UsageSource:      "estimated",
		}
		simpleResponse.Usage = *service.NormalizeEstimatedTextUsage(c, info, &simpleResponse.Usage)
		info.PreservePreConsumedQuota = true
		usageModified = true
	}

	applyUsagePostProcessing(info, &simpleResponse.Usage, responseBody)

	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		if usageModified {
			var bodyMap map[string]interface{}
			err = common.Unmarshal(responseBody, &bodyMap)
			if err != nil {
				return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			}
			bodyMap["usage"] = simpleResponse.Usage
			responseBody, _ = common.Marshal(bodyMap)
		}
		if forceFormat {
			responseBody, err = common.Marshal(simpleResponse)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
			}
		} else {
			break
		}
	case types.RelayFormatClaude:
		claudeResp := service.ResponseOpenAI2Claude(&simpleResponse, info)
		claudeRespStr, err := common.Marshal(claudeResp)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
		responseBody = claudeRespStr
	case types.RelayFormatGemini:
		geminiResp := service.ResponseOpenAI2Gemini(&simpleResponse, info)
		geminiRespStr, err := common.Marshal(geminiResp)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
		responseBody = geminiRespStr
	}
	normalizedBody, _, err := helper.NormalizeClientResponseModelJSON(info, responseBody)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	responseBody = normalizedBody

	service.IOCopyBytesGracefully(c, resp, responseBody)

	return &simpleResponse.Usage, nil
}
