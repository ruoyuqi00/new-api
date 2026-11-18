package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func qualityMonitorSSE(t *testing.T, event string, payload any) string {
	t.Helper()
	body, err := common.Marshal(payload)
	require.NoError(t, err)
	return "event: " + event + "\ndata: " + string(body) + "\n\n"
}

func TestQualityMonitorReceivesNativeStreamsAndKeepsFullArtwork(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"gpt-6-astra": "tiered_expr", "gpt-6.2-astra": "tiered_expr", "gpt-6.2-sol": "tiered_expr", "claude-opus-5-5": "tiered_expr"}, map[string]string{"gpt-6-astra": "p * 2 + c * 8", "gpt-6.2-astra": "p * 2 + c * 8", "gpt-6.2-sol": "p * 2 + c * 8", "claude-opus-5-5": "p * 2 + c * 8"})
	answer := `<svg xmlns="http://www.w3.org/2000/svg"><desc>` + strings.Repeat("鹈鹕", 30000) + `</desc><circle r="10"/></svg>`
	for _, protocol := range []struct {
		model string
		kind  int
		path  string
	}{
		{"gpt-6-astra", constant.ChannelTypeOpenAI, "/v1/responses"},
		{"gpt-6.2-astra", constant.ChannelTypeOpenAI, "/v1/responses"},
		{"gpt-6.2-sol", constant.ChannelTypeOpenAI, "/v1/responses"},
		{"claude-opus-5-5", constant.ChannelTypeAnthropic, "/v1/messages"},
	} {
		t.Run(protocol.model, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if !assert.NoError(t, common.DecodeJson(r.Body, &body)) {
					return
				}
				assert.Equal(t, protocol.path, r.URL.Path)
				assert.Equal(t, protocol.model, body["model"])
				assert.Equal(t, true, body["stream"])
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				fmt.Fprint(w, ": upstream heartbeat\n\n")
				if protocol.kind == constant.ChannelTypeOpenAI {
					assert.EqualValues(t, 64800, body["max_output_tokens"])
					fmt.Fprint(w, qualityMonitorSSE(t, "response.output_text.delta", map[string]any{"type": "response.output_text.delta", "delta": answer}))
					w.(http.Flusher).Flush()
					fmt.Fprint(w, qualityMonitorSSE(t, "response.completed", map[string]any{"type": "response.completed", "response": map[string]any{"id": "resp_stream", "object": "response", "status": "completed", "model": "gpt-observed", "output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": answer}}}}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 20, "total_tokens": 30}}}))
				} else {
					assert.EqualValues(t, 64800, body["max_tokens"])
					fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_stream\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"claude-observed\",\"content\":[],\"usage\":{\"input_tokens\":10,\"output_tokens\":1}}}\n\n")
					fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"private reasoning\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
					fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
					cut := strings.Index(answer, "<desc>") + len("<desc>")
					for _, part := range []string{answer[:cut], answer[cut:]} {
						fmt.Fprint(w, qualityMonitorSSE(t, "content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": part}}))
						w.(http.Flusher).Flush()
					}
					fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":1}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":20}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
				}
			}))
			defer upstream.Close()
			channel := &model.Channel{Type: protocol.kind, Key: "fixture-only", BaseURL: common.GetPointer(upstream.URL), ParamOverride: common.GetPointer(`{"stream":false}`)}
			result, err := probeQualityMonitorChannel(context.Background(), channel, model.QualityMonitorPlan{Groups: []string{"alpha"}, Models: []string{protocol.model}, MaxOutputTokens: 64800, ReasoningEffort: "high"}, model.QualityMonitorQuestion{Prompt: "Draw SVG", MatchType: "manual"})
			require.NoError(t, err)
			assert.Equal(t, answer, result.Answer)
			assert.False(t, result.AnswerTruncated)
			assert.Equal(t, 90, result.EstimatedQuota, "input usage must survive a Claude output-only usage update")
			assert.Contains(t, result.ActualResponseModel, "observed")
		})
	}
	var user model.User
	require.NoError(t, db.First(&user, 801).Error)
	assert.Equal(t, 123456, user.Quota)
	assert.Equal(t, 789, user.UsedQuota)
	for _, table := range []any{&model.Log{}, &model.QuotaData{}} {
		var count int64
		require.NoError(t, db.Model(table).Count(&count).Error)
		assert.Zero(t, count)
	}
}

