package common

import (
	"testing"

	common2 "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParamOverrideSynchronizesFinalProtocolReasoningEffort(t *testing.T) {
	tests := []struct {
		name     string
		format   types.RelayFormat
		body     string
		override string
		wantBody string
		want     string
	}{
		{
			name: "responses legacy object", format: types.RelayFormatOpenAIResponses,
			body:     `{"reasoning":{"effort":"low"}}`,
			override: `{"reasoning":{"effort":"xhigh"}}`,
			wantBody: `{"reasoning":{"effort":"xhigh"}}`, want: "xhigh",
		},
		{
			name: "chat final operation wins", format: types.RelayFormatOpenAI,
			body:     `{"reasoning_effort":"low"}`,
			override: `{"reasoning_effort":"medium","operations":[{"mode":"set","path":"reasoning_effort","value":"high"}]}`,
			wantBody: `{"reasoning_effort":"high"}`, want: "high",
		},
		{
			name: "openrouter nested effort", format: types.RelayFormatOpenAI,
			body:     `{"reasoning":{"enabled":true,"effort":"low"}}`,
			override: `{"operations":[{"mode":"set","path":"reasoning.effort","value":"medium"}]}`,
			wantBody: `{"reasoning":{"enabled":true,"effort":"medium"}}`, want: "medium",
		},
		{
			name: "openrouter explicit false", format: types.RelayFormatOpenAI,
			body:     `{"reasoning":{"enabled":true,"effort":"high"}}`,
			override: `{"operations":[{"mode":"set","path":"reasoning.enabled","value":false}]}`,
			wantBody: `{"reasoning":{"enabled":false,"effort":"high"}}`, want: "none",
		},
		{
			name: "openrouter zero budget", format: types.RelayFormatOpenAI,
			body:     `{"reasoning":{"enabled":true,"max_tokens":4096}}`,
			override: `{"operations":[{"mode":"set","path":"reasoning.max_tokens","value":0}]}`,
			wantBody: `{"reasoning":{"enabled":true,"max_tokens":0}}`, want: "none",
		},
		{
			name: "claude output effort", format: types.RelayFormatClaude,
			body:     `{"output_config":{"effort":"low"}}`,
			override: `{"operations":[{"mode":"set","path":"output_config.effort","value":"max"}]}`,
			wantBody: `{"output_config":{"effort":"max"}}`, want: "max",
		},
		{
			name: "claude disabled", format: types.RelayFormatClaude,
			body:     `{"thinking":{"type":"enabled","budget_tokens":4096}}`,
			override: `{"thinking":{"type":"disabled"}}`,
			wantBody: `{"thinking":{"type":"disabled"}}`, want: "none",
		},
		{
			name: "gemini camel level", format: types.RelayFormatGemini,
			body:     `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"low"}}}`,
			override: `{"operations":[{"mode":"set","path":"generationConfig.thinkingConfig.thinkingLevel","value":"high"}]}`,
			wantBody: `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`, want: "high",
		},
		{
			name: "gemini snake level", format: types.RelayFormatGemini,
			body:     `{"generation_config":{"thinking_config":{"thinking_level":"low"}}}`,
			override: `{"operations":[{"mode":"set","path":"generation_config.thinking_config.thinking_level","value":"medium"}]}`,
			wantBody: `{"generation_config":{"thinking_config":{"thinking_level":"medium"}}}`, want: "medium",
		},
		{
			name: "gemini zero budget", format: types.RelayFormatGemini,
			body:     `{"generationConfig":{"thinkingConfig":{"thinkingBudget":4096}}}`,
			override: `{"operations":[{"mode":"set","path":"generationConfig.thinkingConfig.thinkingBudget","value":0}]}`,
			wantBody: `{"generationConfig":{"thinkingConfig":{"thinkingBudget":0}}}`, want: "none",
		},
		{
			name: "gemini snake zero budget", format: types.RelayFormatGemini,
			body:     `{"generation_config":{"thinking_config":{"thinking_budget":4096}}}`,
			override: `{"operations":[{"mode":"set","path":"generation_config.thinking_config.thinking_budget","value":0}]}`,
			wantBody: `{"generation_config":{"thinking_config":{"thinking_budget":0}}}`, want: "none",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var override map[string]interface{}
			require.NoError(t, common2.Unmarshal([]byte(test.override), &override))
			info := &RelayInfo{
				RelayFormat: types.RelayFormatOpenAI, FinalRequestRelayFormat: test.format,
				ReasoningEffort: "initial", ChannelMeta: &ChannelMeta{ParamOverride: override},
			}
			out, err := ApplyParamOverrideWithRelayInfo([]byte(test.body), info)
			require.NoError(t, err)
			assert.JSONEq(t, test.wantBody, string(out))
			assert.Equal(t, test.want, info.ReasoningEffort)
		})
	}
}

