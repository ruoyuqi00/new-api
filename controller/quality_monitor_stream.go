package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/tidwall/gjson"
)

// Monitor streams are collected without relaying to a user or invoking stream
// billing recovery. The normalized native response reuses the existing adapter
// for actual-model capture and usage estimation, without charging an account.
type qualityMonitorStream struct {
	claude     bool
	message    dto.ClaudeResponse
	usage      map[string]json.RawMessage
	blocks     map[int]string
	openBlocks map[int]bool
	text       strings.Builder
	truncated  bool
	stopSeen   bool
	response   []byte
}

func (s *qualityMonitorStream) appendText(text string) {
	if s.truncated {
		return
	}
	remaining := model.QualityMonitorMaxAnswerBytes - s.text.Len()
	if len(text) > remaining {
		s.truncated = true
		text = text[:remaining]
		for len(text) > 0 && !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	s.text.WriteString(text)
}

func (s *qualityMonitorStream) event(payload string) (bool, error) {
	if !gjson.Valid(payload) {
		return false, errors.New("invalid monitor stream event")
	}
	event := gjson.Parse(payload)
	kind := event.Get("type").String()
	if kind == "error" || event.Get("error").IsObject() || kind == "response.failed" || kind == "response.incomplete" {
		return false, errors.New("upstream monitor stream failed or incomplete")
	}
	if !s.claude {
		switch kind {
		case "response.output_text.delta":
			s.appendText(event.Get("delta").String())
		case "response.completed":
			response := event.Get("response")
			if response.Get("id").String() == "" || response.Get("object").String() != "response" || response.Get("status").String() != "completed" || !response.Get("output").IsArray() {
				return false, errors.New("invalid monitor terminal response")
			}
			s.response = []byte(response.Raw)
			// Some compatible gateways omit the text snapshot in the terminal
			// event. Keep the accumulated deltas without duplicating full snapshots.
			var finalText strings.Builder
			appendChannelTestResponseJSON(&finalText, s.response, false)
			if finalText.Len() == 0 && s.text.Len() > 0 {
				var result map[string]json.RawMessage
				if err := common.Unmarshal(s.response, &result); err != nil {
					return false, err
				}
				output, err := common.Marshal([]any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": s.text.String()}}}})
				if err != nil {
					return false, err
				}
				result["output"] = output
				s.response, err = common.Marshal(result)
				if err != nil {
					return false, err
				}
			}
			return true, nil
		case "":
			return false, errors.New("monitor stream event type missing")
		}
		return false, nil
	}
	switch kind {
	case "message_start":
		if s.message.Id != "" {
			return false, errors.New("duplicate monitor message start")
		}
		if err := common.UnmarshalJsonStr(event.Get("message").Raw, &s.message); err != nil {
			return false, errors.New("invalid monitor message start")
		}
		if s.message.Id == "" || s.message.Type != "message" || s.message.Role != "assistant" {
			return false, errors.New("invalid monitor message start")
		}
		if event.Get("message.usage").IsObject() {
			if err := common.UnmarshalJsonStr(event.Get("message.usage").Raw, &s.usage); err != nil {
				return false, errors.New("invalid monitor usage")
			}
		}
		// Output at message_start is provisional. Only terminal message_delta
		// usage can establish the final output count and its breakdown/total.
		delete(s.usage, "output_tokens")
		delete(s.usage, "output_tokens_details")
		delete(s.usage, "total_tokens")
	case "content_block_start":
		index := int(event.Get("index").Int())
		if s.message.Id == "" || s.stopSeen || index < 0 || index > 1024 || s.blocks[index] != "" {
			return false, errors.New("invalid monitor content block start")
		}
		s.blocks[index] = event.Get("content_block.type").String()
		s.openBlocks[index] = true
		if s.blocks[index] == "text" {
			s.appendText(event.Get("content_block.text").String())
		}
	case "content_block_delta":
		index := int(event.Get("index").Int())
		if !s.openBlocks[index] {
			return false, errors.New("monitor delta without open block")
		}
		if event.Get("delta.type").String() == "text_delta" {
			if s.blocks[index] != "text" {
				return false, errors.New("monitor text delta in non-text block")
			}
			s.appendText(event.Get("delta.text").String())
		}
	case "content_block_stop":
		index := int(event.Get("index").Int())
		if !s.openBlocks[index] {
			return false, errors.New("monitor stopped unknown block")
		}
		delete(s.openBlocks, index)
	case "message_delta":
		if s.message.Id == "" || s.stopSeen || len(s.openBlocks) > 0 {
			return false, errors.New("monitor message ended with incomplete blocks")
		}
		s.message.StopReason = event.Get("delta.stop_reason").String()
		if s.message.StopReason != "end_turn" && s.message.StopReason != "stop_sequence" && s.message.StopReason != "refusal" && s.message.StopReason != "max_tokens" {
			return false, errors.New("monitor message has no final answer")
		}
		s.stopSeen = true
		s.truncated = s.truncated || s.message.StopReason == "max_tokens"
		if event.Get("usage").IsObject() {
			var update map[string]json.RawMessage
			if err := common.UnmarshalJsonStr(event.Get("usage").Raw, &update); err != nil {
				return false, errors.New("invalid monitor final usage")
			}
			for key, value := range update {
				s.usage[key] = value
			}
		}
	case "message_stop":
		if !s.stopSeen || len(s.openBlocks) > 0 {
			return false, errors.New("monitor stream missing stop reason")
		}
		s.message.Content = []dto.ClaudeMediaMessage{{Type: "text", Text: common.GetPointer(s.text.String())}}
		usage, err := common.Marshal(s.usage)
		if err != nil {
			return false, err
		}
		// Preserve missing fields as missing. Marshaling ClaudeUsage's scalar
		// defaults would turn unreported cache counts into measured zeros.
		s.response, err = common.Marshal(struct {
			*dto.ClaudeResponse
			Usage json.RawMessage `json:"usage"`
		}{ClaudeResponse: &s.message, Usage: usage})
		return true, err
	case "ping":
	case "":
		return false, errors.New("monitor stream event type missing")
	}
	return false, nil
}

func readQualityMonitorStream(ctx context.Context, body io.ReadCloser, claude bool) ([]byte, bool, error) {
	defer body.Close()
	stop := context.AfterFunc(ctx, func() { _ = body.Close() })
	defer stop()
	collector := qualityMonitorStream{claude: claude, usage: make(map[string]json.RawMessage), blocks: make(map[int]string), openBlocks: make(map[int]bool)}
	scanner := bufio.NewScanner(body)
	const maxEventBytes = 8 << 20
	scanner.Buffer(make([]byte, 64<<10), maxEventBytes)
	var data strings.Builder
	total := 0
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		line := scanner.Text()
		total += len(line) + 1
		if total > 32<<20 || data.Len()+len(line) > maxEventBytes {
			return nil, false, errors.New("monitor stream exceeded response limit")
		}
		if strings.HasPrefix(line, "data:") {
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
		if line != "" || data.Len() == 0 {
			continue
		}
		done, err := collector.event(data.String())
		data.Reset()
		if err != nil {
			return nil, false, err
		}
		if done {
			return collector.response, collector.truncated, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if err := scanner.Err(); err != nil {
		return nil, false, errors.New("unable to read monitor stream")
	}
	if data.Len() > 0 {
		done, err := collector.event(data.String())
		if err == nil && done {
			return collector.response, collector.truncated, nil
		}
	}
	return nil, false, errors.New("monitor stream ended without successful terminal event")
}
