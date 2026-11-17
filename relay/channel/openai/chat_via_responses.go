package openai

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/relayconvert"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func OaiResponsesToChatHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)

	var responsesResp dto.OpenAIResponsesResponse
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	helper.CaptureActualResponseModelJSON(info, body)

	if err := common.Unmarshal(body, &responsesResp); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if oaiError := responsesResp.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}
	for _, output := range responsesResp.Output {
		info.RecordResponsesToolOutput(&output)
	}
	info.ApplyVendorToolUsage(body)

	chatId := helper.GetResponseID(c)
	chatResp, usage, err := service.ResponsesResponseToChatCompletionsResponse(&responsesResp, chatId)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if info.IsModelMapped {
		chatResp.Model = info.ClientResponseModelName()
	}

	usageValid := service.ValidGPTTextUsage(usage, info)
	if responsesResp.HasImageGenerationCall() {
		usageValid = usage != nil && usage.TotalTokens != 0
	}
	if !usageValid {
		info.PreservePreConsumedQuota = true
		text := service.ExtractOutputTextFromResponses(&responsesResp)
		usage = service.NormalizeEstimatedTextUsage(c, info, service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens()))
		chatResp.Usage = *usage
	}

	var responseBody []byte
	switch info.RelayFormat {
	case types.RelayFormatClaude:
		claudeResp := service.ResponseOpenAI2Claude(chatResp, info)
		responseBody, err = common.Marshal(claudeResp)
	case types.RelayFormatGemini:
		geminiResp := service.ResponseOpenAI2Gemini(chatResp, info)
		responseBody, err = common.Marshal(geminiResp)
	default:
		responseBody, err = common.Marshal(chatResp)
	}
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func OaiResponsesToChatBufferedStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	accumulator := relayconvert.NewResponsesBufferedAccumulator()
	var finalResponse *dto.OpenAIResponsesResponse
	var streamErr *types.NewAPIError

	scanner := helper.NewStreamScanner(resp.Body)
	scanner.Split(bufio.ScanLines)
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 6 || line[:5] != "data:" {
			continue
		}
		data := line[5:]
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			if data == "[DONE]" {
				break
			}
			continue
		}

		var streamResp dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResp); err != nil {
			logger.LogError(c, "failed to unmarshal buffered responses stream event: "+err.Error())
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			break
		}
		accumulator.ProcessEvent(&streamResp)
		info.ObserveResponsesStreamToolUsage(&streamResp, []byte(data))
		switch streamResp.Type {
		case "response.completed", "response.done", "response.incomplete":
			finalResponse = streamResp.Response
			if streamResp.Type == "response.incomplete" {
				if finalResponse == nil {
					finalResponse = &dto.OpenAIResponsesResponse{}
				}
				if len(finalResponse.Status) == 0 {
					finalResponse.Status = []byte(`"incomplete"`)
				}
			}
		case "response.failed", "response.error":
			if streamResp.Response != nil {
				if oaiErr := streamResp.Response.GetOpenAIError(); oaiErr != nil && oaiErr.Type != "" {
					streamErr = types.WithOpenAIError(*oaiErr, http.StatusInternalServerError)
					break
				}
			}
			streamErr = types.NewOpenAIError(fmt.Errorf("responses stream error: %s", streamResp.Type), types.ErrorCodeBadResponse, http.StatusInternalServerError)
		}
		if streamErr != nil || finalResponse != nil {
			break
		}
	}
	if streamErr != nil {
		return nil, streamErr
	}
	if err := scanner.Err(); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	if finalResponse == nil {
		finalResponse = &dto.OpenAIResponsesResponse{
			ID:        helper.GetResponseID(c),
			CreatedAt: int(time.Now().Unix()),
			Model:     info.ClientResponseModelName(),
			Status:    []byte(`"completed"`),
		}
	}
	accumulator.SupplementResponseOutput(finalResponse)

	chatId := helper.GetResponseID(c)
	chatResp, usage, err := service.ResponsesResponseToChatCompletionsResponse(finalResponse, chatId)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if info.IsModelMapped {
		chatResp.Model = info.ClientResponseModelName()
	}
	usageValid := service.ValidGPTTextUsage(usage, info)
	if finalResponse.HasImageGenerationCall() {
		usageValid = usage != nil && usage.TotalTokens != 0
	}
	if !usageValid {
		info.PreservePreConsumedQuota = true
		text := service.ExtractOutputTextFromResponses(finalResponse)
		usage = service.NormalizeEstimatedTextUsage(c, info, service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens()))
		chatResp.Usage = *usage
	}

	var responseBody []byte
	switch info.RelayFormat {
	case types.RelayFormatClaude:
		claudeResp := service.ResponseOpenAI2Claude(chatResp, info)
		responseBody, err = common.Marshal(claudeResp)
	case types.RelayFormatGemini:
		geminiResp := service.ResponseOpenAI2Gemini(chatResp, info)
		responseBody, err = common.Marshal(geminiResp)
	default:
		responseBody, err = common.Marshal(chatResp)
	}
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func OaiResponsesToChatStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)
	info.ResponsesDiagnostics = &relaycommon.ResponsesStreamDiagnostics{Reason: "missing_terminal"}

	responseId := helper.GetResponseID(c)
	createAt := time.Now().Unix()
	state := relayconvert.NewResponsesToChatStreamState(info.ClientResponseModelName(), false)
	state.ID = responseId
	state.Created = createAt
	streamErr := (*types.NewAPIError)(nil)
	imageGeneration := false

	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo == nil {
		info.ClaudeConvertInfo = &relaycommon.ClaudeConvertInfo{LastMessagesType: relaycommon.LastMessageTypeNone}
	}

	sendChatChunk := func(chunk dto.ChatCompletionsStreamResponse) bool {
		if c.Request.Context().Err() != nil || info.IsStreamDetached() {
			return true
		}
		if len(chunk.Choices) == 0 && chunk.Usage == nil {
			return true
		}
		if info.RelayFormat == types.RelayFormatOpenAI {
			if err := helper.ObjectData(c, &chunk); err != nil {
				streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
				return false
			}
			info.ResponsesDiagnostics.AttemptPublished = true
			for _, choice := range chunk.Choices {
				if choice.FinishReason != nil && *choice.FinishReason != "" {
					info.ResponsesDiagnostics.PublicEvent = "chat.finish"
				}
			}
			return true
		}

		chunkData, err := common.Marshal(&chunk)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
			return false
		}
		if err := HandleStreamFormat(c, info, string(chunkData), false, false); err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			return false
		}
		return true
	}

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if streamErr != nil {
			sr.Stop(streamErr)
			return
		}

		var streamResp dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResp); err != nil {
			logger.LogError(c, "failed to unmarshal responses stream event: "+err.Error())
			sr.Error(err)
			return
		}
		info.ObserveResponsesStreamToolUsage(&streamResp, []byte(data))
		reason := ""
		if streamResp.Response != nil && streamResp.Response.IncompleteDetails != nil {
			reason = streamResp.Response.IncompleteDetails.Reason
		}
		info.ObserveResponsesTerminal(streamResp.Type, reason)
		if streamResp.Type == "error" || streamResp.Type == "response.failed" || streamResp.Type == "response.error" || streamResp.Type == "response.incomplete" {
			info.ObserveResponsesFailure(data)
		}
		if info.ResponsesDiagnostics.UpstreamEvent == streamResp.Type && streamResp.Response != nil && streamResp.Response.Usage != nil {
			info.ResponsesDiagnostics.UsageConfirmed = service.ValidGPTTextUsage(relayconvert.UsageFromResponsesUsage(streamResp.Response.Usage), info)
		}
		if streamResp.Response != nil && streamResp.Response.Usage != nil && !streamResp.Response.HasImageGenerationCall() {
			candidate := relayconvert.UsageFromResponsesUsage(streamResp.Response.Usage)
			if !service.ValidGPTTextUsage(candidate, info) {
				streamResp.Response.Usage = nil
				info.PreservePreConsumedQuota = true
			}
		}
		if streamResp.Response != nil && streamResp.Response.HasImageGenerationCall() {
			imageGeneration = true
			c.Set("image_generation_call", true)
		}
		if streamResp.Item != nil && streamResp.Item.Type == dto.ResponsesOutputTypeImageGenerationCall {
			imageGeneration = true
			c.Set("image_generation_call", true)
		}

		if streamResp.Type == "response.error" || streamResp.Type == "response.failed" {
			if streamResp.Response != nil && streamResp.Response.Usage != nil {
				candidate := relayconvert.UsageFromResponsesUsage(streamResp.Response.Usage)
				usageValid := service.ValidGPTTextUsage(candidate, info)
				if imageGeneration {
					usageValid = service.ValidUsage(candidate)
				}
				if usageValid {
					candidate.UsageSource = "upstream"
					state.Usage = candidate
					info.StreamTerminalUsageSeen = true
					info.MarkStreamTerminalUsage()
				}
			}
			if streamResp.Response != nil {
				if oaiErr := streamResp.Response.GetOpenAIError(); oaiErr != nil && oaiErr.Type != "" {
					streamErr = types.WithOpenAIError(*oaiErr, http.StatusInternalServerError)
					sr.Stop(streamErr)
					return
				}
			}
			streamErr = types.NewOpenAIError(fmt.Errorf("responses stream error: %s", streamResp.Type), types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}

		chunks, err := relayconvert.ResponsesStreamEventToChatChunks(&streamResp, state)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}
		usageValid := service.ValidGPTTextUsage(state.Usage, info)
		if imageGeneration {
			usageValid = service.ValidUsage(state.Usage)
		}
		if (streamResp.Type == "response.completed" || streamResp.Type == "response.done") && usageValid {
			state.Usage.UsageSource = "upstream"
			info.MarkStreamTerminalUsage()
		}
		for _, chunk := range chunks {
			if !sendChatChunk(chunk) {
				sr.Stop(streamErr)
				return
			}
		}
		switch streamResp.Type {
		case "response.completed", "response.done", "response.incomplete":
			sr.Done()
		}
	})

	if streamErr != nil {
		usage := state.Usage
		usageValid := service.ValidGPTTextUsage(usage, info)
		if imageGeneration {
			usageValid = usage != nil && usage.TotalTokens != 0
		}
		if !usageValid {
			usage = service.NormalizeEstimatedTextUsage(c, info, service.ResponseText2Usage(c, state.UsageText(), info.UpstreamModelName, info.GetEstimatePromptTokens()))
		}
		return usage, streamErr
	}

	usage := state.Usage
	usageValid := service.ValidGPTTextUsage(usage, info)
	if imageGeneration {
		usageValid = usage != nil && usage.TotalTokens != 0
	}
	if !usageValid {
		usage = service.NormalizeEstimatedTextUsage(c, info, service.ResponseText2Usage(c, state.UsageText(), info.UpstreamModelName, info.GetEstimatePromptTokens()))
		state.Usage = usage
		usage.UsageSource = "estimated"
	}

	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo != nil {
		info.ClaudeConvertInfo.Usage = usage
	}
	if !imageGeneration && !service.IsClaudeTextSettlementRequest(c, info) && !info.StreamTerminalUsageSeen && info.RelayFormat == types.RelayFormatOpenAI && !info.IsStreamDetached() {
		savedRelayMode := info.RelayMode
		info.RelayMode = relayconstant.RelayModeChatCompletions
		err := EmitEstimatedGPTStreamTerminal(c, info, usage, state.ID, state.Created, info.ClientResponseModelName(), "", 0)
		info.RelayMode = savedRelayMode
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
		}
		return usage, nil
	}

	for _, chunk := range relayconvert.FinalizeResponsesToChatStream(state) {
		if !sendChatChunk(chunk) {
			return nil, streamErr
		}
	}
	// Claude defers message_stop when the converted finish chunk has no usage.
	// Deliver the settled usage so that conversion can publish its terminator.
	if info.RelayFormat == types.RelayFormatClaude && !info.ClaudeConvertInfo.Done {
		if !sendChatChunk(*helper.GenerateFinalUsageResponse(state.ID, state.Created, state.Model, *usage)) {
			return usage, streamErr
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAI && info.ShouldIncludeUsage && usage != nil && !info.IsStreamDetached() {
		if err := helper.ObjectData(c, helper.GenerateFinalUsageResponse(responseId, state.Created, state.Model, *usage)); err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
		}
	}

	if info.RelayFormat == types.RelayFormatOpenAI && !info.IsStreamDetached() {
		helper.Done(c)
	}
	return usage, nil
}
