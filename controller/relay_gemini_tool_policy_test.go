package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeminiToolRoutingHonorsChannelPermissions(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	addChannel := func(group, settings string, priority int64) int {
		channel := model.Channel{
			Name: "Gemini tool fixture", Type: constant.ChannelTypeGemini, Group: group,
			Models: "gemini-example-c", Status: common.ChannelStatusEnabled, Priority: &priority,
			Key: "fixture", OtherSettings: settings,
		}
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
		return channel.Id
	}
	ordinary := addChannel("default", "", 10)
	search := addChannel("default", `{"gemini_google_search":true}`, 5)
	all := addChannel("default", `{"gemini_google_search":true,"gemini_google_maps":true,"gemini_file_search_stores":["fileSearchStores/team"]}`, 1)
	addChannel("private", `{"gemini_file_search_stores":["fileSearchStores/private"]}`, 20)

	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		if pin := c.GetHeader("X-Fixture-Channel"); pin != "" {
			common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, pin)
		}
		c.Next()
	})
	const native = "/v1beta/models/gemini-example-c:generateContent"
	const streaming = "/v1/models/gemini-example-c:streamGenerateContent"
	const interactions = "/v1beta/interactions"
	const chat = "/v1/chat/completions"
	selected := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"channel": common.GetContextKeyInt(c, constant.ContextKeyChannelId)})
	}
	engine.POST(native, middleware.Distribute(), selected)
	engine.POST(streaming, middleware.Distribute(), selected)
	engine.POST(chat, middleware.Distribute(), selected)
	engine.POST(interactions, PrepareGeminiInteraction, selected)
	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		if cache {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			name, path, fields string
			pin, code, channel int
		}{
			{"client and token-based tools", native, `"tools":[{"functionDeclarations":[{"name":"googleSearch"}]},{"urlContext":{}},{"codeExecution":{}}]`, 0, 200, ordinary},
			{"old search syntax", native, `"tools":{"googleSearchRetrieval":{}}`, 0, 200, search},
			{"streaming search", streaming, `"tools":[{"google_search":{}}]`, 0, 200, search},
			{"both tools on one channel", native, `"tools":[{"googleSearch":{}},{"googleMaps":{}}]`, 0, 200, all},
			{"pinned without permission", native, `"tools":[{"googleSearch":{}}]`, ordinary, 403, 0},
			{"only search granted", streaming, `"tools":[{"google_maps":{}}]`, search, 403, 0},
			{"shared file store", native, `"tools":[{"fileSearch":{"fileSearchStoreNames":["fileSearchStores/team"]}}]`, 0, 200, all},
			{"private file store", native, `"tools":[{"file_search":{"file_search_store_names":["fileSearchStores/team","fileSearchStores/private"]}}]`, 0, 503, 0},
			{"no store", native, `"tools":[{"fileSearch":{}}]`, 0, 400, 0},
			{"duplicate tools", native, `"tools":[],"tools":[{"googleSearch":{}}]`, 0, 400, 0},
			{"interaction functions", interactions, `"tools":[{"type":"function","name":"lookup"},{"type":"code_execution"},{"type":"url_context"}]`, 0, 200, ordinary},
			{"interaction maps", interactions, `"tools":[{"type":"google_maps"}]`, 0, 200, all},
			{"interaction file store", interactions, `"tools":[{"type":"file_search","file_search_store_names":["fileSearchStores/team"]}]`, 0, 200, all},
			{"unknown interaction tool", interactions, `"tools":[{"type":"unknown"}]`, 0, 400, 0},
			{"chat native tools", chat, `"extra_body":{"google":{"tools":[{"googleSearch":{}}]}}`, 0, 200, search},
			{"chat search shorthand", chat, `"tools":[{"type":"function","function":{"name":"googleSearch"}}]`, 0, 200, search},
			{"same-name client function", chat, `"tools":[{"type":"function","function":{"name":"googleSearch","parameters":{"type":"object"}}}]`, 0, 200, ordinary},
		} {
			t.Run(tc.name+"/cache="+strconv.FormatBool(cache), func(t *testing.T) {
				body := `{"model":"gemini-example-c","input":"test",` + tc.fields + `}`
				req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				if tc.pin != 0 {
					req.Header.Set("X-Fixture-Channel", strconv.Itoa(tc.pin))
				}
				result := httptest.NewRecorder()
				engine.ServeHTTP(result, req)
				require.Equal(t, tc.code, result.Code, result.Body.String())
				if tc.channel != 0 {
					assert.JSONEq(t, `{"channel":`+strconv.Itoa(tc.channel)+`}`, result.Body.String())
				}
			})
		}
	}
}
