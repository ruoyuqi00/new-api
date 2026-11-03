package controller

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUpdateOptionValidatesModelSettingsBeforeMutation(t *testing.T) {
	previousGinMode := gin.Mode()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedisEnabled := common.RedisEnabled
	previousOptions := common.OptionMap
	claude := config.GlobalConfig.Get("claude").(*model_setting.ClaudeSettings)
	gemini := model_setting.GetGeminiSettings()
	previousClaude, previousGemini := claude.DefaultMaxTokens, gemini.SafetySettings
	t.Cleanup(func() {
		gin.SetMode(previousGinMode)
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.RedisEnabled = previousRedisEnabled
		common.OptionMap = previousOptions
		claude.DefaultMaxTokens, gemini.SafetySettings = previousClaude, previousGemini
	})

	gin.SetMode(gin.TestMode)
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.OptionMap = make(map[string]string)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	model.DB, model.LOG_DB = db, db
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.User{}, &model.Log{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "model-settings-admin"}).Error)

	for _, test := range []struct {
		key     string
		valid   []string
		invalid []string
	}{
		{
			key: "gemini.safety_settings",
			valid: []string{
				`{"default":"BLOCK_MEDIUM_AND_ABOVE","HARM_CATEGORY_HATE_SPEECH":"BLOCK_ONLY_HIGH"}`,
				`{"default":"OFF","a":"BLOCK_NONE","b":"BLOCK_ONLY_HIGH","c":"BLOCK_MEDIUM_AND_ABOVE","d":"BLOCK_LOW_AND_ABOVE","e":"HARM_BLOCK_THRESHOLD_UNSPECIFIED","f":""}`,
				`{"default":""}`,
				`{}`,
			},
			invalid: []string{`{"default":`, `[]`, `null`, `"OFF"`, `{"default":"INVALID"}`, `{"default":3}`, `{"default":null}`},
		},
		{
			key: "claude.default_max_tokens",
			valid: []string{
				`{"default":4096,"claude-test":0}`,
				`{"default":0}`,
				`{}`,
			},
			invalid: []string{`{"default":`, `[]`, `null`, `{"default":-1}`, `{"default":1.5}`, `{"default":"8192"}`, `{"default":null}`},
		},
	} {
		t.Run(test.key, func(t *testing.T) {
			for _, value := range test.invalid {
				t.Run("reject "+value, func(t *testing.T) {
					seed := test.valid[0]
					require.NoError(t, model.UpdateOption(test.key, seed))
					previousClaude := maps.Clone(claude.DefaultMaxTokens)
					previousGemini := maps.Clone(gemini.SafetySettings)
					body, err := common.Marshal(OptionUpdateRequest{Key: test.key, Value: value})
					require.NoError(t, err)
					recorder := httptest.NewRecorder()
					context, _ := gin.CreateTestContext(recorder)
					context.Request = httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(body))
					context.Set("id", 1)

					UpdateOption(context)

					assert.Equal(t, http.StatusOK, recorder.Code)
					var response map[string]any
					require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
					assert.Equal(t, false, response["success"])
					assert.NotEmpty(t, response["message"])
					assert.Len(t, response, 2)
					var persisted model.Option
					require.NoError(t, db.Where(&model.Option{Key: test.key}).First(&persisted).Error)
					assert.Equal(t, seed, persisted.Value)
					assert.Equal(t, seed, common.OptionMap[test.key])
					assert.Equal(t, previousClaude, claude.DefaultMaxTokens)
					assert.Equal(t, previousGemini, gemini.SafetySettings)
				})
			}
			for _, value := range test.valid {
				t.Run("accept "+value, func(t *testing.T) {
					body, err := common.Marshal(OptionUpdateRequest{Key: test.key, Value: value})
					require.NoError(t, err)
					recorder := httptest.NewRecorder()
					context, _ := gin.CreateTestContext(recorder)
					context.Request = httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(body))
					context.Set("id", 1)

					UpdateOption(context)

					assert.Equal(t, http.StatusOK, recorder.Code)
					assert.JSONEq(t, `{"success":true,"message":""}`, recorder.Body.String())
					var persisted model.Option
					require.NoError(t, db.Where(&model.Option{Key: test.key}).First(&persisted).Error)
					assert.Equal(t, value, persisted.Value)
					assert.Equal(t, value, common.OptionMap[test.key])
					if test.key == "claude.default_max_tokens" {
						var expected map[string]int
						require.NoError(t, common.UnmarshalJsonStr(value, &expected))
						assert.Equal(t, expected, claude.DefaultMaxTokens)
					} else {
						var expected map[string]string
						require.NoError(t, common.UnmarshalJsonStr(value, &expected))
						assert.Equal(t, expected, gemini.SafetySettings)
					}
				})
			}
		})
	}
}
