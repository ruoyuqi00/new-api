package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// RelayTokenCount forwards only native counting calls. A count has no generation
// billing session and never falls back to a completion request.
func RelayTokenCount(c *gin.Context) {
	path := c.Request.URL.Path
	var info *relaycommon.RelayInfo
	var resultField string
	switch path {
	case "/v1/messages/count_tokens":
		info = relaycommon.GenRelayInfoClaude(c, nil)
		resultField = "input_tokens"
	case "/v1/responses/input_tokens":
		info = relaycommon.GenRelayInfoOpenAI(c, nil)
		info.RelayFormat = types.RelayFormatOpenAIResponses
		resultField = "input_tokens"
	default:
		info = relaycommon.GenRelayInfoGemini(c, nil)
		resultField = "totalTokens"
	}
	info.InitChannelMeta(c)
	// Only the Claude adaptor handles its beta flag. Never forward the query API key.
	info.RequestURLPath = path
	info.ChannelBaseUrl = strings.TrimRight(info.ChannelBaseUrl, "/")

	writeError := func(status int, code types.ErrorCode, message string) {
		countErr := types.NewErrorWithStatusCode(errors.New(message), code, status)
		writeTokenCountError(c, info.RelayFormat, countErr)
	}
	if !relayconstant.IsTokenCountPath(path) {
		writeError(http.StatusBadRequest, types.ErrorCodeInvalidRequest, "invalid token count path")
		return
	}
	if !info.ChannelOtherSettings.AllowsNativeTokenCount() || !model.ChannelTypeSupportsNativeTokenCount(info.ChannelType, path) ||
		(info.ChannelType == constant.ChannelTypeOpenAI && info.ChannelOtherSettings.NativeTokenCountEnabled == nil && !common.IsGPTTextModel(info.OriginModelName)) {
		writeError(http.StatusServiceUnavailable, types.ErrorCodeModelNotFound, "token counting is not enabled for this channel")
		return
	}

	var body map[string]json.RawMessage
	if err := common.UnmarshalBodyReusable(c, &body); err != nil || body == nil {
		writeError(http.StatusBadRequest, types.ErrorCodeInvalidRequest, "expected a JSON object")
		return
	}
	if info.OriginModelName == "" {
		writeError(http.StatusBadRequest, types.ErrorCodeInvalidRequest, "model is required")
		return
	}
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		writeError(http.StatusBadGateway, types.ErrorCodeChannelModelMappedError, "invalid upstream model mapping")
		return
	}
	requestBody, metaSource, err := prepareTokenCountBody(body, info)
	if err != nil {
		writeError(http.StatusBadRequest, types.ErrorCodeInvalidRequest, err.Error())
		return
	}

	effectiveGroup := helper.ResolveEffectiveGroup(c, info)
	checkSensitive := setting.ShouldCheckPromptSensitiveForGroup(effectiveGroup)
	checkModeration := inputModerationEnabled()
	if checkSensitive || checkModeration {
		var request dto.Request
		switch info.RelayFormat {
		case types.RelayFormatClaude:
			request = &dto.ClaudeRequest{}
		case types.RelayFormatOpenAIResponses:
			request = &dto.OpenAIResponsesRequest{}
		case types.RelayFormatGemini:
			request = &dto.GeminiChatRequest{}
		}
		if err := common.Unmarshal(metaSource, request); err != nil {
			writeError(http.StatusBadRequest, types.ErrorCodeInvalidRequest, "invalid token count request")
			return
		}
		if meta := request.GetTokenCountMeta(); meta != nil && strings.TrimSpace(meta.CombineText) != "" {
			if checkSensitive {
				if blocked, _ := service.CheckSensitiveText(meta.CombineText); blocked {
					writeError(http.StatusBadRequest, types.ErrorCodeSensitiveWordsDetected, "sensitive words detected")
					return
				}
			}
			if checkModeration {
				if result, err := checkInputModeration(c.Request.Context(), meta.CombineText); err == nil && result.Flagged {
					writeError(http.StatusBadRequest, types.ErrorCodeViolationFeeInputModeration, "input blocked by content policy")
					return
				}
			}
		}
	}

	adaptor := relay.GetAdaptor(info.ApiType)
	if adaptor == nil {
		writeError(http.StatusServiceUnavailable, types.ErrorCodeInvalidApiType, "no native token count adaptor")
		return
	}
	adaptor.Init(info)
	resp, err := channel.DoApiRequest(adaptor, c, info, bytes.NewReader(requestBody))
	if err != nil {
		var upstreamErr *types.NewAPIError
		if errors.As(err, &upstreamErr) && upstreamErr.StatusCode == http.StatusGatewayTimeout {
			writeTokenCountError(c, info.RelayFormat, upstreamErr)
			return
		}
		writeError(http.StatusBadGateway, types.ErrorCodeDoRequestFailed, "upstream token counting request failed")
		return
	}
	defer resp.Body.Close()
	const maxCountResponseBytes = 1 << 20
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		status := resp.StatusCode
		if status >= 300 && status < 400 || status == http.StatusUnauthorized || status == http.StatusForbidden {
			status = http.StatusBadGateway
		}
		writeError(status, types.ErrorCodeBadResponseStatusCode, "upstream token counting request was rejected")
		return
	}
	reply, err := io.ReadAll(io.LimitReader(resp.Body, maxCountResponseBytes+1))
	var result map[string]json.RawMessage
	var count *int64
	if err != nil || len(reply) > maxCountResponseBytes ||
		common.Unmarshal(reply, &result) != nil || common.Unmarshal(result[resultField], &count) != nil ||
		count == nil || *count < 0 {
		writeError(http.StatusBadGateway, types.ErrorCodeBadResponseBody, "upstream did not return a valid token count")
		return
	}
	c.Data(http.StatusOK, "application/json", reply)
}

