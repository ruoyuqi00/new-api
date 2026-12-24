package controller

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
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
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeInputFilesKeyIsolationAndNativeCounting(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.RelayInputFile{}, &model.RelayInputFileChunk{}, &model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	common.MemoryCacheEnabled = false
	common.BatchUpdateEnabled = false
	setting.CheckSensitiveEnabled = false
	inputModerationEnabled = func() bool { return false }
	service.InitHttpClient()
	t.Setenv("CLAUDE_INPUT_FILE_GROUPS", "default")
	t.Setenv("RELAY_INPUT_FILE_GROUPS", "default")

	const userID, tokenID, quota = 5711, 5712, 1_000_000
	const ownerKey, alternateKey = "ClaudeFileOwnerFixture", "ClaudeFileOtherFixture"
	const publicModel, upstreamModel = "claude-files-fixture", "claude-files-upstream"
	const pdfBytes = "%PDF-1.7\nfixture PDF captured intact"
	const text = "Test document to count"
	oldPrice := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrice)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"`+publicModel+`":0.001}`))
	seedRelayInputModerationUserAndToken(t, db, userID, tokenID, quota)
	require.NoError(t, model.UpdateUserSetting(userID, dto.UserSetting{BillingPreference: "wallet_only"}))
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", tokenID).Update("key", ownerKey).Error)
	seedToken(t, db, userID, "second Key", alternateKey)

	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "test-upstream-key", r.Header.Get("x-api-key"))
		assert.Equal(t, upstreamModel, gjson.GetBytes(body, "model").Str)
		assert.Equal(t, text, gjson.GetBytes(body, "messages.0.content.1.source.data").Str)
		assert.Equal(t, "text/plain", gjson.GetBytes(body, "messages.0.content.1.source.media_type").Str)
		assert.Equal(t, "application/pdf", gjson.GetBytes(body, "messages.0.content.2.source.media_type").Str)
		assert.Equal(t, base64.StdEncoding.EncodeToString([]byte(pdfBytes)), gjson.GetBytes(body, "messages.0.content.2.source.data").Str)
		assert.Equal(t, "Policy", gjson.GetBytes(body, "messages.0.content.2.title").Str)
		assert.False(t, gjson.GetBytes(body, "messages.0.content.2.source.file_id").Exists())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/messages/count_tokens":
			_, _ = io.WriteString(w, `{"input_tokens":350}`)
		case "/v1/messages":
			_, _ = io.WriteString(w, `{"id":"msg_fixture","type":"message","role":"assistant","model":"claude-files-upstream","content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn","usage":{"input_tokens":350,"output_tokens":3}}`)
		default:
			t.Error("unexpected upstream path:", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	channel := model.Channel{
		Name: "native Claude Files fixture", Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled,
		Key: "test-upstream-key", BaseURL: common.GetPointer(upstream.URL), Group: "default", Models: publicModel,
		ModelMapping:  common.GetPointer(`{"` + publicModel + `":"` + upstreamModel + `"}`),
		OtherSettings: `{"native_token_count_enabled":true}`,
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	openAIChannel := model.Channel{
		Name: "incompatible default channel", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
		Key: "wrong-upstream-key", BaseURL: common.GetPointer(upstream.URL), Group: "default", Models: publicModel,
		Priority: common.GetPointer[int64](100),
	}
	require.NoError(t, db.Create(&openAIChannel).Error)
	require.NoError(t, openAIChannel.AddAbilities(nil))

	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), middleware.TokenAuth())
	engine.POST("/v1/files", RelayInputFiles)
	engine.GET("/v1/files", RelayInputFiles)
	engine.GET("/v1/files/:id", RelayInputFiles)
	engine.GET("/v1/files/:id/download", RelayInputFiles)
	engine.DELETE("/v1/files/:id", RelayInputFiles)
	engine.POST("/v1/messages/count_tokens", middleware.ResolveClaudeInputFiles, middleware.Distribute(), RelayTokenCount)
	engine.POST("/v1/messages", middleware.ResolveClaudeInputFiles, middleware.Distribute(), func(c *gin.Context) {
		Relay(c, types.RelayFormatClaude)
	})
	do := func(method, url, key, contentType string, body io.Reader, claude bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, url, body)
		request.Header.Set("Content-Type", contentType)
		if claude {
			request.Header.Set("x-api-key", "sk-"+key)
			request.Header.Set("anthropic-version", "2023-06-01")
		} else {
			request.Header.Set("Authorization", "Bearer sk-"+key)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder
	}
	upload := func(filename, content, mimeType string) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", filename)
		require.NoError(t, err)
		_, err = io.WriteString(part, content)
		require.NoError(t, err)
		require.NoError(t, form.Close())
		result := do(http.MethodPost, "/v1/files", ownerKey, form.FormDataContentType(), &body, true)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		reply := gjson.Parse(result.Body.String())
		assert.Equal(t, mimeType, reply.Get("mime_type").Str)
		assert.EqualValues(t, len(content), reply.Get("size_bytes").Int())
		assert.False(t, reply.Get("downloadable").Bool())
		id := reply.Get("id").Str
		require.True(t, model.IsClaudeInputFileID(id))
		return id
	}

	textID := upload("guide.txt", text, "text/plain")
	pdfID := upload("policy.pdf", pdfBytes, "application/pdf")
	list := do(http.MethodGet, "/v1/files?limit=1", ownerKey, "", nil, true)
	require.Equal(t, http.StatusOK, list.Code)
	page := gjson.Get(list.Body.String(), "next_page").Str
	require.NotEmpty(t, page)
	next := do(http.MethodGet, "/v1/files?page="+page, ownerKey, "", nil, true)
	require.Equal(t, http.StatusOK, next.Code)
	assert.Len(t, gjson.Get(next.Body.String(), "data").Array(), 1)
	assert.NotEqual(t, gjson.Get(list.Body.String(), "data.0.id").Str, gjson.Get(next.Body.String(), "data.0.id").Str)
	assert.Equal(t, "null", gjson.Get(next.Body.String(), "next_page").Raw)
	otherList := do(http.MethodGet, "/v1/files?ids[]="+pdfID, alternateKey, "", nil, true)
	assert.JSONEq(t, `{"data":[],"next_page":null}`, otherList.Body.String())

	metadataURL := "/v1/files/" + pdfID
	assert.Equal(t, http.StatusOK, do(http.MethodGet, metadataURL, ownerKey, "", nil, true).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, metadataURL, alternateKey, "", nil, true).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, metadataURL, ownerKey, "", nil, false).Code)
	assert.Equal(t, http.StatusBadRequest, do(http.MethodGet, metadataURL+"/download", ownerKey, "", nil, true).Code)

	message := `{"model":"` + publicModel + `","max_tokens":128,"messages":[{"role":"user","content":[{"type":"text","text":"Read these"},{"type":"document","source":{"type":"file","file_id":"` +
		textID + `"}},{"type":"document","title":"Policy","source":{"type":"file","file_id":"` + pdfID + `"}}]}]}`
	count := func(key string) *httptest.ResponseRecorder {
		return do(http.MethodPost, "/v1/messages/count_tokens", key, "application/json", strings.NewReader(message), true)
	}
	require.Equal(t, http.StatusNotFound, count(alternateKey).Code)
	result := count(ownerKey)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	assert.JSONEq(t, `{"input_tokens":350}`, result.Body.String())
	var user model.User
	require.NoError(t, db.First(&user, userID).Error)
	assert.Equal(t, quota, user.Quota)
	var token model.Token
	require.NoError(t, db.First(&token, tokenID).Error)
	assert.Equal(t, quota, token.RemainQuota)

	reply := do(http.MethodPost, "/v1/messages", ownerKey, "application/json", strings.NewReader(message), true)
	require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
	assert.Equal(t, "Done", gjson.Get(reply.Body.String(), "content.0.text").Str)

	deleted := do(http.MethodDelete, metadataURL, ownerKey, "", nil, true)
	require.Equal(t, http.StatusOK, deleted.Code)
	assert.JSONEq(t, `{"id":"`+pdfID+`","type":"file_deleted"}`, deleted.Body.String())
	assert.Equal(t, http.StatusNotFound, count(ownerKey).Code)
	assert.EqualValues(t, 2, upstreamCalls.Load())
	require.NoError(t, db.First(&user, userID).Error)
	assert.Equal(t, quota-int(0.001*common.QuotaPerUnit), user.Quota)
	require.NoError(t, db.First(&token, tokenID).Error)
	assert.Equal(t, user.Quota, token.RemainQuota)
}
