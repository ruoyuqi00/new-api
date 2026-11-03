package model

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupModelSettingOptionTest(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB := DB
	previousOptions := common.OptionMap
	claude := config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings)
	gemini := model_setting.GetGeminiSettings()
	previousClaude, previousGemini := claude.DefaultMaxTokens, gemini.SafetySettings
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Option{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	DB = db
	common.OptionMapRWMutex.Lock()
	common.OptionMap = make(map[string]string)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		DB = previousDB
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
		claude.DefaultMaxTokens, gemini.SafetySettings = previousClaude, previousGemini
		require.NoError(t, sqlDB.Close())
	})
	return db
}

func TestUpdateOptionModelSettingsValidatesBeforePersistence(t *testing.T) {
	for _, test := range []struct {
		key     string
		valid   string
		invalid string
	}{
		{"gemini.safety_settings", `{"default":"BLOCK_MEDIUM_AND_ABOVE","HARM_CATEGORY_HATE_SPEECH":""}`, `{"default":"INVALID"}`},
		{"claude.default_max_tokens", `{"default":4096,"claude-zero":0}`, `{"default":-1}`},
	} {
		t.Run(test.key, func(t *testing.T) {
			db := setupModelSettingOptionTest(t)
			require.NoError(t, UpdateOption(test.key, test.valid))
			previousOptions := maps.Clone(common.OptionMap)
			previousClaude := maps.Clone(config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings).DefaultMaxTokens)
			previousGemini := maps.Clone(model_setting.GetGeminiSettings().SafetySettings)

			assert.Error(t, UpdateOption(test.key, test.invalid))

			var persisted Option
			require.NoError(t, db.Where(&Option{Key: test.key}).First(&persisted).Error)
			assert.Equal(t, test.valid, persisted.Value)
			assert.Equal(t, previousOptions, common.OptionMap)
			assert.Equal(t, previousClaude, config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings).DefaultMaxTokens)
			assert.Equal(t, previousGemini, model_setting.GetGeminiSettings().SafetySettings)
		})
	}
}

func TestUpdateOptionsBulkModelSettingsRejectsInvalidBatchAtomically(t *testing.T) {
	for _, invalidKey := range []string{"gemini.safety_settings", "claude.default_max_tokens"} {
		t.Run(invalidKey, func(t *testing.T) {
			db := setupModelSettingOptionTest(t)
			seed := map[string]string{
				"gemini.safety_settings":    `{"default":"BLOCK_MEDIUM_AND_ABOVE"}`,
				"claude.default_max_tokens": `{"default":4096,"claude-zero":0}`,
			}
			require.NoError(t, UpdateOptionsBulk(seed))
			previousClaude := maps.Clone(config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings).DefaultMaxTokens)
			previousGemini := maps.Clone(model_setting.GetGeminiSettings().SafetySettings)
			batch := map[string]string{
				"gemini.safety_settings":        `{"default":"BLOCK_ONLY_HIGH"}`,
				"claude.default_max_tokens":     `{"default":2048}`,
				"ModelSettingsRegressionMarker": "must not write",
			}
			if invalidKey == "gemini.safety_settings" {
				batch[invalidKey] = `{"default":"INVALID"}`
			} else {
				batch[invalidKey] = `{"default":-1}`
			}

			assert.Error(t, UpdateOptionsBulk(batch))

			for key, value := range seed {
				var persisted Option
				require.NoError(t, db.Where(&Option{Key: key}).First(&persisted).Error)
				assert.Equal(t, value, persisted.Value)
			}
			var count int64
			require.NoError(t, db.Model(&Option{}).Where(&Option{Key: "ModelSettingsRegressionMarker"}).Count(&count).Error)
			assert.Zero(t, count)
			assert.Equal(t, seed, common.OptionMap)
			assert.Equal(t, previousClaude, config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings).DefaultMaxTokens)
			assert.Equal(t, previousGemini, model_setting.GetGeminiSettings().SafetySettings)
		})
	}
}

func TestReloadOptionsRejectsInvalidModelSettingsWithoutRuntimeMutation(t *testing.T) {
	db := setupModelSettingOptionTest(t)
	seed := map[string]string{
		"gemini.safety_settings":    `{"default":"BLOCK_MEDIUM_AND_ABOVE"}`,
		"claude.default_max_tokens": `{"default":4096,"claude-zero":0}`,
	}
	require.NoError(t, UpdateOptionsBulk(seed))
	previousClaude := maps.Clone(config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings).DefaultMaxTokens)
	previousGemini := maps.Clone(model_setting.GetGeminiSettings().SafetySettings)
	for key, value := range map[string]string{
		"gemini.safety_settings":    `{"default":"INVALID"}`,
		"claude.default_max_tokens": `{"default":-1}`,
	} {
		require.NoError(t, db.Model(&Option{}).Where(&Option{Key: key}).Update("value", value).Error)
	}
	require.NoError(t, db.Create(&Option{Key: "ModelSettingsReloadMarker", Value: "loaded"}).Error)

	loadOptionsFromDatabase()

	assert.Equal(t, seed["gemini.safety_settings"], common.OptionMap["gemini.safety_settings"])
	assert.Equal(t, seed["claude.default_max_tokens"], common.OptionMap["claude.default_max_tokens"])
	assert.Equal(t, "loaded", common.OptionMap["ModelSettingsReloadMarker"], "invalid model settings must not prevent other options from loading")
	assert.Equal(t, previousClaude, config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings).DefaultMaxTokens)
	assert.Equal(t, previousGemini, model_setting.GetGeminiSettings().SafetySettings)
}