func TestParamOverrideGeminiThinkingAliases(t *testing.T) {
	for _, generationKey := range []string{"generationConfig", "generation_config"} {
		for _, thinkingKey := range []string{"thinkingConfig", "thinking_config"} {
			for _, test := range []struct {
				key      string
				original any
				value    any
				want     string
			}{
				{"thinkingLevel", "low", "high", "high"},
				{"thinking_level", "low", "high", "high"},
				{"thinkingBudget", 4096, 0, "none"},
				{"thinking_budget", 4096, 0, "none"},
			} {
				t.Run(generationKey+"."+thinkingKey+"."+test.key, func(t *testing.T) {
					body, err := common2.Marshal(map[string]any{
						generationKey: map[string]any{thinkingKey: map[string]any{test.key: test.original}},
					})
					require.NoError(t, err)
					info := &RelayInfo{
						RelayFormat: types.RelayFormatGemini, ReasoningEffort: "low",
						ChannelMeta: &ChannelMeta{ParamOverride: map[string]any{
							generationKey: map[string]any{thinkingKey: map[string]any{test.key: test.value}},
						}},
					}
					_, err = ApplyParamOverrideWithRelayInfo(body, info)
					require.NoError(t, err)
					assert.Equal(t, test.want, info.ReasoningEffort)
				})
			}
		}
	}
}

