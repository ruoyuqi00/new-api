package dto

import (
	"math"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeCacheTokenMultiplierDefaultsAndRoundTrip(t *testing.T) {
	for _, raw := range []string{`{}`, `{"claude_cache_token_multiplier":null}`} {
		var settings ChannelSettings
		require.NoError(t, common.UnmarshalJsonStr(raw, &settings))
		assert.Nil(t, settings.ClaudeCacheTokenMultiplier)
		assert.Equal(t, 1.0, settings.GetClaudeCacheTokenMultiplier())
		require.NoError(t, settings.ValidateClaudeCacheTokenMultiplier())
		encoded, err := common.Marshal(settings)
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "claude_cache_token_multiplier")
	}
	for _, multiplier := range []float64{0.5, 1, 1.2, 100} {
		settings := ChannelSettings{ClaudeCacheTokenMultiplier: &multiplier, Proxy: "http://localhost:8888", ThinkingToContent: true}
		require.NoError(t, settings.ValidateClaudeCacheTokenMultiplier())
		encoded, err := common.Marshal(settings)
		require.NoError(t, err)
		var restored ChannelSettings
		require.NoError(t, common.Unmarshal(encoded, &restored))
		assert.Equal(t, multiplier, restored.GetClaudeCacheTokenMultiplier())
		assert.Equal(t, settings.Proxy, restored.Proxy)
		assert.True(t, restored.ThinkingToContent)
	}
}

func TestClaudeCacheTokenMultiplierRejectsInvalidValues(t *testing.T) {
	for _, multiplier := range []float64{0, -1, 100.01, math.NaN(), math.Inf(1), math.Inf(-1)} {
		settings := ChannelSettings{ClaudeCacheTokenMultiplier: &multiplier}
		assert.Error(t, settings.ValidateClaudeCacheTokenMultiplier())
		assert.Equal(t, 1.0, settings.GetClaudeCacheTokenMultiplier(), "invalid legacy settings cannot propagate a nonfinite multiplier")
	}
}

func TestClaudeInputOutputTokenMultiplierDefaultsRoundTripAndRejectsInvalidValues(t *testing.T) {
	for _, raw := range []string{`{}`, `{"claude_input_output_token_multiplier":null}`, `{"claude_input_output_token_multiplier":1}`, `{"claude_input_output_token_multiplier":1.5}`, `{"claude_input_output_token_multiplier":100}`} {
		var settings ChannelSettings
		require.NoError(t, common.UnmarshalJsonStr(raw, &settings))
		require.NoError(t, settings.ValidateClaudeInputOutputTokenMultiplier())
		assert.Greater(t, settings.GetClaudeInputOutputTokenMultiplier(), 0.0)
	}
	for _, raw := range []string{`{"claude_input_output_token_multiplier":0}`, `{"claude_input_output_token_multiplier":-1}`, `{"claude_input_output_token_multiplier":101}`, `{"claude_input_output_token_multiplier":"1.5"}`, `{"claude_input_output_token_multiplier":1e309}`} {
		var settings ChannelSettings
		err := common.UnmarshalJsonStr(raw, &settings)
		if err == nil {
			assert.Error(t, settings.ValidateClaudeInputOutputTokenMultiplier(), raw)
		}
		assert.Equal(t, 1.0, settings.GetClaudeInputOutputTokenMultiplier())
	}
}
