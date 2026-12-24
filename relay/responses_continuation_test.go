package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesRestartsUnavailableContinuationWithSingleSettlement(t *testing.T) {
	service.InitHttpClient()
	for _, test := range []struct {
		name, rejection string
		stream, valid   bool
	}{
		{name: "json"},
		{name: "stream", stream: true},
		{name: "structured 404", rejection: `{"error":{"code":"previous_response_not_found","type":"invalid_request_error","message":"The parent is unavailable"}}`},
		{name: "valid continuation is preserved", valid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			configureStreamRecoveryBillingTest(t)
			oldRecovery, oldTimeout := constant.StreamUsageDrainEnabled, constant.StreamingTimeout
			constant.StreamUsageDrainEnabled, constant.StreamingTimeout = true, 30
			t.Cleanup(func() { constant.StreamUsageDrainEnabled, constant.StreamingTimeout = oldRecovery, oldTimeout })
			require.NoError(t, model.DB.Create(&model.User{Id: 891, Username: "continuation-user"}).Error)
			require.NoError(t, model.DB.Create(&model.Channel{Id: 892, Name: "continuation-channel"}).Error)
			requests := make(chan map[string]any, 3)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := common.DecodeJson(r.Body, &body); !assert.NoError(t, err) {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				requests <- body
				if len(requests) == 1 && !test.valid {
					w.Header().Set(common.RequestIdKey, "rejected-parent-request")
					w.Header().Set("Content-Type", "application/json")
					rejection := test.rejection
					if rejection == "" {
						w.WriteHeader(http.StatusBadRequest)
						rejection = `{"error":{"message":"previous_response_id is not available for this user","type":"invalid_request_error","param":"previous_response_id"}}`
					} else {
						w.WriteHeader(http.StatusNotFound)
					}
					_, _ = io.WriteString(w, rejection)
					return
				}
				if test.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_recovered\"}}\n\n"+
						"data: {\"type\":\"response.output_text.delta\",\"delta\":\"recovered\"}\n\n"+
						"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_recovered\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"resp_recovered","object":"response","model":"gpt-test","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"recovered"}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`)
			}))
			t.Cleanup(server.Close)
			c, info, _ := newResponsesStreamRecoveryFixture(t, server.URL, test.stream)
			body := `{"model":"gpt-test","input":[{"role":"user","content":"earlier question"},{"role":"assistant","content":"earlier answer"},{"role":"user","content":"continue"}],"instructions":"keep my context","previous_response_id":"resp_missing","max_output_tokens":64,"temperature":0,"store":false,"metadata":{"trace":"keep"},"tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{}}}]}`
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			require.NoError(t, common.UnmarshalBodyReusable(c, info.Request))
			info.Request.(*dto.OpenAIResponsesRequest).Stream = common.GetPointer(test.stream)
			info.RelayFormat = types.RelayFormatOpenAIResponses
			common.SetContextKey(c, constant.ContextKeyChannelId, 892)
			billing := &streamRecoveryBillingRecorder{preConsumed: 1250}
			info.UserId, info.TokenId, info.UsingGroup = 891, 893, "default"
			info.StartTime, info.Billing, info.FinalPreConsumedQuota = time.Now(), billing, 1250
			info.PriceData = types.PriceData{ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250,
				GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}

			require.Nil(t, ResponsesHelper(c, info))
			assert.Equal(t, "resp_recovered", info.ChannelAffinityResponseID, "following turns must use the real new upstream response")
			if test.valid {
				require.Len(t, requests, 1)
				assert.Equal(t, "resp_missing", (<-requests)["previous_response_id"])
				assert.Equal(t, "resp_missing", info.Request.(*dto.OpenAIResponsesRequest).PreviousResponseID)
			} else {
				require.Len(t, requests, 2, "only the rejected continuation and one fresh submission may be sent")
				first, restarted := <-requests, <-requests
				assert.Equal(t, "resp_missing", first["previous_response_id"])
				assert.NotContains(t, restarted, "previous_response_id")
				delete(first, "previous_response_id")
				assert.Equal(t, first, restarted, "the new request must retain the complete supplied input and parameters")
				assert.Empty(t, info.Request.(*dto.OpenAIResponsesRequest).PreviousResponseID)
			}
			storage, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			raw, err := storage.Bytes()
			require.NoError(t, err)
			var saved map[string]any
			require.NoError(t, common.Unmarshal(raw, &saved))
			assert.Equal(t, test.valid, saved["previous_response_id"] != nil, "later channel retries must see the current body")
			assert.Empty(t, c.GetString(common.UpstreamRequestIdKey))
			assert.Equal(t, []int{12}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, 12, logs[0].Quota)
			assert.Equal(t, 892, logs[0].ChannelId)
			assert.Empty(t, logs[0].UpstreamRequestId, "the rejected attempt must not supply the successful request ID")
			var other map[string]any
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			admin, ok := other["admin_info"].(map[string]any)
			require.True(t, ok)
			if !test.valid {
				assert.Equal(t, true, admin["responses_continuation_restarted"])
			}
		})
	}
}