func TestParamOverrideClearsRemovedOrInvalidReasoningEffort(t *testing.T) {
	tests := []struct {
		name     string
		format   types.RelayFormat
		body     string
		override string
	}{
		{"delete responses effort", types.RelayFormatOpenAIResponses, `{"reasoning":{"effort":"high"}}`, `{"operations":[{"mode":"delete","path":"reasoning.effort"}]}`},
		{"replace responses parent", types.RelayFormatOpenAIResponses, `{"reasoning":{"effort":"high"}}`, `{"reasoning":null}`},
		{"invalid chat scalar", types.RelayFormatOpenAI, `{"reasoning_effort":"high"}`, `{"reasoning_effort":false}`},
		{"null chat scalar", types.RelayFormatOpenAI, `{"reasoning_effort":"high"}`, `{"reasoning_effort":null}`},
		{"empty chat scalar", types.RelayFormatOpenAI, `{"reasoning_effort":"high"}`, `{"reasoning_effort":""}`},
		{"invalid nested effort", types.RelayFormatOpenAI, `{"reasoning":{"effort":"high"}}`, `{"reasoning":{"effort":42}}`},
		{"invalid openrouter flag", types.RelayFormatOpenAI, `{"reasoning":{"enabled":true}}`, `{"reasoning":{"enabled":"false"}}`},
		{"invalid claude effort", types.RelayFormatClaude, `{"output_config":{"effort":"high"}}`, `{"output_config":{"effort":true}}`},
		{"delete claude budget", types.RelayFormatClaude, `{"thinking":{"type":"enabled","budget_tokens":4096}}`, `{"operations":[{"mode":"delete","path":"thinking"}]}`},
		{"delete claude budget leaves enabled", types.RelayFormatClaude, `{"thinking":{"type":"enabled","budget_tokens":4096}}`, `{"operations":[{"mode":"delete","path":"thinking.budget_tokens"}]}`},
		{"delete openrouter budget leaves enabled", types.RelayFormatOpenAI, `{"reasoning":{"enabled":true,"max_tokens":4096}}`, `{"operations":[{"mode":"delete","path":"reasoning.max_tokens"}]}`},
		{"invalid gemini budget", types.RelayFormatGemini, `{"generationConfig":{"thinkingConfig":{"thinkingBudget":4096}}}`, `{"operations":[{"mode":"set","path":"generationConfig.thinkingConfig.thinkingBudget","value":"0"}]}`},
		{"false gemini budget", types.RelayFormatGemini, `{"generationConfig":{"thinkingConfig":{"thinkingBudget":4096}}}`, `{"operations":[{"mode":"set","path":"generationConfig.thinkingConfig.thinkingBudget","value":false}]}`},
		{"null claude budget", types.RelayFormatClaude, `{"thinking":{"type":"enabled","budget_tokens":4096}}`, `{"operations":[{"mode":"set","path":"thinking.budget_tokens","value":null}]}`},
		{"delete gemini level", types.RelayFormatGemini, `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`, `{"operations":[{"mode":"delete","path":"generationConfig.thinkingConfig"}]}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var override map[string]interface{}
			require.NoError(t, common2.Unmarshal([]byte(test.override), &override))
			info := &RelayInfo{RelayFormat: test.format, ReasoningEffort: "high", ChannelMeta: &ChannelMeta{ParamOverride: override}}
			_, err := ApplyParamOverrideWithRelayInfo([]byte(test.body), info)
			require.NoError(t, err)
			assert.Empty(t, info.ReasoningEffort)
		})
	}
}

func TestParamOverridePreservesConverterReasoningWithoutExplicitEffort(t *testing.T) {
	tests := []struct {
		name   string
		format types.RelayFormat
		body   string
	}{
		{"responses without reasoning", types.RelayFormatOpenAIResponses, `{"model":"converted"}`},
		{"claude budget", types.RelayFormatClaude, `{"thinking":{"type":"enabled","budget_tokens":4096}}`},
		{"gemini budget", types.RelayFormatGemini, `{"generationConfig":{"thinkingConfig":{"thinkingBudget":4096}}}`},
		{"gemini dynamic budget", types.RelayFormatGemini, `{"generationConfig":{"thinkingConfig":{"thinkingBudget":-1}}}`},
		{"openrouter budget", types.RelayFormatOpenAI, `{"reasoning":{"enabled":true,"max_tokens":4096}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info := &RelayInfo{
				RelayFormat: test.format, ReasoningEffort: "medium",
				ChannelMeta: &ChannelMeta{ParamOverride: map[string]interface{}{"temperature": 0.2}},
			}
			_, err := ApplyParamOverrideWithRelayInfo([]byte(test.body), info)
			require.NoError(t, err)
			assert.Equal(t, "medium", info.ReasoningEffort)
		})
	}
}

func TestParamOverrideClearsConverterReasoningWhenBudgetChanges(t *testing.T) {
	for _, test := range []struct {
		name   string
		format types.RelayFormat
		body   string
		path   string
	}{
		{"claude", types.RelayFormatClaude, `{"thinking":{"type":"enabled","budget_tokens":2048}}`, "thinking.budget_tokens"},
		{"openrouter", types.RelayFormatOpenAI, `{"reasoning":{"enabled":true,"max_tokens":2048}}`, "reasoning.max_tokens"},
		{"gemini", types.RelayFormatGemini, `{"generationConfig":{"thinkingConfig":{"thinkingBudget":2048}}}`, "generationConfig.thinkingConfig.thinkingBudget"},
		{"gemini snake", types.RelayFormatGemini, `{"generation_config":{"thinking_config":{"thinking_budget":2048}}}`, "generation_config.thinking_config.thinking_budget"},
	} {
		t.Run(test.name, func(t *testing.T) {
			info := &RelayInfo{
				RelayFormat: test.format, ReasoningEffort: "medium",
				ChannelMeta: &ChannelMeta{ParamOverride: map[string]interface{}{
					"operations": []map[string]interface{}{{"mode": "set", "path": test.path, "value": 8192}},
				}},
			}
			_, err := ApplyParamOverrideWithRelayInfo([]byte(test.body), info)
			require.NoError(t, err)
			assert.Empty(t, info.ReasoningEffort)
		})
	}
}

