package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupMetadataSeparatesModelFamilyFromCompatibleProtocol(t *testing.T) {
	metadata := BuildGroupProtocolMetadata([]model.AbilityWithChannel{
		{Ability: model.Ability{Group: "claude", Model: "claude-sonnet-5-5"}, ChannelType: constant.ChannelTypeAnthropic},
		{Ability: model.Ability{Group: "gemini", Model: "gemini-4-argon"}, ChannelType: constant.ChannelTypeGemini},
		{Ability: model.Ability{Group: "gpt", Model: "codex-auto-review"}, ChannelType: constant.ChannelTypeOpenAI},
		{Ability: model.Ability{Group: "mixed", Model: "gpt-6.1-sol"}, ChannelType: constant.ChannelTypeOpenAI},
		{Ability: model.Ability{Group: "mixed", Model: "a/claude-opus-5-5"}, ChannelType: constant.ChannelTypeOpenAI},
		{Ability: model.Ability{Group: "mixed", Model: "deepseek-v4-flash"}, ChannelType: constant.ChannelTypeOpenAI},
		{Ability: model.Ability{Group: "image", Model: "gpt-image-2.5"}, ChannelType: constant.ChannelTypeOpenAI},
	})
	for group, want := range map[string][]string{
		"claude": {"claude"}, "gemini": {"gemini"}, "gpt": {"gpt"},
		"mixed": {"gpt", "claude", "other"}, "image": {"image"},
	} {
		t.Run(group, func(t *testing.T) {
			encoded, err := common.Marshal(metadata[group])
			require.NoError(t, err)
			var payload map[string][]string
			require.NoError(t, common.Unmarshal(encoded, &payload))
			assert.Equal(t, want, payload["model_families"])
		})
	}
	assert.Contains(t, metadata["claude"].Protocols, "openai")
	assert.Contains(t, metadata["gemini"].Protocols, "openai")
}

func TestGroupMetadataRecognizesProviderModelIdentifiers(t *testing.T) {
	for _, test := range []struct {
		model       string
		channelType int
		family      string
	}{
		{"us.anthropic.claude-sonnet-4-20250514-v1:0", constant.ChannelTypeAws, "claude"},
		{"eu.anthropic.claude-opus-4-20250514-v1:0", constant.ChannelTypeAws, "claude"},
		{"global.anthropic.claude-sonnet-4-5-20250929-v1:0", constant.ChannelTypeAws, "claude"},
		{"gemini-2.5-flash-image", constant.ChannelTypeGemini, "image"},
		{"gemini-3-pro-image-preview", constant.ChannelTypeGemini, "image"},
		{"gemini-3.1-flash-image-preview", constant.ChannelTypeGemini, "image"},
	} {
		t.Run(test.model, func(t *testing.T) {
			metadata := BuildGroupProtocolMetadata([]model.AbilityWithChannel{
				{Ability: model.Ability{Group: "models", Model: test.model}, ChannelType: test.channelType},
			})["models"]
			assert.Equal(t, []string{test.family}, metadata.ModelFamilies)
			if test.channelType == constant.ChannelTypeGemini {
				assert.Contains(t, metadata.Protocols, "gemini")
				assert.NotContains(t, metadata.EndpointPaths, "/v1/images/generations")
			}
		})
	}
}

