package openai

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// responsesStreamGate withholds startup metadata until the attempt can publish
// useful output. Failed attempt IDs must never enter the client's response chain.
type responsesStreamGate struct {
	enabled bool
	opened  bool
	bytes   int
	resp    *http.Response
	pending []struct {
		event dto.ResponsesStreamResponse
		data  string
	}
}

func canRetryUnpublishedResponses(info *relaycommon.RelayInfo) bool {
	if !isGPTResponsesModel(info) || info.RelayMode != relayconstant.RelayModeResponses || info.ResponsesStreamRetryDisabled {
		return false
	}
	request, ok := info.Request.(*dto.OpenAIResponsesRequest)
	if !ok || strings.TrimSpace(request.PreviousResponseID) != "" || len(request.Conversation) > 0 && string(request.Conversation) != "null" {
		return false
	}
	for _, tool := range request.GetToolsMap() {
		if tool["type"] != "function" {
			return false
		}
	}
	return true
}

func (gate *responsesStreamGate) send(c *gin.Context, event dto.ResponsesStreamResponse, data string) error {
	if !gate.enabled || gate.opened {
		return sendResponsesStreamData(c, event, data)
	}
	startup := false
	switch event.Type {
	case "response.created", "response.queued", "response.in_progress", "response.metadata", codexResponseMetadataEventType:
		startup = gjson.Get(data, "response.output.#").Int() == 0
	case "response.output_item.added":
		startup = event.Item != nil && (event.Item.Type == "message" || event.Item.Type == "reasoning") &&
			gjson.Get(data, "item.content.#").Int() == 0 && gjson.Get(data, "item.summary.#").Int() == 0
	case "response.content_part.added", "response.reasoning_summary_part.added":
		partType := gjson.Get(data, "part.type").String()
		startup = (partType == "output_text" || partType == "summary_text" || partType == "text") &&
			gjson.Get(data, "part.text").String() == ""
	case "response.output_text.delta", "response.reasoning_summary_text.delta":
		startup = event.Delta == ""
	}
	if startup && gate.bytes+len(data) <= 256*1024 && len(gate.pending) < 64 {
		gate.pending = append(gate.pending, struct {
			event dto.ResponsesStreamResponse
			data  string
		}{event: event, data: data})
		gate.bytes += len(data)
		return nil
	}
	if err := gate.publishStartup(c); err != nil {
		return err
	}
	return sendResponsesStreamData(c, event, data)
}

func (gate *responsesStreamGate) publishStartup(c *gin.Context) error {
	gate.opened = true
	helper.PrepareEventStreamHeaders(c, gate.resp)
	for _, pending := range gate.pending {
		if err := sendResponsesStreamData(c, pending.event, pending.data); err != nil {
			return err
		}
	}
	gate.pending = nil
	return nil
}

func retryableResponsesTerminal(eventType, data string) bool {
	if eventType == "response.incomplete" {
		reason := gjson.Get(data, "response.incomplete_details.reason").String()
		return reason == "" || reason == "max_output_tokens"
	}
	if eventType != "response.failed" && eventType != "response.error" && eventType != "error" {
		return false
	}
	code := gjson.Get(data, "response.error.code").String()
	if code == "" {
		code = gjson.Get(data, "error.code").String()
	}
	if code == "" {
		code = gjson.Get(data, "code").String()
	}
	switch code {
	case "", "server_error", "internal_error", "overloaded_error", "upstream_stream_incomplete", "upstream_response_failed":
		return true
	default:
		return false
	}
}
