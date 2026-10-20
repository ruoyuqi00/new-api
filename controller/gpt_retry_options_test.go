package controller

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPTRetryOptionsRejectInvalidValuesBeforePersistence(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	previousOptions := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = previousOptions })
	saved := make(map[string]string)
	for key, value := range config.GlobalConfig.ExportAllConfigs() {
		if strings.HasPrefix(key, "gpt_retry_setting.") {
			saved[key] = value
		}
	}
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	for _, test := range []struct {
		key     string
		valid   string
		invalid []string
	}{
		{key: "gpt_retry_setting.max_retries", valid: "0", invalid: []string{"-1", "11", "2.5", "", "abc"}},
		{key: "gpt_retry_setting.retry_window_seconds", valid: "120", invalid: []string{"0", "-1", "601", "1.5", "", "NaN"}},
	} {
		require.NoError(t, model.UpdateOption(test.key, test.valid))
		for _, value := range test.invalid {
			assert.Error(t, model.UpdateOption(test.key, value), "%s=%q", test.key, value)
			var persisted model.Option
			require.NoError(t, db.Where("key = ?", test.key).First(&persisted).Error)
			assert.Equal(t, test.valid, persisted.Value)
		}
		assert.Error(t, model.UpdateOptionsBulk(map[string]string{test.key: "-1", "SystemName": "must-not-write"}))
		var count int64
		require.NoError(t, db.Model(&model.Option{}).Where("key = ?", "SystemName").Count(&count).Error)
		assert.Zero(t, count)
	}
}
