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

func TestClaudeToolRoutingHonorsChannelPermissions(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	addChannel := func(group, settings string, priority int64) int {
		channel := model.Channel{
			Name: "Claude tool fixture", Type: constant.ChannelTypeAnthropic, Group: group,
			Models: "claude-test", Status: common.ChannelStatusEnabled, Priority: &priority,
			Key: "fixture", OtherSettings: settings,
		}
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
		return channel.Id
	}
	ordinary := addChannel("default", "", 10)
	search := addChannel("default", `{"claude_hosted_tools":["web_search"]}`, 5)
	both := addChannel("default", `{"claude_hosted_tools":["web_search","code_execution"]}`, 1)
	addChannel("private", `{"claude_hosted_tools":["web_search","code_execution"]}`, 20)
	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		if id := c.GetHeader("X-Pin"); id != "" {
			common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, id)
		}
		c.Next()
	})
	for _, path := range []string{"/v1/messages", "/v1/chat/completions"} {
		engine.POST(path, middleware.Distribute(), func(c *gin.Context) { c.JSON(200, common.GetContextKeyInt(c, constant.ContextKeyChannelId)) })
	}
	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		if cache {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			name, fields      string
			pin, status, want int
		}{
			{"native client function", `"tools":[{"name":"web_search","input_schema":{"type":"object"}}]`, 0, 200, ordinary},
			{"ordinary native tools", `"tools":[{"type":"web_fetch_20260209"},{"type":"tool_search_tool_regex_20251119"}]`, 0, 200, ordinary},
			{"search", `"tools":[{"type":"web_search_20250305","name":"web_search"}]`, 0, 200, search},
			{"both grants", `"tools":[{"type":"web_search_20260209"},{"type":"code_execution_20250825"}]`, 0, 200, both},
			{"pinned without execution", `"tools":[{"type":"code_execution_20250825"}]`, search, 403, 0},
			{"duplicate tool type", `"tools":[{"type":"custom","type":"web_search_20250305"}]`, 0, 400, 0},
			{"chat search", `"web_search_options":{}`, 0, 200, search},
		} {
			t.Run(tc.name+strconv.FormatBool(cache), func(t *testing.T) {
				path := "/v1/messages"
				if tc.name == "chat search" {
					path = "/v1/chat/completions"
				}
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"claude-test",`+tc.fields+`}`))
				req.Header.Set("Content-Type", "application/json")
				if tc.pin > 0 {
					req.Header.Set("X-Pin", strconv.Itoa(tc.pin))
				}
				res := httptest.NewRecorder()
				engine.ServeHTTP(res, req)
				require.Equal(t, tc.status, res.Code, res.Body.String())
				if tc.want > 0 {
					assert.Equal(t, strconv.Itoa(tc.want), res.Body.String())
				}
			})
		}
	}
}
