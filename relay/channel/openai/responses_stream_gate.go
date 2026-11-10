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
	info    *relaycommon.RelayInfo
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
		if tool["type"] != "function" && tool["type"] != "custom" {
			return false
		}
	}
	return true
}

func (gate *responsesStreamGate) send(c *gin.Context, event dto.ResponsesStreamResponse, data string) error {
	if !gate.enabled || gate.opened {
		gate.info.ResponsesStreamHeartbeatOnly = false
		return sendResponsesStreamData(c, event, data)
	}
	startup := false
	switch event.Type {
	case "response.created", "response.queued", "response.in_progress", "response.metadata", codexResponseMetadataEventType:
		startup = !hasResponsesOutputContent(gjson.Get(data, "response.output"))
	case "response.output_item.added", "response.output_item.done":
		startup = event.Item != nil && !hasResponsesOutputContent(gjson.Get(data, "item"))
	case "response.content_part.added", "response.reasoning_summary_part.added", "response.content_part.done", "response.reasoning_summary_part.done":
		partType := gjson.Get(data, "part.type").String()
		startup = (partType == "output_text" || partType == "summary_text" || partType == "text") &&
			gjson.Get(data, "part.text").String() == ""
	case "response.output_text.delta", "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		startup = event.Delta == ""
	case "response.output_text.done", "response.reasoning_summary_text.done", "response.reasoning_text.done":
		startup = gjson.Get(data, "text").String() == ""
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
	gate.info.ResponsesStreamHeartbeatOnly = false
	if !c.Writer.Written() {
		helper.PrepareEventStreamHeaders(c, gate.resp)
	}
	for _, pending := range gate.pending {
		if err := sendResponsesStreamData(c, pending.event, pending.data); err != nil {
			return err
		}
	}
	gate.pending = nil
	return nil
}

// Empty message/reasoning shells can be withheld. Tool calls, refusals, and
// unknown output types must commit the attempt even if they contain no text.
func hasResponsesOutputContent(output gjson.Result) bool {
	if !output.Exists() || output.Type == gjson.Null {
		return false
	}
	items := output.Array()
	if output.IsObject() {
		items = []gjson.Result{output}
	} else if !output.IsArray() {
		return true
	}
	for _, item := range items {
		if kind := item.Get("type").String(); kind != "message" && kind != "reasoning" {
			return true
		}
		for _, field := range []string{"content", "summary"} {
			parts := item.Get(field)
			if parts.Exists() && parts.Type != gjson.Null && !parts.IsArray() {
				return true
			}
			for _, part := range parts.Array() {
				kind := part.Get("type").String()
				if part.Get("text").String() != "" || kind != "output_text" && kind != "summary_text" && kind != "text" {
					return true
				}
			}
		}
	}
	return false
}

func retryableResponsesTerminal(eventType, data string, diagnostic *relaycommon.ResponsesStreamDiagnostics) bool {
	if diagnostic != nil {
		switch diagnostic.FailureClass {
		case "invalid_request", "authentication", "provider_quota", "content_filter":
			return false
		case "upstream_error", "rate_limit", "overloaded", "timeout":
			return true
		}
	}
	if eventType == "response.incomplete" {
		reason := strings.ToLower(strings.TrimSpace(gjson.Get(data, "response.incomplete_details.reason").String()))
		return reason == "" || reason == "unknown" || reason == "max_output_tokens"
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
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "unknown", "unknown_error":
		return true
	default:
		return false
	}
}
