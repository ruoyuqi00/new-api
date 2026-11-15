package service

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsageLogFirstResponseTimeUsesFinalAttempt(t *testing.T) {
	start := time.Date(2026, 10, 14, 1, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		attempt time.Time
		first   time.Time
		want    float64
	}{
		{name: "retry first event", attempt: start.Add(20 * time.Second), first: start.Add(22 * time.Second), want: 2000},
		{name: "retry first event at attempt start", attempt: start.Add(20 * time.Second), first: start.Add(20 * time.Second), want: 0},
		{name: "direct first event unchanged", first: start.Add(22 * time.Second), want: 22000},
		{name: "retry no first event", attempt: start.Add(20 * time.Second), first: start.Add(-time.Second), want: -1000},
		{name: "retry no first event timestamp", attempt: start.Add(20 * time.Second), want: -1000},
		{name: "retry previous attempt event only", attempt: start.Add(20 * time.Second), first: start.Add(5 * time.Second), want: -1000},
		{name: "direct no first event unchanged", first: start.Add(-time.Second), want: -1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			info := &relaycommon.RelayInfo{StartTime: start, AttemptStartTime: tc.attempt, FirstResponseTime: tc.first, ChannelMeta: &relaycommon.ChannelMeta{}}
			other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
			require.Contains(t, other, "frt")
			assert.Equal(t, tc.want, other["frt"])
			for _, field := range []string{"retry_wait_ms", "total_frt", "total_latency_ms", "attempt_start_time"} {
				assert.NotContains(t, other, field)
			}
			assert.Equal(t, start, info.StartTime)
		})
	}
}

func TestGenerateTextOtherInfoKeepsForwardedModelSnapshot(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	now := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:           now,
		FirstResponseTime:   now,
		ForwardedModelName:  "forwarded-model",
		ActualResponseModel: "response-model",
		ChannelMeta: &relaycommon.ChannelMeta{
			IsModelMapped:     true,
			UpstreamModelName: "response-model",
		},
	}

	other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)

	assert.Equal(t, true, other["is_model_mapped"])
	assert.Equal(t, "forwarded-model", other["upstream_model_name"])
}

func TestGenerateTextOtherInfoDoesNotExposeRawStreamErrors(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	status := relaycommon.NewStreamStatus()
	status.SetEndReason(relaycommon.StreamEndReasonClientGone, errors.New("POST https://private-upstream.example/v1/responses: Bearer secret-token"))
	status.RecordError("Authorization: Bearer another-secret-token")
	info := &relaycommon.RelayInfo{
		StartTime:         time.Now(),
		FirstResponseTime: time.Now(),
		IsStream:          true,
		StreamStatus:      status,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	streamInfo, ok := other["stream_status"].(map[string]interface{})
	assert.True(t, ok)
	assert.Equal(t, "error", streamInfo["status"])
	assert.Equal(t, string(relaycommon.StreamEndReasonClientGone), streamInfo["end_reason"])
	assert.Equal(t, 1, streamInfo["error_count"])
	assert.NotContains(t, streamInfo, "end_error")
	assert.NotContains(t, streamInfo, "errors")
}

func TestGenerateTextOtherInfoDistinguishesProtocolCompletionFromHTTPFinish(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	status := relaycommon.NewStreamStatus()
	status.SetEndReason(relaycommon.StreamEndReasonDone, nil)
	status.HTTPFinish = "timeout"
	info := &relaycommon.RelayInfo{StartTime: time.Now(), FirstResponseTime: time.Now(), IsStream: true, StreamStatus: status, ChannelMeta: &relaycommon.ChannelMeta{}}

	other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	streamInfo, ok := other["stream_status"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "done", streamInfo["end_reason"])
	assert.Equal(t, "timeout", streamInfo["http_finish"])
	assert.Equal(t, "ok", streamInfo["status"], "HTTP cleanup must not rewrite a delivered protocol terminal as a generation failure")
}

func TestGenerateTextOtherInfoIncludesImageResolutionAuditWithoutUpstreamSecrets(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/images/generations", nil)
	now := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         now,
		FirstResponseTime: now,
		ChannelMeta:       &relaycommon.ChannelMeta{},
		PriceData: types.PriceData{
			ImageResolutionPricingModel:  "gpt-image-2",
			ImageResolutionRequestedSize: "650x1024",
			ImageResolutionTier:          "1k",
			ImageResolutionUnitPrice:     0.01,
			ImageResolutionImageCount:    2,
		},
	}

	other := GenerateTextOtherInfo(c, info, 0, 0.3, 0, 0, 0, 0.01, -1)
	assert.Equal(t, "gpt-image-2", other["image_pricing_model"])
	assert.Equal(t, "650x1024", other["image_requested_size"])
	assert.Equal(t, "1k", other["image_resolution_tier"])
	assert.Equal(t, 0.01, other["image_unit_price"])
	assert.Equal(t, 2, other["image_count"])
	assert.NotContains(t, other, "upstream_url")
	assert.NotContains(t, other, "api_key")
}

func TestGenerateTextOtherInfoIncludesClaudeThinkingConfiguration(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	now := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:          now,
		FirstResponseTime:  now,
		ReasoningEffort:    "max",
		ClaudeThinkingType: "adaptive",
		ChannelMeta:        &relaycommon.ChannelMeta{},
	}

	other := GenerateTextOtherInfo(c, info, 5, 0.7, 5, 0, 0, 0, -1)

	assert.Equal(t, "max", other["reasoning_effort"])
	assert.Equal(t, "adaptive", other["thinking_type"])
}

func TestGenerateTextOtherInfoAuditsProtocolFallback(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	now := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         now,
		FirstResponseTime: now,
		RequestURLPath:    "/v1/chat/completions",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeAnthropic,
		},
	}

	other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)

	assert.Equal(t, "openai", other["requested_protocol"])
	assert.Equal(t, "claude", other["upstream_protocol"])
	assert.Equal(t, "fallback", other["protocol_route"])
	assert.NotContains(t, other, "protocol_fallback_reason")
}

func TestGenerateTextOtherInfoAuditsNativeProtocolRoute(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	now := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         now,
		FirstResponseTime: now,
		RequestURLPath:    "/v1/messages",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeAnthropic,
		},
	}

	other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)

	assert.Equal(t, "claude", other["requested_protocol"])
	assert.Equal(t, "claude", other["upstream_protocol"])
	assert.Equal(t, "native", other["protocol_route"])
	assert.NotContains(t, other, "protocol_fallback_reason")
}

func TestGenerateTextOtherInfoSkipsUnclassifiedChannelProtocol(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	now := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         now,
		FirstResponseTime: now,
		RequestURLPath:    "/v1/chat/completions",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeMoonshot,
		},
	}

	other := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)

	assert.NotContains(t, other, "upstream_protocol")
	assert.NotContains(t, other, "protocol_route")
}