func TestParamOverrideSynchronizesFinalClaudeThinkingType(t *testing.T) {
	for _, test := range []struct {
		name     string
		format   types.RelayFormat
		override string
		want     string
	}{
		{"disabled", types.RelayFormatClaude, `{"thinking":{"type":"disabled"}}`, "disabled"},
		{"deleted", types.RelayFormatClaude, `{"operations":[{"mode":"delete","path":"thinking"}]}`, ""},
		{"invalid type", types.RelayFormatClaude, `{"thinking":{"type":false}}`, ""},
		{"other protocol", types.RelayFormatOpenAI, `{"thinking":{"type":"disabled"}}`, "adaptive"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var override map[string]interface{}
			require.NoError(t, common2.Unmarshal([]byte(test.override), &override))
			info := &RelayInfo{
				RelayFormat: test.format, ReasoningEffort: "high", ClaudeThinkingType: "adaptive",
				ChannelMeta: &ChannelMeta{ParamOverride: override},
			}
			_, err := ApplyParamOverrideWithRelayInfo([]byte(`{"thinking":{"type":"adaptive"}}`), info)
			require.NoError(t, err)
			assert.Equal(t, test.want, info.ClaudeThinkingType)
		})
	}
}

func TestParamOverrideReasoningAuditKeepsRuntimeHeaders(t *testing.T) {
	originalDebug := common2.DebugEnabled
	common2.DebugEnabled = false
	t.Cleanup(func() { common2.DebugEnabled = originalDebug })
	info := &RelayInfo{
		RelayFormat: types.RelayFormatOpenAIResponses, ReasoningEffort: "low",
		ChannelMeta: &ChannelMeta{ParamOverride: map[string]interface{}{
			"operations": []map[string]interface{}{
				{"mode": "set", "path": "reasoning.effort", "value": "high"},
				{"mode": "set_header", "path": "X-Reasoning-Test", "value": "enabled"},
				{"mode": "set", "path": "temperature", "value": 0.2},
			},
		}},
	}
	out, err := ApplyParamOverrideWithRelayInfo([]byte(`{"reasoning":{"effort":"low"}}`), info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"reasoning":{"effort":"high"},"temperature":0.2}`, string(out))
	assert.Equal(t, "high", info.ReasoningEffort)
	assert.Equal(t, []string{"set reasoning.effort = high"}, info.ParamOverrideAudit)
	assert.Equal(t, "enabled", GetEffectiveHeaderOverride(info)["x-reasoning-test"])
}

func TestParamOverrideFailureDoesNotChangeReasoningMetadata(t *testing.T) {
	info := &RelayInfo{
		RelayFormat: types.RelayFormatOpenAI, ReasoningEffort: "low",
		ChannelMeta: &ChannelMeta{ParamOverride: map[string]interface{}{
			"operations": []map[string]interface{}{
				{"mode": "set", "path": "reasoning_effort", "value": "high"},
				{"mode": "return_error", "value": "blocked"},
			},
		}},
	}
	_, err := ApplyParamOverrideWithRelayInfo([]byte(`{"reasoning_effort":"low"}`), info)
	require.Error(t, err)
	assert.Equal(t, "low", info.ReasoningEffort)
}
