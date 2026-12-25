package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiInteractionsBindCredentialAndBillOnlyOnCreate(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.RelayProviderResource{}, &model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	common.MemoryCacheEnabled = false
	common.BatchUpdateEnabled = false
	common.LogConsumeEnabled = true
	constant.CountToken = false
	streamingTimeout, drainEnabled := constant.StreamingTimeout, constant.StreamUsageDrainEnabled
	constant.StreamingTimeout, constant.StreamUsageDrainEnabled = 30, true
	t.Cleanup(func() {
		constant.StreamingTimeout, constant.StreamUsageDrainEnabled = streamingTimeout, drainEnabled
	})
	setting.CheckSensitiveEnabled = false
	inputModerationEnabled = func() bool { return false }
	service.InitHttpClient()
	const userID, tokenID, initialQuota = 6811, 6812, 1_000_000
	const ownerKey, otherKey = "InteractionsOwnerFixture", "InteractionsOtherFixture"
	const name, mapped = "gemini-interaction-fixture-c", "gemini-interaction-upstream"
	prices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"`+name+`":0.001}`))
	seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
	require.NoError(t, model.UpdateUserSetting(userID, dto.UserSetting{BillingPreference: "wallet_only"}))
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", tokenID).Update("key", ownerKey).Error)
	seedToken(t, db, userID, "alternate key", otherKey)

	var writes, reads, deletes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.URL.Query(), "client authentication query must not be forwarded")
		w.Header().Set("Content-Type", "application/json")
		var id string
		switch r.Method {
		case http.MethodPost:
			assert.Equal(t, "/v1beta/interactions", r.URL.Path)
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Equal(t, mapped, gjson.GetBytes(body, "model").Str)
			number := writes.Add(1)
			id = "upstream-" + strconv.Itoa(int(number))
			if number == 1 {
				assert.Equal(t, "lookup", gjson.GetBytes(body, "tools.0.name").Str)
				assert.Equal(t, "url_context", gjson.GetBytes(body, "tools.1.type").Str)
				assert.Equal(t, "code_execution", gjson.GetBytes(body, "tools.2.type").Str)
			}
			if number == 2 {
				assert.Equal(t, "upstream-1", gjson.GetBytes(body, "previous_interaction_id").Str)
				assert.Equal(t, "function_result", gjson.GetBytes(body, "input.0.type").Str)
				assert.Equal(t, "lookup-1", gjson.GetBytes(body, "input.0.call_id").Str)
			}
			if gjson.GetBytes(body, "stream").Bool() {
				assert.Equal(t, "second-upstream-key", r.Header.Get("x-goog-api-key"))
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"event_type\":\"interaction.created\",\"interaction\":{\"id\":\""+id+"\",\"model\":\""+mapped+"\",\"status\":\"in_progress\"}}\n\n")
				_, _ = io.WriteString(w, "data: {\"event_type\":\"step.delta\",\"index\":0,\"delta\":{\"type\":\"text\",\"text\":\"Hi\"}}\n\n")
				_, _ = io.WriteString(w, "data: {\"event_type\":\"interaction.status_update\",\"interaction_id\":\""+id+"\",\"status\":\"in_progress\",\"continuation_token\":\"native-token\"}\n\n")
				_, _ = io.WriteString(w, "data: {\"event_type\":\"interaction.completed\",\"interaction\":{\"id\":\""+id+"\",\"model\":\""+mapped+"\",\"status\":\"completed\",\"usage\":{\"total_input_tokens\":100,\"total_output_tokens\":20,\"total_cached_tokens\":10,\"total_thought_tokens\":5,\"total_tokens\":125}}}\n\n")
				return
			}
			assert.Equal(t, "first-upstream-key", r.Header.Get("x-goog-api-key"))
		case http.MethodGet:
			reads.Add(1)
			id = strings.TrimPrefix(r.URL.Path, "/v1beta/interactions/")
			assert.Contains(t, []string{"upstream-1", "upstream-3"}, id)
			wantedKey := "first-upstream-key"
			if id == "upstream-3" {
				wantedKey = "second-upstream-key"
			}
			assert.Equal(t, wantedKey, r.Header.Get("x-goog-api-key"))
		case http.MethodDelete:
			deletes.Add(1)
			assert.Equal(t, "first-upstream-key", r.Header.Get("x-goog-api-key"))
			assert.Equal(t, "/v1beta/interactions/upstream-1", r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			t.Error("unexpected method:", r.Method)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		status, toolSteps := "completed", ""
		if id == "upstream-1" {
			status = "requires_action"
			toolSteps = `,"steps":[{"type":"function_call","id":"lookup-1","name":"lookup","arguments":{"ref":42}}]`
		}
		_, _ = io.WriteString(w, `{"id":"`+id+`","model":"`+mapped+`","status":"`+status+`"`+toolSteps+`,"usage":{"total_input_tokens":100,"total_output_tokens":20,"total_cached_tokens":10,"total_thought_tokens":5,"total_tokens":125}}`)
	}))
	defer upstream.Close()

	channel := model.Channel{
		Name: "Gemini Interactions test", Type: constant.ChannelTypeGemini, Status: common.ChannelStatusEnabled,
		BaseURL: common.GetPointer(upstream.URL), Group: "default", Models: name,
		Key: "first-upstream-key\nsecond-upstream-key", ModelMapping: common.GetPointer(`{"` + name + `":"` + mapped + `"}`),
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeyMode: constant.MultiKeyModePolling, MultiKeySize: 2},
		Setting:     common.GetPointer(`{"claude_input_output_token_multiplier":2,"claude_cache_token_multiplier":3}`),
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), middleware.TokenAuth())
	engine.POST("/v1beta/interactions", PrepareGeminiInteraction, GeminiInteractions)
	engine.GET("/v1beta/interactions/:id", PrepareGeminiInteraction, GeminiInteractions)
	engine.DELETE("/v1beta/interactions/:id", PrepareGeminiInteraction, GeminiInteractions)
	send := func(method, path, key, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("x-goog-api-key", "sk-"+key)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		return response
	}
	create := send(http.MethodPost, "/v1beta/interactions?key=sk-ignored", ownerKey, `{"model":"`+name+`","input":"look up 42","tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{"ref":{"type":"integer"}}}},{"type":"url_context"},{"type":"code_execution"}]}`)
	require.Equal(t, http.StatusOK, create.Code, create.Body.String())
	id := gjson.Get(create.Body.String(), "id").Str
	require.True(t, strings.HasPrefix(id, "interaction_yu_"))
	assert.Equal(t, name, gjson.Get(create.Body.String(), "model").Str)
	assert.Equal(t, "requires_action", gjson.Get(create.Body.String(), "status").Str)
	assert.Equal(t, "lookup-1", gjson.Get(create.Body.String(), "steps.0.id").Str)
	assert.EqualValues(t, 210, gjson.Get(create.Body.String(), "usage.total_input_tokens").Int())
	assert.EqualValues(t, 50, gjson.Get(create.Body.String(), "usage.total_output_tokens").Int()+gjson.Get(create.Body.String(), "usage.total_thought_tokens").Int())

	path := "/v1beta/interactions/" + id
	assert.Equal(t, http.StatusNotFound, send(http.MethodGet, path, otherKey, "").Code)
	assert.Equal(t, http.StatusNotFound, send(http.MethodDelete, path, otherKey, "").Code)
	request := `{"model":"` + name + `","input":[{"type":"function_result","name":"lookup","call_id":"lookup-1","result":{"ok":true}}],"previous_interaction_id":"` + id + `"}`
	assert.Equal(t, http.StatusNotFound, send(http.MethodPost, "/v1beta/interactions", otherKey, request).Code)
	paid := `{"model":"` + name + `","input":"search","previous_interaction_id":"` + id + `","tools":[{"type":"google_search"}]}`
	assert.Equal(t, http.StatusForbidden, send(http.MethodPost, "/v1beta/interactions", ownerKey, paid).Code)
	assert.EqualValues(t, 1, writes.Load())
	read := send(http.MethodGet, path, ownerKey, "")
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	assert.JSONEq(t, create.Body.String(), read.Body.String())
	next := send(http.MethodPost, "/v1beta/interactions", ownerKey, request)
	require.Equal(t, http.StatusOK, next.Code, next.Body.String())
	assert.NotEqual(t, id, gjson.Get(next.Body.String(), "id").Str)
	assert.Equal(t, http.StatusBadRequest, send(http.MethodPost, "/v1beta/interactions", ownerKey, `{"model":"`+name+`","input":"test","background":true}`).Code)

	// Set an uncached input ratio of 2, a cache ratio of 0.5 and an output ratio
	// of 3. The public adjusted usage must produce the same metered charge.
	modelRatios := ratio_setting.ModelRatio2JSONString()
	cacheRatios := ratio_setting.CacheRatio2JSONString()
	completionRatios := ratio_setting.CompletionRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(modelRatios))
		require.NoError(t, ratio_setting.UpdateCacheRatioByJSONString(cacheRatios))
		require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(completionRatios))
	})
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"`+name+`":2}`))
	require.NoError(t, ratio_setting.UpdateCacheRatioByJSONString(`{"`+name+`":0.5}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"`+name+`":3}`))
	stream := send(http.MethodPost, "/v1beta/interactions", ownerKey, `{"model":"`+name+`","input":"hello","stream":true}`)
	require.Equal(t, http.StatusOK, stream.Code, stream.Body.String())
	require.Contains(t, stream.Header().Get("Content-Type"), "text/event-stream")
	assert.NotContains(t, stream.Body.String(), "upstream-3")
	assert.NotContains(t, stream.Body.String(), "native-token")
	streamEvents := make(map[string]gjson.Result)
	for _, line := range strings.Split(stream.Body.String(), "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			event := gjson.Parse(data)
			streamEvents[event.Get("event_type").Str] = event
		}
	}
	require.Contains(t, streamEvents, "interaction.completed")
	terminal := streamEvents["interaction.completed"].Get("interaction")
	streamID := terminal.Get("id").Str
	assert.Equal(t, streamID, streamEvents["interaction.created"].Get("interaction.id").Str)
	assert.Equal(t, streamID, streamEvents["interaction.status_update"].Get("interaction_id").Str)
	assert.Equal(t, "Hi", streamEvents["step.delta"].Get("delta.text").Str)
	assert.EqualValues(t, 210, terminal.Get("usage.total_input_tokens").Int())
	streamRead := send(http.MethodGet, "/v1beta/interactions/"+streamID, ownerKey, "")
	require.Equal(t, http.StatusOK, streamRead.Code, streamRead.Body.String())
	assert.JSONEq(t, terminal.Raw, streamRead.Body.String())

	deleted := send(http.MethodDelete, path, ownerKey, "")
	require.Equal(t, http.StatusNoContent, deleted.Code, deleted.Body.String())
	assert.Equal(t, http.StatusNotFound, send(http.MethodGet, path, ownerKey, "").Code)
	assert.EqualValues(t, 3, writes.Load())
	assert.EqualValues(t, 2, reads.Load())
	assert.EqualValues(t, 1, deletes.Load())

	var user model.User
	require.NoError(t, db.First(&user, userID).Error)
	assert.Equal(t, initialQuota-2*int(0.001*common.QuotaPerUnit)-690, user.Quota)
	var logs []model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).Find(&logs).Error)
	require.Len(t, logs, 3)
	for _, log := range logs {
		assert.Equal(t, 210, log.PromptTokens)
		assert.Equal(t, 50, log.CompletionTokens)
	}
}
