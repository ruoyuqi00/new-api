package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelSettingsValidateClaudeCacheTokenMultiplier(t *testing.T) {
	for _, raw := range []string{`{}`, `{"claude_cache_token_multiplier":null}`, `{"claude_cache_token_multiplier":1}`, `{"claude_cache_token_multiplier":1.2}`, `{"claude_cache_token_multiplier":0.25}`, `{"claude_cache_token_multiplier":100}`} {
		channel := Channel{Setting: &raw}
		require.NoError(t, channel.ValidateSettings(), raw)
	}
	for _, raw := range []string{`{"claude_cache_token_multiplier":0}`, `{"claude_cache_token_multiplier":-1}`, `{"claude_cache_token_multiplier":101}`, `{"claude_cache_token_multiplier":"1.2"}`, `{"claude_cache_token_multiplier":true}`, `{"claude_cache_token_multiplier":[]}`, `{"claude_cache_token_multiplier":1e309}`, `{"claude_cache_token_multiplier":NaN}`} {
		channel := Channel{Setting: &raw}
		assert.Error(t, channel.ValidateSettings(), raw)
	}
}

func TestChannelCacheMultiplierRejectsInvalidPersistence(t *testing.T) {
	db := setupGroupCatalogModelTestDB(t)
	valid := `{"claude_cache_token_multiplier":1.2,"claude_input_output_token_multiplier":1.5,"force_format":true,"future_option":{"keep":true}}`
	channel := Channel{Name: "cache-multiplier", Key: "fixture", Group: "default", Models: "claude-test", Setting: &valid}
	require.NoError(t, channel.Insert())
	invalid := `{"claude_cache_token_multiplier":0}`
	channel.Setting = &invalid
	assert.Error(t, channel.Update())
	assert.Error(t, channel.Save())
	assert.Error(t, channel.SaveWithoutKey())
	var persisted Channel
	require.NoError(t, db.First(&persisted, channel.Id).Error)
	require.NotNil(t, persisted.Setting)
	assert.JSONEq(t, valid, *persisted.Setting)
	assert.Equal(t, 1.2, persisted.GetSetting().GetClaudeCacheTokenMultiplier())
	assert.Equal(t, 1.5, persisted.GetSetting().GetClaudeInputOutputTokenMultiplier())
	assert.True(t, persisted.GetSetting().ForceFormat)
	assert.Error(t, (&Channel{Name: "bad-single", Key: "fixture", Setting: &invalid}).Insert())
	assert.Error(t, BatchInsertChannels([]Channel{{Name: "bad-batch", Key: "fixture", Setting: &invalid}}))
	var count int64
	require.NoError(t, db.Model(&Channel{}).Where("name IN ?", []string{"bad-single", "bad-batch"}).Count(&count).Error)
	assert.Zero(t, count)

	patch := Channel{Id: channel.Id, Name: "unrelated edit"}
	require.NoError(t, patch.Update())
	require.NoError(t, db.First(&persisted, channel.Id).Error)
	assert.JSONEq(t, valid, *persisted.Setting)
	assert.Equal(t, "unrelated edit", persisted.Name)

	reset := `{"claude_cache_token_multiplier":1,"force_format":true,"future_option":{"keep":true}}`
	persisted.Setting = common.GetPointer(reset)
	require.NoError(t, persisted.Update())
	require.NoError(t, db.First(&persisted, channel.Id).Error)
	assert.Equal(t, 1.0, persisted.GetSetting().GetClaudeCacheTokenMultiplier())
}

func TestChannelStatusUpdatePreservesLegacySettingsWithoutCacheMultiplier(t *testing.T) {
	db := setupGroupCatalogModelTestDB(t)
	resetChannelPoolSelectionCacheForTest(t)
	require.NoError(t, db.AutoMigrate(&AccountPool{}, &ChannelAccountPoolBinding{}, &ProviderAccount{}))
	legacySetting := `{"proxy":"not-a-valid-proxy","force_format":"legacy-value"}`
	channel := Channel{Name: "legacy-runtime-status", Key: "fixture-key", Models: "claude-test", Group: "default", Status: common.ChannelStatusEnabled,
		Setting: &legacySetting, OtherSettings: `{"image_dimension_support":"legacy-shape"}`}
	// Existing installations may contain settings rejected by today's admin
	// editor. Runtime status changes must still update both cache and storage.
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	InitChannelCache()

	assert.True(t, UpdateChannelStatus(channel.Id, "", common.ChannelStatusManuallyDisabled, "fixture disable"))
	var stored Channel
	require.NoError(t, db.First(&stored, channel.Id).Error)
	assert.Equal(t, common.ChannelStatusManuallyDisabled, stored.Status)
	assert.Equal(t, "fixture-key", stored.Key)
	assert.Equal(t, legacySetting, *stored.Setting)
	assert.Equal(t, channel.OtherSettings, stored.OtherSettings)
	cached, err := CacheGetChannel(channel.Id)
	require.NoError(t, err)
	assert.Equal(t, stored.Status, cached.Status)
	var ability Ability
	require.NoError(t, db.Where("channel_id = ?", channel.Id).First(&ability).Error)
	assert.False(t, ability.Enabled)
}

func TestChannelCacheMultiplierPersistenceMatchesSettingsDecoder(t *testing.T) {
	db := setupGroupCatalogModelTestDB(t)
	const valid = `{"claude_cache_token_multiplier":1.2}`
	channel := Channel{Name: "decoder-contract", Key: "fixture-key", Setting: common.GetPointer(valid)}
	require.NoError(t, db.Create(&channel).Error)
	for _, raw := range []string{`{"CLAUDE_CACHE_TOKEN_MULTIPLIER":0}`, `{"claude_cache_token_multiplier":1.2,"claude_cache_token_multiplier":0}`} {
		channel.Setting = &raw
		assert.Error(t, channel.SaveWithoutKey(), raw)
		var stored Channel
		require.NoError(t, db.First(&stored, channel.Id).Error)
		assert.Equal(t, valid, *stored.Setting)
	}
}
