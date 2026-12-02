package sora

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMoonCurrentPTCapabilities(t *testing.T) {
	tests := []struct{ name, body, code string }{
		{"PT25 four seconds", `{"model":"seedance2.5-30-10-10-PT","prompt":"x","seconds":4,"resolution":"720p"}`, ""},
		{"PT20 object video", `{"model":"seedance2.0-9-3-3-PT","prompt":"x","seconds":5,"videos":[{"url":"https://example.com/v.mp4"}]}`, "reference_video_unsupported"},
		{"PT25 string video", `{"model":"seedance2.5-30-10-10-PT","prompt":"x","seconds":5,"reference_videos":["https://example.com/v.mp4"]}`, "reference_video_unsupported"},
		{"PT25 content video", `{"model":"seedance2.5-30-10-10-PT","content":[{"type":"text","text":"x"},{"type":"video_url","video_url":{"url":"https://example.com/v.mp4"}}],"seconds":5}`, "reference_video_unsupported"},
		{"PT25 materials video alias", `{"model":"seedance2.5-30-10-10-PT","prompt":"x","seconds":5,"materials":[{"type":"reference_video","url":"https://example.com/v.mp4"}]}`, "reference_video_unsupported"},
		{"fast PT unavailable", `{"model":"seedance2.0-fast-PT","prompt":"x","seconds":5}`, "model_not_ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := newMoonTestContext(t, tt.body)
			info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://moon.sixai.cc"}}
			a := &TaskAdaptor{}
			a.Init(info)
			err := a.ValidateRequestAndSetAction(ctx, info)
			if tt.code == "" {
				require.Nil(t, err)
				return
			}
			require.NotNil(t, err)
			assert.Equal(t, tt.code, err.Code)
		})
	}
}

func TestMoonFixedModelsChargeOnceAcrossSupportedDurations(t *testing.T) {
	for _, tt := range []struct {
		model   string
		seconds int
	}{
		{"SD2.5-30-10-10-PT-5.5", 4}, {"SD2.5-30-10-10-PT-5.5", 30},
		{"seedance2.5-30-10-10-6", 5}, {"seedance2.5-30-10-10-6", 30},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.model, tt.seconds), func(t *testing.T) {
			ctx := newMoonTestContext(t, fmt.Sprintf(`{"model":%q,"prompt":"x","seconds":%d,"resolution":"720p","videos":["https://example.com/v.mp4"]}`, tt.model, tt.seconds))
			info := &relaycommon.RelayInfo{OriginModelName: tt.model, TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://moon.sixai.cc"}}
			a := &TaskAdaptor{}
			a.Init(info)
			require.Nil(t, a.ValidateRequestAndSetAction(ctx, info))
			assert.Empty(t, a.EstimateBilling(ctx, info), "fixed task price must have no duration or media multiplier")
		})
	}
}

func TestMoonStringMediaAndOptionalFieldsSurviveForwarding(t *testing.T) {
	body := `{"model":"seedance-2-5-official","prompt":"x","duration":5,"resolution":"720p","videos":["https://example.com/v.mp4"],"images":[{"url":"https://example.com/i.jpg","role":"reference_image"}],"generate_audio":false,"watermark":false,"return_last_frame":false,"web_search":false,"camera_fixed":false,"seed":0,"future_option":{"id":9007199254740993}}`
	ctx := newMoonTestContext(t, body)
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://moon.sixai.cc", UpstreamModelName: "seedance-2-5-official"}}
	a := &TaskAdaptor{}
	a.Init(info)
	require.Nil(t, a.ValidateRequestAndSetAction(ctx, info))
	upstream, err := a.BuildRequestBody(ctx, info)
	require.NoError(t, err)
	encoded, err := io.ReadAll(upstream)
	require.NoError(t, err)
	assert.JSONEq(t, body, string(encoded))
	assert.Contains(t, string(encoded), "9007199254740993")
}

func TestMoonReleaseAndMissingModelUsageKeepPolling(t *testing.T) {
	a := &TaskAdaptor{baseURL: "https://moon.sixai.cc"}
	for _, body := range []string{
		`{"status":"release_pending"}`,
		`{"status":"completed","billing":{"mode":"video_tokens","state":"settled"},"data":[{"url":"https://example.com/v.mp4"}]}`,
		`{"status":"completed","data":[{"url":"https://example.com/v.mp4"}]}`,
	} {
		result, err := a.ParseTaskResult([]byte(body))
		require.NoError(t, err)
		assert.Equal(t, model.TaskStatusInProgress, result.Status)
	}
}

