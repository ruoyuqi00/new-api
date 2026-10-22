package relay

import (
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	relaychannel "github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// restartableResponsesContinuationBody requires a self-contained message input.
// Tool results, item references and encrypted reasoning cannot acquire their
// missing parent by dropping previous_response_id.
func restartableResponsesContinuationBody(data []byte) bool {
	if !replayableGPTTextOptions(data) {
		return false
	}
	input := gjson.GetBytes(data, "input")
	if input.Type == gjson.String {
		return strings.TrimSpace(input.String()) != ""
	}
	if !input.IsArray() {
		return false
	}
	hasUserInput := false
	for _, item := range input.Array() {
		if !item.IsObject() || item.Get("encrypted_content").Exists() {
			return false
		}
		if kind := item.Get("type").String(); kind != "" && kind != "message" {
			return false
		}
		role := item.Get("role").String()
		switch role {
		case "user", "assistant", "system", "developer":
		default:
			return false
		}
		content := item.Get("content")
		if content.Type == gjson.String {
			hasUserInput = hasUserInput || role == "user" && strings.TrimSpace(content.String()) != ""
			continue
		}
		if !content.IsArray() {
			return false
		}
		for _, part := range content.Array() {
			switch part.Get("type").String() {
			case "input_text", "output_text":
				hasUserInput = hasUserInput || role == "user" && strings.TrimSpace(part.Get("text").String()) != ""
			case "input_image", "input_file":
				hasUserInput = hasUserInput || role == "user"
			default:
				return false
			}
		}
	}
	return hasUserInput
}

// restartUnavailableResponsesContinuation is used only after an authoritative
// HTTP rejection. It keeps the current request's reservation and input, and
// allows a single fresh submission on the same selected channel.
func restartUnavailableResponsesContinuation(c *gin.Context, info *relaycommon.RelayInfo, failure *types.NewAPIError) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil || info == nil || failure == nil ||
		c.Request.URL.Path != "/v1/responses" || info.RelayMode != relayconstant.RelayModeResponses ||
		info.ResponsesContinuationRestarted || c.Request.Context().Err() != nil ||
		c.Writer.Written() && !info.ResponsesStreamHeartbeatOnly || info.ReceivedResponseCount > 0 ||
		info.ChannelAffinityResponseIDObserved || info.HasAmbiguousUpstreamSubmission() ||
		info.GetStreamRecoverySnapshot().Accepted || model_setting.GetGlobalSettings().PassThroughRequestEnabled ||
		info.ChannelSetting.PassThroughBodyEnabled {
		return false
	}
	model := strings.ToLower(info.OriginModelName)
	if !strings.HasPrefix(model, "gpt-") || strings.Contains(model, "image") || strings.Contains(model, "audio") ||
		failure.StatusCode != http.StatusBadRequest && failure.StatusCode != http.StatusNotFound {
		return false
	}
	request, ok := info.Request.(*dto.OpenAIResponsesRequest)
	if !ok || strings.TrimSpace(request.PreviousResponseID) == "" {
		return false
	}
	upstreamError := failure.ToOpenAIError()
	message := strings.ToLower(strings.TrimSpace(upstreamError.Message))
	parentNamed := upstreamError.Param == "previous_response_id" || strings.Contains(message, "previous_response_id") ||
		strings.Contains(message, "previous response")
	missing := strings.Contains(message, "not found") || strings.Contains(message, "does not exist") ||
		strings.Contains(message, "expired") || message == "previous_response_id is not available for this user"
	if failure.GetErrorCode() != "previous_response_not_found" && !(parentNamed && missing) {
		return false
	}
	// Turn-state headers are another provider-owned continuation reference.
	// Do not silently restart an independently stateful request.
	headers, err := relaychannel.ResolveHeaderOverride(info, c)
	if err != nil || c.GetHeader("X-Codex-Turn-State") != "" || headers["x-codex-turn-state"] != "" {
		return false
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return false
	}
	body, err := storage.Bytes()
	if err != nil || gjson.GetBytes(body, "previous_response_id").String() != request.PreviousResponseID ||
		!restartableResponsesContinuationBody(body) {
		return false
	}
	fresh, err := sjson.DeleteBytes(body, "previous_response_id")
	if err != nil {
		return false
	}
	freshStorage, err := common.CreateBodyStorage(fresh)
	if err != nil {
		return false
	}
	common.CleanupBodyStorage(c)
	c.Set(common.KeyBodyStorage, freshStorage)
	c.Set(common.KeyRequestBody, nil)
	c.Request.Body = io.NopCloser(freshStorage)
	c.Request.ContentLength = freshStorage.Size()
	c.Request.GetBody = nil
	c.Set(common.UpstreamRequestIdKey, "")
	nextRequest := *request
	nextRequest.PreviousResponseID = ""
	info.Request = &nextRequest
	info.ResponsesContinuationRestarted = true
	info.FinishStreamRecovery()
	info.StreamRecovery = nil
	info.PreservePreConsumedQuota = false
	logger.LogWarn(c, "restarting Responses request without unavailable previous_response_id; only supplied input is retained")
	return true
}