func TestResponsesContinuationRestartStopsAfterOneFreshSubmission(t *testing.T) {
	service.InitHttpClient()
	requests := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- string(body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"previous_response_id is not available for this user","type":"invalid_request_error"}}`)
	}))
	t.Cleanup(server.Close)
	c, info, _ := newResponsesStreamRecoveryFixture(t, server.URL, false)
	info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", PreviousResponseID: "resp_missing", Input: []byte(`"new question"`)}
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-test","previous_response_id":"resp_missing","input":"new question"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	err := ResponsesHelper(c, info)
	require.NotNil(t, err)
	assert.Equal(t, http.StatusBadRequest, err.StatusCode)
	require.Len(t, requests, 2)
	assert.Contains(t, <-requests, "previous_response_id")
	assert.NotContains(t, <-requests, "previous_response_id")
}

func TestResponsesContinuationRestartLeavesOtherRequestsUntouched(t *testing.T) {
	service.InitHttpClient()
	for _, test := range []struct {
		name, extra, input, errorBody, turnState                               string
		status                                                                 int
		passthrough, globalPassthrough, written, headerOverride, paramOverride bool
	}{
		{name: "unrelated 400", errorBody: `{"error":{"message":"invalid max_output_tokens","type":"invalid_request_error"}}`},
		{name: "ambiguous invalid parent", errorBody: `{"error":{"message":"previous_response_id is invalid","type":"invalid_request_error"}}`},
		{name: "context decryption", errorBody: `{"error":{"message":"encrypted content could not be verified","type":"invalid_request_error"}}`},
		{name: "server failure", status: 503},
		{name: "body passthrough", passthrough: true},
		{name: "global passthrough", globalPassthrough: true},
		{name: "conversation", extra: `,"conversation":"conv_existing"`},
		{name: "background passthrough", extra: `,"background":true`, passthrough: true},
		{name: "builtin tool", extra: `,"tools":[{"type":"web_search"}]`},
		{name: "tool output only", input: `[{"type":"function_call_output","call_id":"call_old","output":"result"}]`},
		{name: "tool output with new question", input: `[{"type":"function_call_output","call_id":"call_old","output":"result"},{"role":"user","content":"continue"}]`},
		{name: "encrypted reasoning", input: `[{"type":"reasoning","encrypted_content":"old-state"},{"role":"user","content":"continue"}]`},
		{name: "item reference", input: `[{"type":"item_reference","id":"msg_existing"},{"role":"user","content":"continue"}]`},
		{name: "turn state", turnState: "old-state"},
		{name: "configured turn state", headerOverride: true},
		{name: "configured builtin tool", paramOverride: true},
		{name: "already published", written: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var requestCount atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestCount.Add(1)
				w.Header().Set("Content-Type", "application/json")
				status := test.status
				if status == 0 {
					status = http.StatusBadRequest
				}
				w.WriteHeader(status)
				body := test.errorBody
				if body == "" {
					body = `{"error":{"message":"previous_response_id is not available for this user","type":"invalid_request_error"}}`
				}
				_, _ = io.WriteString(w, body)
			}))
			t.Cleanup(server.Close)
			c, info, _ := newResponsesStreamRecoveryFixture(t, server.URL, false)
			input := test.input
			if input == "" {
				input = `"continue"`
			}
			body := `{"model":"gpt-test","previous_response_id":"resp_missing","input":` + input + test.extra + `}`
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Codex-Turn-State", test.turnState)
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			require.NoError(t, common.UnmarshalBodyReusable(c, info.Request))
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: test.passthrough})
			if test.headerOverride {
				common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, map[string]any{"X-Codex-Turn-State": "configured-state"})
			}
			if test.paramOverride {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"tools": []any{map[string]any{"type": "web_search"}}})
			}
			global := model_setting.GetGlobalSettings()
			previous := global.PassThroughRequestEnabled
			global.PassThroughRequestEnabled = test.globalPassthrough
			t.Cleanup(func() { global.PassThroughRequestEnabled = previous })
			if test.written {
				_, _ = c.Writer.WriteString("already published")
			}
			require.NotNil(t, ResponsesHelper(c, info))
			assert.EqualValues(t, 1, requestCount.Load(), "this failure must not be resubmitted without its parent")
			assert.Equal(t, "resp_missing", info.Request.(*dto.OpenAIResponsesRequest).PreviousResponseID)
		})
	}
}