func TestMoonPendingUsageRetainsAvailableResultForReconciliation(t *testing.T) {
	result, err := (&TaskAdaptor{baseURL: "https://moon.sixai.cc"}).ParseTaskResult([]byte(`{"status":"usage_pending","model":"seedance-2-5-official","url":"https://example.com/v.mp4"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusInProgress, result.Status)
	assert.Equal(t, "https://example.com/v.mp4", result.Url)
}

func TestMoonPreparationUsesOnlyFreeQuoteAndAuthoritativeUpperBound(t *testing.T) {
	requests := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Equal(t, "/v1/video/quote", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		assert.Equal(t, "Moon-API/1.0", r.Header.Get("User-Agent"))
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), `"generate_audio":false`)
		_, err = io.WriteString(w, `{"model":"seedance-2-5-official","estimated_token_upper_bound":960000,"reserved_amount":1,"price_per_million_tokens":1}`)
		require.NoError(t, err)
	}))
	defer proxy.Close()
	ctx := newMoonTestContext(t, `{"model":"seedance-2-5-official","prompt":"x","duration":5,"resolution":"720p","videos":[{"url":"https://example.com/ref.mp4","durationSeconds":0}],"generate_audio":false}`)
	info := &relaycommon.RelayInfo{OriginModelName: "seedance-2-5-official", TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "http://moon.sixai.cc", ApiKey: "test-key", UpstreamModelName: "seedance-2-5-official", ChannelSetting: dto.ChannelSettings{Proxy: proxy.URL}}}
	a := &TaskAdaptor{}
	a.Init(info)
	require.Nil(t, a.ValidateRequestAndSetAction(ctx, info))
	preparer, ok := any(a).(interface {
		PrepareBilling(*gin.Context, *relaycommon.RelayInfo) *dto.TaskError
	})
	require.True(t, ok, "Moon token submission needs a failure-capable free-quote preparation hook")
	require.Nil(t, preparer.PrepareBilling(ctx, info))
	ratios := a.EstimateBilling(ctx, info)
	assert.InDelta(t, 3.84, ratios[moonTokenReservationRatioKey], 1e-12)
	assert.InDelta(t, 0.6, ratios[moonRateRatioKey], 1e-12)
	assert.Equal(t, 1, requests)
}

func TestMoonNamespacedIdempotencyOverridesRawClientKey(t *testing.T) {
	ctx := newMoonTestContext(t, `{}`)
	ctx.Request.Header.Set("Idempotency-Key", "same-customer-order")
	ctx.Set("moon_upstream_idempotency_key", "moon_user_scoped_123")
	request := httptest.NewRequest(http.MethodPost, "https://moon.sixai.cc/v1/videos", nil)
	require.NoError(t, (&TaskAdaptor{baseURL: "https://moon.sixai.cc"}).BuildRequestHeader(ctx, request, &relaycommon.RelayInfo{}))
	assert.Equal(t, "moon_user_scoped_123", request.Header.Get("Idempotency-Key"))
}

func TestMoonActualQuotaDistinguishesZeroUsageFromMissingUsage(t *testing.T) {
	a := &TaskAdaptor{baseURL: "https://moon.sixai.cc"}
	settler, ok := any(a).(interface {
		MoonActualQuota(*model.Task, *relaycommon.TaskInfo) (int, bool)
	})
	require.True(t, ok, "settlement must distinguish authoritative zero from missing usage")
	for _, tt := range []struct {
		body  string
		ready bool
		quota int
	}{
		{`{"status":"completed","usage":{"total_tokens":0}}`, true, 0},
		{`{"status":"completed","usage":{"total_tokens":100000}}`, true, 1380000},
		{`{"status":"completed","usage":{}}`, false, 0},
		{`{"status":"completed","usage":{"total_tokens":null}}`, false, 0},
	} {
		task := &model.Task{Data: []byte(tt.body), Quota: 999, Properties: model.Properties{OriginModelName: "seedance-2-0-mini-official"}, PrivateData: model.TaskPrivateData{BillingContext: &model.TaskBillingContext{OriginModelName: "seedance-2-0-mini-official", ModelRatio: 13.8, GroupRatio: 1}}}
		quota, ready := settler.MoonActualQuota(task, &relaycommon.TaskInfo{Status: model.TaskStatusSuccess})
		assert.Equal(t, tt.ready, ready)
		assert.Equal(t, tt.quota, quota)
	}
}

func TestMoonPreparationRejectsMissingValidatedRequest(t *testing.T) {
	a := &TaskAdaptor{baseURL: "https://moon.sixai.cc"}
	taskErr := a.PrepareBilling(newMoonTestContext(t, `{}`), &relaycommon.RelayInfo{})
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_request", taskErr.Code)
}

func TestMoonPreparationValidatesEveryModelFamilyWithFreeQuote(t *testing.T) {
	for _, modelName := range []string{"minimax-h3", "seedance2.0-9-3-3-PT", "seedance2.5-30-10-10-PT", "SD2.5-30-10-10-PT-5.5", "seedance2.5-30-10-10-6", "grok-v1.5-video"} {
		t.Run(modelName, func(t *testing.T) {
			requests := 0
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				assert.Equal(t, "/v1/video/quote", r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
				_, err := io.WriteString(w, `{"error":{"code":"invalid_reference"}}`)
				require.NoError(t, err)
			}))
			defer proxy.Close()
			ctx := newMoonTestContext(t, fmt.Sprintf(`{"model":%q,"prompt":"x","seconds":5}`, modelName))
			info := &relaycommon.RelayInfo{OriginModelName: modelName, TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "http://moon.sixai.cc", ChannelSetting: dto.ChannelSettings{Proxy: proxy.URL}}}
			a := &TaskAdaptor{}
			a.Init(info)
			require.Nil(t, a.ValidateRequestAndSetAction(ctx, info))
			taskErr := a.PrepareBilling(ctx, info)
			require.NotNil(t, taskErr)
			assert.Equal(t, "invalid_reference", taskErr.Code)
			assert.Equal(t, 1, requests)
		})
	}
}

func TestMoonPreparationRejectsInvalidAuthoritativeQuote(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"missing upper bound", `{}`, 200, "quote_unavailable"},
		{"zero upper bound", `{"estimated_token_upper_bound":0}`, 200, "quote_unavailable"},
		{"fractional upper bound", `{"estimated_token_upper_bound":1.5}`, 200, "quote_unavailable"},
		{"reservation exceeds quota range", `{"estimated_token_upper_bound":9223372036854775807}`, 200, "quote_unavailable"},
		{"provider rejection", `{"error":{"message":"upstream secret.sixai.cc secret-price=2","code":"invalid_resolution"}}`, 400, "invalid_resolution"},
		{"provider HTML error", `<html>upstream secret.sixai.cc secret-price=2</html>`, 503, "quote_unavailable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/video/quote", r.URL.Path)
				w.WriteHeader(tt.status)
				_, err := io.WriteString(w, tt.body)
				require.NoError(t, err)
			}))
			defer proxy.Close()
			ctx := newMoonTestContext(t, `{"model":"seedance-2-5-official","prompt":"x","duration":5,"resolution":"720p"}`)
			info := &relaycommon.RelayInfo{PriceData: types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}, TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "http://moon.sixai.cc", ChannelSetting: dto.ChannelSettings{Proxy: proxy.URL}}}
			a := &TaskAdaptor{}
			a.Init(info)
			require.Nil(t, a.ValidateRequestAndSetAction(ctx, info))
			taskErr := a.PrepareBilling(ctx, info)
			require.NotNil(t, taskErr)
			assert.Equal(t, tt.code, taskErr.Code)
			assert.NotContains(t, taskErr.Message, "secret")
			_, prepared := ctx.Get(moonQuoteContextKey)
			assert.False(t, prepared)
		})
	}
}

func TestMoonWanUsesAuthoritativeBillableSecondsAndKeepsSellRate(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/video/quote", r.URL.Path)
		_, err := io.WriteString(w, `{"model":"wan3.0-video","mode":"per_second","resolution":"720p","seconds":5,"reference_video_seconds":3,"billable_seconds":8,"unit_price":0.23,"total_credits":1.84,"reserved_quota":920000}`)
		require.NoError(t, err)
	}))
	defer proxy.Close()
	ctx := newMoonTestContext(t, `{"model":"wan3.0-video","prompt":"x","seconds":5,"resolution":"720p","videos":[{"url":"https://example.com/ref.mp4","duration":3}]}`)
	info := &relaycommon.RelayInfo{OriginModelName: "wan3.0-video", TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "http://moon.sixai.cc", ChannelSetting: dto.ChannelSettings{Proxy: proxy.URL}}}
	a := &TaskAdaptor{}
	a.Init(info)
	require.Nil(t, a.ValidateRequestAndSetAction(ctx, info))
	quote, taskErr := a.MoonVideoQuote(ctx, info)
	require.Nil(t, taskErr)
	assert.Equal(t, 8.0, quote.BillableSeconds)
	assert.InDelta(t, 0.276, quote.UnitPrice, 1e-12)
	ratios := a.EstimateBilling(ctx, info)
	assert.Equal(t, 8.0, ratios["seconds"])
	assert.InDelta(t, 0.276/0.228, ratios[moonResolutionRatioKey], 1e-12)
}

func TestMoonFixedModelsRejectUnsupportedDurationAndResolution(t *testing.T) {
	for _, tt := range []struct {
		model      string
		seconds    int
		resolution string
		code       string
	}{
		{"SD2.5-30-10-10-PT-5.5", 3, "720p", "invalid_seconds"},
		{"SD2.5-30-10-10-PT-5.5", 31, "720p", "invalid_seconds"},
		{"seedance2.5-30-10-10-6", 4, "720p", "invalid_seconds"},
		{"seedance2.5-30-10-10-6", 31, "720p", "invalid_seconds"},
		{"SD2.5-30-10-10-PT-5.5", 5, "1080p", "unsupported_pricing_tier"},
		{"seedance2.5-30-10-10-6", 5, "480p", "unsupported_pricing_tier"},
	} {
		ctx := newMoonTestContext(t, fmt.Sprintf(`{"model":%q,"prompt":"x","seconds":%d,"resolution":%q}`, tt.model, tt.seconds, tt.resolution))
		info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://moon.sixai.cc"}}
		a := &TaskAdaptor{}
		a.Init(info)
		taskErr := a.ValidateRequestAndSetAction(ctx, info)
		require.NotNil(t, taskErr)
		assert.Equal(t, tt.code, taskErr.Code)
	}
}
