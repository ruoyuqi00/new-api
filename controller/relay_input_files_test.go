package controller

import (
	"bytes"
	"context"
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

func TestRelayInputFilesLifecycleAndResponsesOwnership(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.RelayInputFile{}, &model.RelayInputFileChunk{}, &model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	common.MemoryCacheEnabled = false
	common.BatchUpdateEnabled = false
	common.LogConsumeEnabled = true
	common.RetryTimes = 0
	constant.CountToken = false
	setting.CheckSensitiveEnabled = false
	service.InitHttpClient()
	const userID, tokenID, initialQuota = 5411, 5412, 1_000_000
	const ownerKey, alternateKey = "ManagedFilesOwnerKey", "ManagedFilesOtherKey"
	const modelName = "gpt-4.1-mini"
	const content = "测试文件内容\nsecond line"
	const wavHeader = "RIFF\x24\x00\x00\x00WAVEfmt "
	prices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"gpt-4.1-mini":0.001}`))
	seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
	require.NoError(t, model.UpdateUserSetting(userID, dto.UserSetting{BillingPreference: "wallet_only"}))
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", tokenID).Update("key", ownerKey).Error)
	seedToken(t, db, userID, "second key", alternateKey)

	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		if gjson.GetBytes(raw, "input.0.content.1.type").Str == "input_audio" {
			assert.Equal(t, "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString([]byte(wavHeader)), gjson.GetBytes(raw, "input.0.content.1.audio_url").Str)
		} else {
			assert.Equal(t, "input_text", gjson.GetBytes(raw, "input.0.content.1.type").Str)
			assert.Equal(t, content, gjson.GetBytes(raw, "input.0.content.1.text").Str)
		}
		assert.False(t, gjson.GetBytes(raw, "input.0.content.1.file_id").Exists())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/responses/input_tokens":
			_, _ = io.WriteString(w, `{"object":"response.input_tokens","input_tokens":13}`)
		case "/v1/responses":
			_, _ = io.WriteString(w, `{"id":"resp_file_test","model":"gpt-4.1-mini","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done"}]}],"usage":{"input_tokens":13,"output_tokens":3,"total_tokens":16}}`)
		default:
			t.Error("unexpected request to upstream")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	channel := model.Channel{
		Name: "file test upstream", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
		Key: "test-upstream-key", BaseURL: common.GetPointer(upstream.URL), Group: "default", Models: modelName,
		OtherSettings: `{"native_token_count_enabled":true}`,
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))

	var moderationCalls int
	inputModerationEnabled = func() bool { return true }
	checkInputModeration = func(_ context.Context, text string) (service.InputModerationResult, error) {
		moderationCalls++
		if strings.Contains(text, "Read this") {
			assert.Contains(t, text, content)
		}
		return service.InputModerationResult{}, nil
	}

	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), middleware.TokenAuth())
	engine.POST("/v1/files", RelayInputFiles)
	engine.GET("/v1/files", RelayInputFiles)
	engine.GET("/v1/files/:id", RelayInputFiles)
	engine.GET("/v1/files/:id/content", RelayInputFiles)
	engine.DELETE("/v1/files/:id", RelayInputFiles)
	engine.POST("/v1/responses/input_tokens", middleware.Distribute(), middleware.ResolveRelayInputFiles, RelayTokenCount)
	engine.POST("/v1/responses", middleware.Distribute(), middleware.ResolveRelayInputFiles, func(c *gin.Context) {
		Relay(c, types.RelayFormatOpenAIResponses)
	})
	do := func(method, path, key, contentType string, body io.Reader) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, body)
		request.Header.Set("Authorization", "Bearer sk-"+key)
		request.Header.Set("Content-Type", contentType)
		result := httptest.NewRecorder()
		engine.ServeHTTP(result, request)
		return result
	}
	upload := func(filename, text string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", filename)
		require.NoError(t, err)
		_, err = io.WriteString(part, text)
		require.NoError(t, err)
		require.NoError(t, form.WriteField("purpose", "user_data"))
		require.NoError(t, form.Close())
		return do(http.MethodPost, "/v1/files", ownerKey, form.FormDataContentType(), &body)
	}
	t.Setenv("RELAY_INPUT_FILE_GROUPS", "")
	require.Equal(t, http.StatusNotImplemented, upload("notes.txt", content).Code)
	t.Setenv("RELAY_INPUT_FILE_GROUPS", "default")
	require.Equal(t, http.StatusBadRequest, upload("not-text.pdf", content).Code)
	large := upload("large.txt", strings.Repeat("a", (1<<20)+17))
	require.Equal(t, http.StatusOK, large.Code, large.Body.String())
	largeID := gjson.Get(large.Body.String(), "id").Str
	fullBytes := do(http.MethodGet, "/v1/files/"+largeID+"/content", ownerKey, "", nil)
	require.Equal(t, http.StatusOK, fullBytes.Code, fullBytes.Body.String())
	assert.Equal(t, (1<<20)+17, fullBytes.Body.Len())
	require.Equal(t, http.StatusOK, do(http.MethodDelete, "/v1/files/"+largeID, ownerKey, "", nil).Code)

	var batchBody bytes.Buffer
	batchForm := multipart.NewWriter(&batchBody)
	for _, item := range []struct{ filename, data string }{
		{"index.csv", "id,title\n1,Document"},
		{"document.pdf", "%PDF-1.4\nsample upload"},
	} {
		part, err := batchForm.CreateFormFile("file", item.filename)
		require.NoError(t, err)
		_, err = io.WriteString(part, item.data)
		require.NoError(t, err)
	}
	require.NoError(t, batchForm.WriteField("purpose", "user_data"))
	require.NoError(t, batchForm.Close())
	batch := do(http.MethodPost, "/v1/files", ownerKey, batchForm.FormDataContentType(), &batchBody)
	require.Equal(t, http.StatusOK, batch.Code, batch.Body.String())
	assert.Equal(t, "list", gjson.Get(batch.Body.String(), "object").Str)
	entries := gjson.Get(batch.Body.String(), "data").Array()
	require.Len(t, entries, 2)
	assert.Equal(t, "index.csv", entries[0].Get("filename").Str)
	assert.Equal(t, "document.pdf", entries[1].Get("filename").Str)
	for _, entry := range entries {
		require.Equal(t, http.StatusOK, do(http.MethodDelete, "/v1/files/"+entry.Get("id").Str, ownerKey, "", nil).Code)
	}

	response := upload("notes.txt", content)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	id := gjson.Get(response.Body.String(), "id").Str
	require.True(t, model.IsRelayInputFileID(id))
	assert.NotContains(t, response.Body.String(), "second line")
	assert.Equal(t, "user_data", gjson.Get(response.Body.String(), "purpose").Str)

	list := do(http.MethodGet, "/v1/files?limit=1", ownerKey, "", nil)
	require.Equal(t, http.StatusOK, list.Code)
	assert.Equal(t, id, gjson.Get(list.Body.String(), "data.0.id").Str)
	assert.NotContains(t, list.Body.String(), "second line")
	foreign := do(http.MethodGet, "/v1/files", alternateKey, "", nil)
	require.Equal(t, http.StatusOK, foreign.Code)
	assert.Empty(t, gjson.Get(foreign.Body.String(), "data").Array())

	filePath := "/v1/files/" + id
	result := do(http.MethodGet, filePath+"/content", ownerKey, "", nil)
	require.Equal(t, http.StatusOK, result.Code)
	assert.Equal(t, content, result.Body.String())
	assert.Equal(t, "no-store", result.Header().Get("Cache-Control"))
	assert.Equal(t, "attachment; filename=notes.txt", result.Header().Get("Content-Disposition"))
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, filePath, alternateKey, "", nil).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, filePath+"/content", alternateKey, "", nil).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodDelete, filePath, alternateKey, "", nil).Code)

	requestWithFile := func(path, key, role string) *httptest.ResponseRecorder {
		body := `{"model":"` + modelName + `","input":[{"role":"` + role + `","content":[{"type":"input_text","text":"Read this"},{"type":"input_file","file_id":"` + id + `"}]}]}`
		return do(http.MethodPost, path, key, "application/json", strings.NewReader(body))
	}
	count := func(key, role string) *httptest.ResponseRecorder {
		return requestWithFile("/v1/responses/input_tokens", key, role)
	}
	assert.Equal(t, http.StatusNotFound, count(alternateKey, "user").Code)
	assert.Equal(t, http.StatusBadRequest, count(ownerKey, "assistant").Code)
	assert.Zero(t, upstreamCalls.Load())
	result = count(ownerKey, "user")
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	assert.Equal(t, int64(13), gjson.Get(result.Body.String(), "input_tokens").Int())
	assert.Equal(t, int32(1), upstreamCalls.Load())
	assert.Equal(t, 1, moderationCalls)

	require.NoError(t, db.Model(&model.RelayInputFile{}).Where("id = ?", id).Update("expires_at", common.GetTimestamp()-1).Error)
	assert.Equal(t, http.StatusNotFound, count(ownerKey, "user").Code)
	require.NoError(t, model.DeleteExpiredRelayInputFiles())
	var files int64
	require.NoError(t, db.Model(&model.RelayInputFile{}).Count(&files).Error)
	assert.Zero(t, files)

	response = upload("delete.md", content)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	id = gjson.Get(response.Body.String(), "id").Str
	result = do(http.MethodDelete, "/v1/files/"+id, ownerKey, "", nil)
	assert.Equal(t, http.StatusOK, result.Code)
	assert.True(t, gjson.Get(result.Body.String(), "deleted").Bool())
	assert.Equal(t, http.StatusNotFound, count(ownerKey, "user").Code)

	var user model.User
	require.NoError(t, db.First(&user, userID).Error)
	assert.Equal(t, initialQuota, user.Quota)
	assert.Zero(t, user.UsedQuota)

	response = upload("generation.txt", content)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	id = gjson.Get(response.Body.String(), "id").Str
	result = requestWithFile("/v1/responses", ownerKey, "user")
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	assert.Equal(t, "resp_file_test", gjson.Get(result.Body.String(), "id").Str)
	assert.Equal(t, int32(2), upstreamCalls.Load())
	assert.Equal(t, 2, moderationCalls)
	var consumeLog model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).Take(&consumeLog).Error)
	assert.Equal(t, 13, consumeLog.PromptTokens)
	assert.Equal(t, 3, consumeLog.CompletionTokens)

	invalidAudio := upload("bad.wav", content)
	require.Equal(t, http.StatusBadRequest, invalidAudio.Code, invalidAudio.Body.String())
	audio := upload("recording.wav", wavHeader)
	require.Equal(t, http.StatusOK, audio.Code, audio.Body.String())
	audioID := gjson.Get(audio.Body.String(), "id").Str
	require.True(t, model.IsRelayInputFileID(audioID))
	audioBody := `{"model":"` + modelName + `","input":[{"role":"user","content":[{"type":"input_text","text":"Analyze the recording"},{"type":"input_audio","file_id":"` + audioID + `"}]}]}`
	result = do(http.MethodPost, "/v1/responses", alternateKey, "application/json", strings.NewReader(audioBody))
	assert.Equal(t, http.StatusNotFound, result.Code, result.Body.String())
	result = do(http.MethodPost, "/v1/responses", ownerKey, "application/json", strings.NewReader(strings.Replace(audioBody, `"input_audio"`, `"input_file"`, 1)))
	assert.Equal(t, http.StatusBadRequest, result.Code, result.Body.String())
	result = do(http.MethodPost, "/v1/responses", ownerKey, "application/json", strings.NewReader(audioBody))
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	assert.Equal(t, int32(3), upstreamCalls.Load())
	require.Equal(t, http.StatusOK, do(http.MethodDelete, "/v1/files/"+audioID, ownerKey, "", nil).Code)
}