func TestBuildGroupProtocolMetadataUsesActiveChannelCapabilities(t *testing.T) {
	advancedSettings, err := common.Marshal(dto.ChannelOtherSettings{
		AdvancedCustom: &dto.AdvancedCustomConfig{
			Routes: []dto.AdvancedCustomRoute{
				{IncomingPath: "/v1/messages"},
				{IncomingPath: "/v1/chat/completions"},
			},
		},
	})
	require.NoError(t, err)

	metadata := BuildGroupProtocolMetadata([]model.AbilityWithChannel{
		{
			Ability:         model.Ability{Group: "multi", Model: "claude-sonnet-4", ChannelId: 101},
			ChannelType:     constant.ChannelTypeAdvancedCustom,
			ChannelSettings: string(advancedSettings),
		},
		{
			Ability:     model.Ability{Group: "multi", Model: "gemini-2.5-pro", ChannelId: 102},
			ChannelType: constant.ChannelTypeGemini,
		},
		{
			Ability:     model.Ability{Group: "multi", Model: "gpt-image-1", ChannelId: 103},
			ChannelType: constant.ChannelTypeOpenAI,
		},
		{
			Ability:         model.Ability{Group: "multi", Model: "o3", ChannelId: 101},
			ChannelType:     constant.ChannelTypeAdvancedCustom,
			ChannelSettings: string(advancedSettings),
		},
	})

	require.Equal(t,
		[]string{"openai", "claude", "gemini", "image"},
		metadata["multi"].Protocols,
	)
	require.Equal(t,
		[]string{
			"/v1/chat/completions",
			"/v1/messages",
			"/v1beta/models/{model}:generateContent",
			"/v1/images/generations",
		},
		metadata["multi"].EndpointPaths,
	)
	assert.Equal(t, []string{"gpt", "claude", "gemini", "image"}, metadata["multi"].ModelFamilies)
}

func TestBuildGroupProtocolMetadataClassifiesVideoModels(t *testing.T) {
	metadata := BuildGroupProtocolMetadata([]model.AbilityWithChannel{
		{
			Ability:     model.Ability{Group: "video", Model: "wan2.7-t2v"},
			ChannelType: constant.ChannelTypeAli,
		},
		{
			Ability:     model.Ability{Group: "video", Model: "sora-2"},
			ChannelType: constant.ChannelTypeSora,
		},
	})

	require.Equal(t, []string{"video"}, metadata["video"].Protocols)
	require.Equal(t, []string{"/v1/videos"}, metadata["video"].EndpointPaths)
	assert.Equal(t, []string{"video"}, metadata["video"].ModelFamilies)
}

func TestBuildGroupProtocolMetadataClassifiesImageModelsWithoutChangingGlobalPricing(t *testing.T) {
	metadata := BuildGroupProtocolMetadata([]model.AbilityWithChannel{
		{
			Ability:     model.Ability{Group: "image", Model: "grok-imagine-image"},
			ChannelType: constant.ChannelTypeXai,
		},
		{
			Ability:     model.Ability{Group: "image", Model: "jimeng_high_aes_general_v21_L"},
			ChannelType: constant.ChannelTypeJimeng,
		},
		{
			Ability:     model.Ability{Group: "image", Model: "doubao-seedream-4-5-251128"},
			ChannelType: constant.ChannelTypeVolcEngine,
		},
	})

	require.Contains(t, metadata["image"].Protocols, "image")
	require.Contains(t, metadata["image"].EndpointPaths, "/v1/images/generations")
}

func TestMergeGroupProtocolMetadataKeepsStableProtocolOrder(t *testing.T) {
	metadata := map[string]GroupProtocolMetadata{
		"claude": {
			Protocols:     []string{"claude", "openai"},
			EndpointPaths: []string{"/v1/messages", "/v1/chat/completions"},
			ModelFamilies: []string{"claude"},
		},
		"media": {
			Protocols:     []string{"image", "video"},
			EndpointPaths: []string{"/v1/images/generations", "/v1/videos"},
			ModelFamilies: []string{"image", "video"},
		},
	}

	merged := MergeGroupProtocolMetadata([]string{"media", "missing", "claude"}, metadata)

	require.Equal(t, []string{"openai", "claude", "image", "video"}, merged.Protocols)
	require.Equal(t,
		[]string{
			"/v1/chat/completions",
			"/v1/messages",
			"/v1/images/generations",
			"/v1/videos",
		},
		merged.EndpointPaths,
	)
	assert.Equal(t, []string{"claude", "image", "video"}, merged.ModelFamilies)
}
