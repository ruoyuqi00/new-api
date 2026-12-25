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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesHostedToolsKeepSelectionWithinAuthorizedCapableChannels(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	t.Setenv("RESPONSES_HOSTED_TOOL_ROUTING_GROUPS", "pilot")
	const alias, otherAlias = "responses-hosted-test", "responses-other-model"
	makeChannel := func(name string, channelType int, priority int64, groups, settings string) model.Channel {
		channel := model.Channel{
			Name: name, Type: channelType, Priority: &priority, Group: groups, Models: alias + "," + otherAlias,
			Status: common.ChannelStatusEnabled, Key: "upstream-test-key", OtherSettings: settings,
		}
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
		return channel
	}
	converter := makeChannel("gemini converter", constant.ChannelTypeGemini, 10, "pilot,legacy", `{"responses_hosted_tools":["web_search","file_search"]}`)
	webOnly := makeChannel("web", constant.ChannelTypeOpenAI, 5, "pilot,legacy", `{"responses_hosted_tools":["web_search"],"responses_hosted_tool_models":{"web_search":["responses-hosted-test"]}}`)
	both := makeChannel("web plus file", constant.ChannelTypeOpenAI, 1, "pilot", `{"responses_hosted_tools":["web_search","file_search"],"responses_hosted_tool_models":{"web_search":["responses-hosted-test"]},"responses_file_search_store_ids":["vs_shared"]}`)
	makeChannel("outside group", constant.ChannelTypeOpenAI, 99, "private", `{"responses_hosted_tools":["web_search_preview"]}`)
	code := makeChannel("code", constant.ChannelTypeOpenAI, 2, "pilot", `{"responses_hosted_tools":["code_interpreter"]}`)
	extra := makeChannel("images and shell", constant.ChannelTypeOpenAI, 1, "pilot", `{"responses_hosted_tools":["image_generation","shell"]}`)
	priceConfig, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(priceConfig))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"code_interpreter:responses-hosted-test*":30}`))

	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUsingGroup, c.GetHeader("X-Test-Group"))
		if pin := c.GetHeader("X-Test-Channel"); pin != "" {
			common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, pin)
		}
		c.Next()
	})
	engine.POST("/v1/responses", middleware.Distribute(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"channel": common.GetContextKeyInt(c, constant.ContextKeyChannelId)})
	})
	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		if cache {
			model.InitChannelCache()
		}
		for _, test := range []struct {
			name, group, fields string
			pin, code, channel  int
		}{
			{"local shell", "pilot", `,"tools":[{"type":"shell","environment":{"type":"local"}}],"tool_choice":{"type":"shell"}`, 0, 200, converter.Id},
			{"hosted shell", "pilot", `,"input":"calculate","store":false,"tools":[{"type":"shell","environment":{"type":"container_auto"}}]`, 0, 200, extra.Id},
			{"no remote container reuse", "pilot", `,"tools":[{"type":"shell","environment":{"type":"container_reference","container_id":"remote"}}]`, 0, 400, 0},
			{"image generation", "pilot", `,"tools":[{"type":"image_generation"}]`, 0, 200, extra.Id},
			{"image tool pin", "pilot", `,"tools":[{"type":"image_generation"}]`, webOnly.Id, 400, 0},
			{"ordinary function", "pilot", `,"tools":[{"type":"function","name":"local"}]`, 0, 200, converter.Id},
			{"preserves legacy routing", "legacy", `,"tools":[{"type":"file_search"}]`, 0, 200, converter.Id},
			{"native web", "pilot", `,"tools":[{"type":"web_search"}]`, 0, 200, webOnly.Id},
			{"requires every tool", "pilot", `,"store":false,"tools":[{"type":"web_search"},{"type":"file_search","vector_store_ids":["vs_shared"]}]`, 0, 200, both.Id},
			{"rejects unshared store", "pilot", `,"store":false,"tools":[{"type":"file_search","vector_store_ids":["vs_shared","vs_private"]}]`, 0, 503, 0},
			{"allowed tool choice", "pilot", `,"tool_choice":{"type":"allowed_tools","tools":[{"type":"web_search"}]}`, 0, 200, webOnly.Id},
			{"web tool history", "pilot", `,"input":[{"type":"web_search_call"}]`, 0, 200, webOnly.Id},
			{"file search requires inline input", "pilot", `,"store":false,"tools":[{"type":"file_search","vector_store_ids":["vs_shared"]}],"previous_response_id":"resp_previous"`, 0, 400, 0},
			{"file search requires store false", "pilot", `,"tools":[{"type":"file_search","vector_store_ids":["vs_shared"]}]`, 0, 400, 0},
			{"rejects ambiguous tools", "pilot", `,"tools":[{"type":"web_search"}],"Tools":[{"type":"file_search"}]`, 0, 400, 0},
			{"unavailable in key group", "pilot", `,"tools":[{"type":"web_search_preview"}]`, 0, 503, 0},
			{"incompatible pin", "pilot", `,"tools":[{"type":"web_search"}]`, converter.Id, 400, 0},
			{"priced automatic code interpreter", "pilot", `,"input":"calculate a median","store":false,"tools":[{"type":"code_interpreter","container":{"type":"auto"}}]`, 0, 200, code.Id},
			{"rejects external container", "pilot", `,"input":"calculate a median","store":false,"tools":[{"type":"code_interpreter","container":"cntr_other"}]`, 0, 400, 0},
			{"rejects unpriced memory tier", "pilot", `,"input":"calculate a median","store":false,"tools":[{"type":"code_interpreter","container":{"type":"auto","memory_limit":"4g"}}]`, 0, 400, 0},
			{"rejects stored container context", "pilot", `,"input":[{"type":"code_interpreter_call","container_id":"cntr_other"}],"store":false,"tools":[{"type":"code_interpreter","container":{"type":"auto"}}]`, 0, 400, 0},
		} {
			t.Run(test.name+"/cache="+strconv.FormatBool(cache), func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"`+alias+`"`+test.fields+`}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Test-Group", test.group)
				if test.pin != 0 {
					req.Header.Set("X-Test-Channel", strconv.Itoa(test.pin))
				}
				result := httptest.NewRecorder()
				engine.ServeHTTP(result, req)
				require.Equal(t, test.code, result.Code, result.Body.String())
				if test.channel != 0 {
					assert.JSONEq(t, `{"channel":`+strconv.Itoa(test.channel)+`}`, result.Body.String())
				}
				if test.code == 503 {
					assert.Contains(t, result.Body.String(), "responses_tools_unavailable")
				}
			})
		}
	}

	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{}`))
	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(`{"model":"`+alias+`","input":"calculate a median","store":false,"tools":[{"type":"code_interpreter","container":{"type":"auto"}}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Group", "pilot")
	result := httptest.NewRecorder()
	engine.ServeHTTP(result, req)
	require.Equal(t, http.StatusServiceUnavailable, result.Code, result.Body.String())

	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"`+otherAlias+`","tools":[{"type":"web_search"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Group", "pilot")
		result := httptest.NewRecorder()
		engine.ServeHTTP(result, req)
		require.Equal(t, http.StatusServiceUnavailable, result.Code, result.Body.String())
		assert.Contains(t, result.Body.String(), "responses_tools_unavailable")
	}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "pilot")
	common.SetContextKey(c, constant.ContextKeyResponsesHostedTools, []string{"file_search"})
	common.SetContextKey(c, constant.ContextKeyResponsesFileSearchStores, []string{"vs_shared"})
	param := &service.RetryParam{Ctx: c, TokenGroup: "pilot", ModelName: alias, RequestPath: c.Request.URL.Path}
	param.PrepareForRetry(webOnly.Id, true)
	ch, retryErr := getChannel(c, &relaycommon.RelayInfo{OriginModelName: alias, ChannelMeta: &relaycommon.ChannelMeta{}}, param)
	require.Nil(t, retryErr)
	require.NotNil(t, ch)
	assert.Equal(t, both.Id, ch.Id)
	service.ReleaseCurrentChannelPoolLease(c)
}