func TestQualityMonitorStreamRequiresSuccessfulTerminal(t *testing.T) {
	qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"gpt-6-astra": "tiered_expr", "claude-opus-5-5": "tiered_expr"}, map[string]string{"gpt-6-astra": "p * 2 + c * 8", "claude-opus-5-5": "p * 2 + c * 8"})
	for _, tc := range []struct {
		name, model, body string
		kind              int
	}{
		{"gpt abrupt EOF", "gpt-6-astra", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"42\"}\n\n", constant.ChannelTypeOpenAI},
		{"gpt failed", "gpt-6-astra", "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"message\":\"private upstream failure\"}}}\n\n", constant.ChannelTypeOpenAI},
		{"gpt incomplete", "gpt-6-astra", "data: {\"type\":\"response.incomplete\",\"response\":{\"id\":\"resp_short\",\"object\":\"response\",\"status\":\"incomplete\",\"output\":[]}}\n\n", constant.ChannelTypeOpenAI},
		{"claude no stop", "claude-opus-5-5", "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"observed\",\"content\":[],\"usage\":{\"input_tokens\":10,\"output_tokens\":0}}}\n\n", constant.ChannelTypeAnthropic},
		{"claude stream error", "claude-opus-5-5", "data: {\"type\":\"error\",\"error\":{\"message\":\"private upstream failure\"}}\n\n", constant.ChannelTypeAnthropic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.body)
			}))
			defer upstream.Close()
			result, err := probeQualityMonitorChannel(context.Background(), &model.Channel{Type: tc.kind, Key: "local-only", BaseURL: common.GetPointer(upstream.URL)}, model.QualityMonitorPlan{Groups: []string{"alpha"}, Models: []string{tc.model}, MaxOutputTokens: 64800, ReasoningEffort: "high"}, model.QualityMonitorQuestion{Prompt: "Draw SVG"})
			require.Error(t, err)
			assert.Empty(t, result.Answer)
			assert.NotContains(t, err.Error(), "private upstream failure")
		})
	}
}

func TestQualityMonitorClaudeStreamPreservesTruncationAndBoundsUTF8(t *testing.T) {
	for _, tc := range []struct {
		name, answer, stop string
		wantLength         int
	}{
		{"upstream max tokens", "final_answer: 42", "max_tokens", 16},
		{"storage limit", strings.Repeat("界", 699051), "end_turn", 2097150},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":10}}}\n\n" +
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
				qualityMonitorSSE(t, "content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": tc.answer}}) +
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
				qualityMonitorSSE(t, "message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": tc.stop}, "usage": map[string]any{"output_tokens": 20}}) +
				"data: {\"type\":\"message_stop\"}\n\n"
			body, truncated, err := readQualityMonitorStream(context.Background(), io.NopCloser(strings.NewReader(stream)), true)
			require.NoError(t, err)
			assert.True(t, truncated)
			var result struct {
				Content []struct{ Text string }
				Usage   struct {
					InputTokens  int `json:"input_tokens"`
					OutputTokens int `json:"output_tokens"`
				}
			}
			require.NoError(t, common.Unmarshal(body, &result))
			require.Len(t, result.Content, 1)
			assert.Equal(t, tc.wantLength, len(result.Content[0].Text))
			assert.True(t, utf8.ValidString(result.Content[0].Text))
			assert.Equal(t, 10, result.Usage.InputTokens)
			assert.Equal(t, 20, result.Usage.OutputTokens)
		})
	}
}

func TestQualityMonitorStreamFinishesAtTerminalWithoutWaitingForEOF(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.WriteString(writer, "event: response.completed\r\ndata: {\"type\":\"response.completed\",\r\ndata: \"response\":{\"id\":\"resp\",\"object\":\"response\",\"status\":\"completed\",\"output\":[]}}\r\n\r\n")
		// Keep the connection open after the terminal event, like a pooled upstream.
		<-ctx.Done()
	}()
	body, _, err := readQualityMonitorStream(ctx, reader, false)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"status":"completed"`)
	assert.NoError(t, ctx.Err())
	cancel()
	<-done
}

type qualityMonitorSignaledBody struct {
	io.ReadCloser
	reading chan struct{}
	once    sync.Once
}

func (b *qualityMonitorSignaledBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.reading) })
	return b.ReadCloser.Read(p)
}

func TestQualityMonitorStreamCancellationInterruptsBlockedRead(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := &qualityMonitorSignaledBody{ReadCloser: reader, reading: make(chan struct{})}
	finished := make(chan error, 1)
	go func() {
		_, _, err := readQualityMonitorStream(ctx, body, true)
		finished <- err
	}()
	<-body.reading
	cancel()
	select {
	case err := <-finished:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not interrupt the active upstream read")
	}
}

func TestQualityMonitorResponsesStreamKeepsDeltasWhenTerminalOmitsText(t *testing.T) {
	stream := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"<svg>\"}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"</svg>\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp\",\"object\":\"response\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":5,\"output_tokens\":6,\"total_tokens\":11}}}\n\n"
	body, truncated, err := readQualityMonitorStream(context.Background(), io.NopCloser(strings.NewReader(stream)), false)
	require.NoError(t, err)
	var answer strings.Builder
	appendChannelTestResponseJSON(&answer, body, false)
	assert.Equal(t, "<svg></svg>", answer.String())
	assert.False(t, truncated)
	assert.Contains(t, string(body), `"total_tokens":11`)
}
