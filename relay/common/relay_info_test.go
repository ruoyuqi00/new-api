package common

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestObserveClaudeThinkingConfigPreservesRequestedEffortAndType(t *testing.T) {
	info := &RelayInfo{}
	request := &dto.ClaudeRequest{
		OutputConfig: json.RawMessage(`{"effort":"max"}`),
		Thinking:     &dto.Thinking{Type: "adaptive"},
	}

	info.ObserveClaudeThinkingConfig(request)

	require.Equal(t, "max", info.ReasoningEffort)
	require.Equal(t, "adaptive", info.ClaudeThinkingType)
}

func TestInitChannelMetaResetsResponseModelAuditForRetry(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &RelayInfo{
		ForwardedModelName:  "failed-forwarded-model",
		ActualResponseModel: "failed-response-model",
	}

	info.InitChannelMeta(c)

	require.Empty(t, info.ForwardedModelName)
	require.Empty(t, info.ActualResponseModel)
}

func TestHasCodexRemoteCompactionFeatureMatchesOnlyTheFeatureToken(t *testing.T) {
	for _, test := range []struct {
		header string
		want   bool
	}{
		{header: "remote_compaction_v2", want: true},
		{header: "responses, remote_compaction_v2", want: true},
		{header: "REMOTE_COMPACTION_V2", want: true},
		{header: "remote_compaction_v2_disabled", want: false},
		{header: "responses", want: false},
		{header: "", want: false},
	} {
		t.Run(test.header, func(t *testing.T) {
			require.Equal(t, test.want, HasCodexRemoteCompactionFeature(test.header))
		})
	}
}

func TestInitChannelMetaResetsStreamOutcomeForRetry(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &RelayInfo{
		ChannelAffinityResponseID:         "resp_failed_attempt",
		ChannelAffinityResponseIDObserved: true,
		StreamStatus:                      NewStreamStatus(),
		StreamTerminalMarkersRequired:     true,
		StreamTerminalSuccess:             true,
		StreamTerminalUsageSeen:           true,
	}
	attempt := info.BeginUpstreamRequestAttempt()
	attempt.MarkRequestWritten()
	attempt.MarkResponseHeadersReceived()

	info.InitChannelMeta(c)

	require.Nil(t, info.StreamStatus)
	require.Empty(t, info.ChannelAffinityResponseID)
	require.False(t, info.ChannelAffinityResponseIDObserved)
	require.False(t, info.StreamTerminalMarkersRequired)
	require.False(t, info.StreamTerminalSuccess)
	require.False(t, info.StreamTerminalUsageSeen)
	require.False(t, info.UpstreamRequestWasWritten())
	require.False(t, info.UpstreamResponseHeadersWereReceived())
	require.False(t, info.HasAmbiguousUpstreamSubmission())
}

func TestRelayInfoGetFinalRequestRelayFormatPrefersExplicitFinal(t *testing.T) {
	info := &RelayInfo{
		RelayFormat:             types.RelayFormatOpenAI,
		RequestConversionChain:  []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatClaude},
		FinalRequestRelayFormat: types.RelayFormatOpenAIResponses,
	}

	require.Equal(t, types.RelayFormat(types.RelayFormatOpenAIResponses), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoGetFinalRequestRelayFormatFallsBackToConversionChain(t *testing.T) {
	info := &RelayInfo{
		RelayFormat:            types.RelayFormatOpenAI,
		RequestConversionChain: []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatClaude},
	}

	require.Equal(t, types.RelayFormat(types.RelayFormatClaude), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoGetFinalRequestRelayFormatFallsBackToRelayFormat(t *testing.T) {
	info := &RelayInfo{
		RelayFormat: types.RelayFormatGemini,
	}

	require.Equal(t, types.RelayFormat(types.RelayFormatGemini), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoGetFinalRequestRelayFormatNilReceiver(t *testing.T) {
	var info *RelayInfo
	require.Equal(t, types.RelayFormat(""), info.GetFinalRequestRelayFormat())
}