func prepareTokenCountBody(body map[string]json.RawMessage, info *relaycommon.RelayInfo) (forwardBody, policyBody []byte, err error) {
	mappedModel, err := common.Marshal(info.UpstreamModelName)
	if err != nil {
		return nil, nil, err
	}
	switch info.RelayFormat {
	case types.RelayFormatOpenAIResponses:
		// Native count requests have no affinity binding to a prior response or conversation.
		for _, field := range []string{"previous_response_id", "conversation", "prompt"} {
			if raw, ok := body[field]; ok && common.GetJsonType(raw) != "null" {
				return nil, nil, errors.New("token counting requires inline input instead of " + field)
			}
		}
	case types.RelayFormatGemini:
		if nested, exists := body["generateContentRequest"]; exists {
			if raw, exists := body["contents"]; exists && common.GetJsonType(raw) != "null" {
				return nil, nil, errors.New("send either contents or generateContentRequest")
			}
			var request map[string]json.RawMessage
			if common.Unmarshal(nested, &request) != nil || request == nil {
				return nil, nil, errors.New("generateContentRequest must be a JSON object")
			}
			if rawModel, exists := request["model"]; exists {
				var requestedModel string
				if common.Unmarshal(rawModel, &requestedModel) != nil || strings.TrimPrefix(requestedModel, "models/") != info.OriginModelName {
					return nil, nil, errors.New("generateContentRequest.model must match the model in the request path")
				}
			}
			if raw, exists := request["cachedContent"]; exists && common.GetJsonType(raw) != "null" {
				return nil, nil, errors.New("token counting requires inline contents instead of cachedContent")
			}
			request["model"], err = common.Marshal("models/" + info.UpstreamModelName)
			if err != nil {
				return nil, nil, err
			}
			policyBody, err = common.Marshal(request)
			if err != nil {
				return nil, nil, err
			}
			body["generateContentRequest"] = policyBody
		}
	}
	if info.RelayFormat != types.RelayFormatGemini {
		body["model"] = mappedModel
	}
	forwardBody, err = common.Marshal(body)
	if policyBody == nil {
		policyBody = forwardBody
	}
	return forwardBody, policyBody, err
}

func writeTokenCountError(c *gin.Context, format types.RelayFormat, err *types.NewAPIError) {
	requestID := c.GetString(common.RequestIdKey)
	if format == types.RelayFormatClaude {
		c.JSON(err.StatusCode, gin.H{"type": "error", "error": err.ToPublicClaudeError(requestID)})
		return
	}
	c.JSON(err.StatusCode, gin.H{"error": err.ToPublicOpenAIError(requestID)})
}
