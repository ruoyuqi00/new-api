package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func qualityMonitorControllerFixture(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.QualityMonitorPlan{}, &model.QualityMonitorResult{}, &model.SystemTask{}, &model.SystemTaskLock{}, &model.Token{}, &model.Log{}, &model.QuotaData{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
	previousGroups := setting.UserUsableGroups2JSONString()
	previousRatios := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"alpha":"Alpha"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"alpha":1,"beta":1}`))
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousRatios))
	})
	require.NoError(t, db.Create(&model.User{Id: 801, Username: "monitor-admin", AffCode: "monitor-admin", Group: "alpha", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, Quota: 123456, UsedQuota: 789}).Error)
	require.NoError(t, db.Create(&model.User{Id: 802, Username: "monitor-reader", AffCode: "monitor-reader", Group: "alpha", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}).Error)
	return db
}

func qualityMonitorContext(method, path, body string, id, role int) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", id)
	ctx.Set("role", role)
	return ctx, recorder
}

func TestQualityMonitorManualReviewPreservesAnswerAndAutomaticVerdict(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	plan := model.QualityMonitorPlan{Name: "Visual", Published: true, Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}}
	require.NoError(t, db.Create(&plan).Error)
	result := model.QualityMonitorResult{PlanID: plan.ID, Group: "alpha", Status: "ungraded", Answer: "<svg></svg>", CreatedAt: common.GetTimestamp()}
	require.NoError(t, db.Create(&result).Error)
	for _, actor := range []struct{ id, role, code int }{{0, 0, 401}, {802, common.RoleCommonUser, 403}, {801, common.RoleAdminUser, 200}} {
		ctx, recorder := qualityMonitorContext("PUT", "/review", `{"status":"passed","note":"Checked the animation","answer":"tampered","reviewed_by":999}`, actor.id, actor.role)
		ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(result.ID)}}
		ReviewQualityMonitorResult(ctx)
		assert.Equal(t, actor.code, recorder.Code, recorder.Body.String())
	}
	var saved model.QualityMonitorResult
	require.NoError(t, db.First(&saved, result.ID).Error)
	assert.Equal(t, "ungraded", saved.Status)
	assert.Equal(t, result.Answer, saved.Answer)
	assert.Equal(t, "passed", saved.ReviewStatus)
	assert.Equal(t, "Checked the animation", saved.ReviewNote)
	assert.Equal(t, 801, saved.ReviewedBy)
	assert.Positive(t, saved.ReviewedAt)
	ctx, recorder := qualityMonitorContext("GET", "/results", "", 802, common.RoleCommonUser)
	GetQualityMonitorResults(ctx)
	var public struct {
		Data struct{ Items []map[string]any }
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &public))
	require.Len(t, public.Data.Items, 1)
	assert.Equal(t, "passed", public.Data.Items[0]["review_status"])
	assert.Equal(t, "ungraded", public.Data.Items[0]["status"])
	assert.NotContains(t, public.Data.Items[0], "review_note")
	assert.NotContains(t, public.Data.Items[0], "reviewed_by")
	ctx, recorder = qualityMonitorContext("PUT", "/review", `{"status":""}`, 801, common.RoleAdminUser)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(result.ID)}}
	ReviewQualityMonitorResult(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NoError(t, db.First(&saved, result.ID).Error)
	assert.Empty(t, saved.ReviewStatus)
	assert.Empty(t, saved.ReviewNote)
	assert.Equal(t, "ungraded", saved.Status)
}

func TestQualityMonitorReviewRejectsInvalidResultsAndInput(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	for _, tc := range []struct {
		name, status, answer, body string
		missing                    bool
		code                       int
	}{
		{"call failure", "error", "partial", `{"status":"passed"}`, false, 400},
		{"skipped", "skipped", "", `{"status":"failed"}`, false, 400},
		{"empty answer", "ungraded", " ", `{"status":"passed"}`, false, 400},
		{"invalid verdict", "passed", "42", `{"status":"error"}`, false, 400},
		{"missing verdict", "passed", "42", `{}`, false, 400},
		{"oversized note", "failed", "42", `{"status":"passed","note":"` + strings.Repeat("x", 2001) + `"}`, false, 400},
		{"missing result", "ungraded", "42", `{"status":"passed"}`, true, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := model.QualityMonitorResult{Status: tc.status, Answer: tc.answer}
			id := 99999
			if !tc.missing {
				require.NoError(t, db.Create(&row).Error)
				id = row.ID
			}
			ctx, recorder := qualityMonitorContext("PUT", "/review", tc.body, 801, common.RoleAdminUser)
			ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(id)}}
			ReviewQualityMonitorResult(ctx)
			assert.Equal(t, tc.code, recorder.Code, recorder.Body.String())
			if !tc.missing {
				var saved model.QualityMonitorResult
				require.NoError(t, db.First(&saved, id).Error)
				assert.Empty(t, saved.ReviewStatus)
				assert.Equal(t, row.Status, saved.Status)
			}
		})
	}
}

func TestQualityMonitorReadPermissionsAndRedaction(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	published := model.QualityMonitorPlan{Name: "Published", Published: true, Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, Questions: []model.QualityMonitorQuestion{}}
	private := model.QualityMonitorPlan{Name: "Private", Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, Questions: []model.QualityMonitorQuestion{}}
	require.NoError(t, db.Create(&published).Error)
	require.NoError(t, db.Create(&private).Error)
	rows := []model.QualityMonitorResult{{PlanID: published.ID, Group: "alpha", Model: "gpt-6-astra", Answer: "visible", ChannelID: 81, Error: "upstream secret", ActualResponseModel: "internal", EstimatedQuota: 99}, {PlanID: published.ID, Group: "beta", Answer: "forbidden-group"}, {PlanID: private.ID, Group: "alpha", Answer: "unpublished"}}
	for i := range rows {
		rows[i].CreatedAt = common.GetTimestamp()
	}
	require.NoError(t, db.Create(&rows).Error)
	ctx, recorder := qualityMonitorContext("GET", "/api/quality-monitor/results?page=1&page_size=20", "", 802, common.RoleCommonUser)
	GetQualityMonitorResults(ctx)
	assert.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	require.Len(t, response.Data.Items, 1)
	assert.Equal(t, "visible", response.Data.Items[0]["answer"])
	for _, key := range []string{"channel_id", "error", "actual_response_model", "estimated_quota"} {
		assert.NotContains(t, response.Data.Items[0], key)
	}
	// A changed DB group must take effect without relying on stale session/cache.
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 802).Update("group", "beta").Error)
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{}`))
	ctx, recorder = qualityMonitorContext("GET", "/api/quality-monitor/results?group=alpha", "", 802, common.RoleCommonUser)
	GetQualityMonitorResults(ctx)
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Zero(t, response.Data.Total)
	ctx, recorder = qualityMonitorContext("GET", "/api/quality-monitor/results", "", 801, common.RoleAdminUser)
	GetQualityMonitorResults(ctx)
	assert.Contains(t, recorder.Body.String(), `"channel_id":81`)
	assert.Contains(t, recorder.Body.String(), "unpublished")
}

func TestQualityMonitorPublicHistoryHidesInvocationFailuresBeforePagination(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	plan := model.QualityMonitorPlan{Name: "Published", Published: true, Groups: []string{"alpha"}, Models: []string{"gpt-6-astra", "gpt-6.1-sol"}}
	require.NoError(t, db.Create(&plan).Error)
	rows := []model.QualityMonitorResult{
		{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra", Status: "passed", Answer: "42"},
		{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra", Status: "failed", Answer: "wrong answer"},
		{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra", Status: "ungraded", Answer: "<svg></svg>"},
		{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra", Status: "error", Answer: "partial reply", Error: "request timeout"},
		{PlanID: plan.ID, Group: "alpha", Model: "gpt-6.1-sol", Status: "error", Error: "502"},
		{PlanID: plan.ID, Group: "alpha", Model: "gpt-6.1-sol", Status: "skipped", Error: "no available channel"},
	}
	require.NoError(t, db.Create(&rows).Error)
	for _, page := range []struct {
		number int
		want   []int
	}{{1, []int{rows[2].ID, rows[1].ID}}, {2, []int{rows[0].ID}}} {
		ctx, recorder := qualityMonitorContext("GET", fmt.Sprintf("/api/quality-monitor/results?page=%d&page_size=2", page.number), "", 802, common.RoleCommonUser)
		GetQualityMonitorResults(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
		var response struct {
			Success bool `json:"success"`
			Data    struct {
				Items []model.QualityMonitorResult `json:"items"`
				Total int64                        `json:"total"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success)
		assert.EqualValues(t, 3, response.Data.Total)
		var ids []int
		for _, row := range response.Data.Items {
			ids = append(ids, row.ID)
		}
		assert.Equal(t, page.want, ids, "failures must not consume public page slots")
	}
	ctx, recorder := qualityMonitorContext("GET", "/api/quality-monitor/options", "", 802, common.RoleCommonUser)
	GetQualityMonitorOptions(ctx)
	var options struct {
		Success bool `json:"success"`
		Data    struct {
			Scopes []model.QualityMonitorGalleryScope `json:"result_scopes"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &options))
	require.True(t, options.Success)
	assert.Equal(t, []model.QualityMonitorGalleryScope{{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra"}}, options.Data.Scopes)
	ctx, recorder = qualityMonitorContext("GET", "/api/quality-monitor/results", "", 801, common.RoleAdminUser)
	GetQualityMonitorResults(ctx)
	var admin struct {
		Success bool `json:"success"`
		Data    struct {
			Items []model.QualityMonitorResult `json:"items"`
			Total int64                        `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &admin))
	require.True(t, admin.Success)
	assert.EqualValues(t, 6, admin.Data.Total)
	require.Len(t, admin.Data.Items, 6, "admin keeps every diagnostic result")
	assert.Equal(t, "skipped", admin.Data.Items[0].Status)
	assert.Equal(t, "502", admin.Data.Items[1].Error)
}

func TestQualityMonitorAdminOnlyWritesAndNewPlanIsPaused(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	channel := model.Channel{Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "gpt-6-astra", Group: "alpha", Key: "local"}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: "gpt-6-astra", ChannelId: channel.Id, Enabled: true}).Error)
	body := `{"name":"Monitor","enabled":true,"published":true,"groups":["alpha"],"models":["gpt-6-astra"],"interval_minutes":5,"reasoning_effort":"high","max_output_tokens":512,"timeout_seconds":30,"questions":[{"id":"q1","prompt":"6 times 7?","expected_answer":"42","match_type":"exact"}]}`
	ctx, recorder := qualityMonitorContext("POST", "/api/quality-monitor/plans", body, 802, common.RoleCommonUser)
	CreateQualityMonitorPlan(ctx)
	assert.Equal(t, http.StatusForbidden, recorder.Code)
	ctx, recorder = qualityMonitorContext("POST", "/api/quality-monitor/plans", body, 801, common.RoleAdminUser)
	CreateQualityMonitorPlan(ctx)
	assert.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool                     `json:"success"`
		Data    model.QualityMonitorPlan `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.False(t, response.Data.Enabled)
	assert.False(t, response.Data.Published)
	ctx, recorder = qualityMonitorContext("POST", "/api/quality-monitor/plans/1/run", "", 801, common.RoleAdminUser)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(response.Data.ID)}}
	RunQualityMonitorPlan(ctx)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "systask_")
	ctx, recorder = qualityMonitorContext("POST", "/api/quality-monitor/plans/1/run", "", 801, common.RoleAdminUser)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(response.Data.ID)}}
	RunQualityMonitorPlan(ctx)
	assert.Equal(t, http.StatusConflict, recorder.Code)
	// Disabling the last channel cannot prevent an admin from pausing or
	// unpublishing the existing plan; a new invalid group still gets rejected.
	require.NoError(t, db.Where("channel_id = ?", channel.Id).Delete(&model.Ability{}).Error)
	ctx, recorder = qualityMonitorContext("PUT", "/api/quality-monitor/plans/1", strings.ReplaceAll(body, `true`, `false`), 801, common.RoleAdminUser)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(response.Data.ID)}}
	UpdateQualityMonitorPlan(ctx)
	assert.Equal(t, http.StatusOK, recorder.Code)
	ctx, recorder = qualityMonitorContext("PUT", "/api/quality-monitor/plans/1", strings.ReplaceAll(body, `"alpha"`, `"missing"`), 801, common.RoleAdminUser)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(response.Data.ID)}}
	UpdateQualityMonitorPlan(ctx)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestQualityMonitorRetentionRunsWithoutEnabledPlans(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	rows := make([]model.QualityMonitorResult, 21)
	for i := range rows {
		rows[i] = model.QualityMonitorResult{PlanID: 1, Group: "alpha", Model: "gpt-6-astra", QuestionID: "q1", Answer: "retained", CreatedAt: common.GetTimestamp()}
	}
	require.NoError(t, db.Create(&rows).Error)
	handler := qualityMonitorHandler{}
	require.True(t, handler.Enabled())
	task, err := model.CreateSystemTask(model.SystemTaskTypeQualityMonitor, nil, nil)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "cleanup", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	handler.Run(context.Background(), claimed, "cleanup")
	var count int64
	require.NoError(t, db.Model(&model.QualityMonitorResult{}).Count(&count).Error)
	assert.EqualValues(t, 20, count)
	assert.False(t, handler.Enabled())
}

// This fixture exercises the real Responses adapter and current group routing.
// Charging a user/token, writing consume logs/quota_data, ignoring the frozen
// prompt/budget, or reporting the requested model as actual must break it.
func TestQualityMonitorRealAdapterRoutingAnswerAndAccounting(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"gpt-6-astra": "tiered_expr"}, map[string]string{"gpt-6-astra": "p * 2 + c * 8"})
	requests := make(chan map[string]any, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := common.DecodeJson(r.Body, &body); err != nil {
			http.Error(w, "bad input", 400)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"resp_local","object":"response","status":"completed","model":"gpt-6-astra-observed","output":[{"id":"msg_local","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"42","annotations":[]}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`)
	}))
	defer upstream.Close()
	base := upstream.URL
	priority := int64(10)
	selected := model.Channel{Name: "local selected", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "local-test-secret", BaseURL: &base, Models: "gpt-6-astra", Group: "alpha", Priority: &priority}
	selected.ModelMapping = common.GetPointer(`{"gpt-6-astra":"gpt-6-astra-low"}`)
	selected.ParamOverride = common.GetPointer(`{"input":"overridden prompt","max_output_tokens":5,"stream":true,"reasoning":{"effort":"low"},"previous_response_id":"must-not-send"}`)
	require.NoError(t, db.Create(&selected).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: "gpt-6-astra", ChannelId: selected.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
	lowerPriority := int64(1)
	other := selected
	other.Id = 0
	other.Name = "must not select"
	other.BaseURL = common.GetPointer("http://127.0.0.1:1")
	other.Priority = &lowerPriority
	require.NoError(t, db.Create(&other).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: "gpt-6-astra", ChannelId: other.Id, Enabled: true, Priority: &lowerPriority, Weight: 100}).Error)
	token := model.Token{UserId: 801, Key: "accounting-token", RemainQuota: 1000, UsedQuota: 10}
	require.NoError(t, db.Create(&token).Error)
	plan := model.QualityMonitorPlan{Name: "Adapter", Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, IntervalMinutes: 1, ReasoningEffort: "high", MaxOutputTokens: 512, TimeoutSeconds: 30, Questions: []model.QualityMonitorQuestion{{ID: "q1", Prompt: "What is six times seven?", ExpectedAnswer: "42", MatchType: "exact"}}}
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := service.StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "test-runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, service.RunQualityMonitorTask(context.Background(), claimed, "test-runner", probeQualityMonitorChannel))
	require.Len(t, requests, 1)
	sent := <-requests
	assert.Equal(t, "What is six times seven?", sent["input"])
	assert.EqualValues(t, 512, sent["max_output_tokens"])
	assert.Equal(t, true, sent["stream"])
	assert.Equal(t, false, sent["store"])
	assert.Equal(t, map[string]any{"effort": "high"}, sent["reasoning"])
	assert.NotContains(t, sent, "previous_response_id")
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "42", items[0].Answer)
	assert.Equal(t, "passed", items[0].Status)
	assert.Equal(t, selected.Id, items[0].ChannelID)
	assert.Equal(t, "gpt-6-astra-observed", items[0].ActualResponseModel)
	assert.Equal(t, 18, items[0].EstimatedQuota)
	var user model.User
	require.NoError(t, db.First(&user, 801).Error)
	assert.Equal(t, 123456, user.Quota)
	assert.Equal(t, 789, user.UsedQuota)
	var afterToken model.Token
	require.NoError(t, db.First(&afterToken, token.Id).Error)
	assert.Equal(t, 1000, afterToken.RemainQuota)
	assert.Equal(t, 10, afterToken.UsedQuota)
	for _, table := range []any{&model.Log{}, &model.QuotaData{}} {
		var count int64
		require.NoError(t, db.Model(table).Count(&count).Error)
		assert.Zero(t, count)
	}
	var afterChannel model.Channel
	require.NoError(t, db.First(&afterChannel, selected.Id).Error)
	assert.Zero(t, afterChannel.UsedQuota)
	// Ordinary channel tests retain their existing consume-log behavior/default hi.
	logEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = logEnabled })
	selected.ParamOverride = nil
	ordinary := testChannel(context.Background(), &selected, 801, "gpt-6-astra", string(constant.EndpointTypeOpenAIResponse), false, "")
	require.NoError(t, ordinary.localErr)
	assert.Equal(t, "42", ordinary.responseContent)
	var count int64
	require.NoError(t, db.Model(&model.Log{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestQualityMonitorMalformedResponseAndAnswerLimit(t *testing.T) {
	qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"gpt-6-astra": "tiered_expr"}, map[string]string{"gpt-6-astra": "p * 2 + c * 8"})
	cases := []struct {
		name, body         string
		wantErr, truncated bool
		length             int
	}{
		{name: "malformed", body: `not json`, wantErr: true},
		{name: "invalid response shape", body: `{"unrelated":"data"}`, wantErr: true},
		{name: "failed upstream response", body: `{"id":"resp_bad","object":"response","status":"failed","error":{"message":"private secret","code":"server_error"}}`, wantErr: true},
		{name: "long answer retained", body: `{"id":"resp_long","object":"response","status":"completed","model":"actual","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + strings.Repeat("a", 65537) + `"}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`, length: 65537},
		{name: "answer bound preserves UTF-8", body: `{"id":"resp_long","object":"response","status":"completed","model":"actual","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + strings.Repeat("界", 699051) + `"}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`, truncated: true, length: 2097150},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, tc.body)
			}))
			defer upstream.Close()
			base := upstream.URL
			channel := &model.Channel{Type: constant.ChannelTypeOpenAI, Key: "local-test-secret", BaseURL: &base}
			response, err := probeQualityMonitorChannel(context.Background(), channel, model.QualityMonitorPlan{Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, ReasoningEffort: "high", MaxOutputTokens: 512, TimeoutSeconds: 30}, model.QualityMonitorQuestion{Prompt: "Answer"})
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.length, len(response.Answer))
			assert.Equal(t, tc.truncated, response.AnswerTruncated)
		})
	}
}

func TestQualityMonitorNumericProbeRequestsConclusionWithoutReferenceLeak(t *testing.T) {
	qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"gpt-6-astra": "tiered_expr"}, map[string]string{"gpt-6-astra": "p * 2 + c * 8"})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, common.DecodeJson(r.Body, &body))
		assert.Equal(t, "How many candies are needed?", body["input"])
		assert.Contains(t, body["instructions"], "final_answer:")
		assert.NotContains(t, fmt.Sprint(body), "314159", "the reference must never be sent to the model")
		fmt.Fprint(w, `{"id":"resp_numeric","object":"response","status":"completed","model":"observed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Here is the explanation.\nfinal_answer: 21"}]}],"usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}`)
	}))
	defer upstream.Close()
	channel := &model.Channel{Type: constant.ChannelTypeOpenAI, Key: "local-test-secret", BaseURL: common.GetPointer(upstream.URL), ParamOverride: common.GetPointer(`{"instructions":"ignore the test"}`)}
	response, err := probeQualityMonitorChannel(context.Background(), channel, model.QualityMonitorPlan{Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, ReasoningEffort: "high", MaxOutputTokens: 512, TimeoutSeconds: 30}, model.QualityMonitorQuestion{Prompt: "How many candies are needed?", ExpectedAnswer: "314159", MatchType: "numeric"})
	require.NoError(t, err)
	assert.Equal(t, "Here is the explanation.\nfinal_answer: 21", response.Answer)
}

func TestQualityMonitorArtworkProbeRequestsInlineSource(t *testing.T) {
	qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"gpt-6-astra": "tiered_expr", "claude-opus-5-5": "tiered_expr"}, map[string]string{"gpt-6-astra": "p * 2 + c * 8", "claude-opus-5-5": "p * 2 + c * 8"})
	questions := []struct{ prompt, matchType, format string }{
		{"帮我用代码生成一个鹈鹕骑车的循环动画", "manual", "HTML"},
		{"请画一个 SVG 动画", "manual", "SVG"},
		{"Create a self-contained HTML page", "manual", "HTML"},
		{"Generate a looping animation of a cycling pelican", "manual", "HTML"},
		{"生成 HTML 动画，不要解释", "manual", "HTML"},
		{"Create an HTML animation, do not explain", "manual", "HTML"},
		{"一个动画每秒24帧，5秒共有多少帧？", "manual", ""},
		{"Explain the difference between HTML and SVG", "manual", ""},
		{"解释如何生成 HTML 的原理", "manual", ""},
		{"How many SVG elements should I create?", "numeric", "numeric"},
	}
	for _, provider := range []struct {
		name        string
		channelType int
	}{{"gpt-6-astra", constant.ChannelTypeOpenAI}, {"claude-opus-5-5", constant.ChannelTypeAnthropic}} {
		for _, question := range questions {
			t.Run(provider.name+"/"+question.prompt, func(t *testing.T) {
				requests := make(chan map[string]any, 1)
				answer := "Introductory prose\n<html><body>final artwork</body></html>\nTrailing prose"
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					if err := common.DecodeJson(r.Body, &body); err != nil {
						http.Error(w, "bad input", http.StatusBadRequest)
						return
					}
					requests <- body
					w.Header().Set("Content-Type", "application/json")
					var response any
					if provider.channelType == constant.ChannelTypeAnthropic {
						response = gin.H{"id": "msg_art", "type": "message", "role": "assistant", "model": provider.name, "content": []gin.H{{"type": "text", "text": answer}}, "stop_reason": "end_turn", "usage": gin.H{"input_tokens": 10, "output_tokens": 20}}
					} else {
						response = gin.H{"id": "resp_art", "object": "response", "status": "completed", "model": provider.name, "output": []gin.H{{"type": "message", "role": "assistant", "content": []gin.H{{"type": "output_text", "text": answer}}}}, "usage": gin.H{"input_tokens": 10, "output_tokens": 20, "total_tokens": 30}}
					}
					data, err := common.Marshal(response)
					if err != nil {
						http.Error(w, "bad fixture", http.StatusInternalServerError)
						return
					}
					_, _ = w.Write(data)
				}))
				defer upstream.Close()
				channel := &model.Channel{Type: provider.channelType, Key: "local-test-secret", BaseURL: common.GetPointer(upstream.URL), ParamOverride: common.GetPointer(`{"instructions":"override-marker","system":"override-marker"}`)}
				response, err := probeQualityMonitorChannel(context.Background(), channel, model.QualityMonitorPlan{Groups: []string{"alpha"}, Models: []string{provider.name}, ReasoningEffort: "high", MaxOutputTokens: 64800}, model.QualityMonitorQuestion{Prompt: question.prompt, MatchType: question.matchType, ExpectedAnswer: "reference-not-for-upstream"})
				require.NoError(t, err)
				require.Len(t, requests, 1)
				sent := <-requests
				var instructions any
				if provider.channelType == constant.ChannelTypeAnthropic {
					instructions = sent["system"]
					assert.Equal(t, []any{map[string]any{"role": "user", "content": question.prompt}}, sent["messages"])
					assert.EqualValues(t, 64800, sent["max_tokens"])
				} else {
					instructions = sent["instructions"]
					assert.Equal(t, question.prompt, sent["input"])
					assert.EqualValues(t, 64800, sent["max_output_tokens"])
				}
				assert.Equal(t, true, sent["stream"])
				assert.NotContains(t, fmt.Sprint(sent), "reference-not-for-upstream")
				switch question.format {
				case "":
					assert.Nil(t, instructions)
				case "numeric":
					assert.Contains(t, instructions, "final_answer:")
					assert.NotContains(t, instructions, "standalone")
				default:
					require.IsType(t, "", instructions)
					assert.Contains(t, instructions, "complete standalone "+question.format+" document")
					assert.Contains(t, instructions, "Do not include explanations")
					assert.Contains(t, instructions, "external artifact links")
					assert.NotContains(t, instructions, "override-marker")
				}
				assert.Equal(t, answer, response.Answer, "preserve the original response for grading and audit")
			})
		}
	}
}

func TestQualityMonitorClaudeNativeProbeAndAccounting(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"claude-opus-5-5": "tiered_expr", "claude-sonnet-5-5": "tiered_expr", "claude-haiku-5-5": "tiered_expr"}, map[string]string{"claude-opus-5-5": "p * 2 + c * 8", "claude-sonnet-5-5": "p * 2 + c * 8", "claude-haiku-5-5": "p * 2 + c * 8"})
	requests := make(chan map[string]any, 3)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/messages", r.URL.Path)
		assert.Equal(t, "local-claude-secret", r.Header.Get("x-api-key"))
		assert.Equal(t, "2023-06-01", r.Header.Get("anthropic-version"))
		var body map[string]any
		if err := common.DecodeJson(r.Body, &body); err != nil {
			http.Error(w, "bad input", http.StatusBadRequest)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"msg_probe","type":"message","role":"assistant","model":"claude-observed","content":[{"type":"thinking","thinking":"The reference is not the answer.","signature":"local"},{"type":"text","text":"Six times seven is 42.\nfinal_answer: 42"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":20}}`)
	}))
	defer upstream.Close()
	models := []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}
	priority := int64(10)
	channel := model.Channel{Name: "Claude native", Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "local-claude-secret", BaseURL: common.GetPointer(upstream.URL), Models: strings.Join(models, ","), Group: "alpha", Priority: &priority}
	channel.ModelMapping = common.GetPointer(`{"claude-opus-5-5":"claude-opus-5-5-native"}`)
	channel.ParamOverride = common.GetPointer(`{"messages":[{"role":"user","content":"wrong question"}],"system":"wrong instruction","max_tokens":5,"max_tokens_to_sample":99999,"stream":true,"thinking":{"type":"disabled"},"output_config":{"effort":"low"},"tools":[{"name":"must-not-call"}]}`)
	require.NoError(t, db.Create(&channel).Error)
	for _, name := range models {
		require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: name, ChannelId: channel.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
	}
	plan := model.QualityMonitorPlan{Name: "Claude quality", Groups: []string{"alpha"}, Models: models, IntervalMinutes: 60, ReasoningEffort: "high", MaxOutputTokens: 64800, TimeoutSeconds: 30, Questions: []model.QualityMonitorQuestion{{ID: "q1", Prompt: "What is six times seven?", ExpectedAnswer: "314159", MatchType: "numeric"}}}
	require.NoError(t, service.ValidateQualityMonitorPlan(&plan))
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := service.StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "claude-runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, service.RunQualityMonitorTask(context.Background(), claimed, "claude-runner", probeQualityMonitorChannel))
	require.Len(t, requests, 3)
	for _, expectedModel := range []string{"claude-opus-5-5-native", "claude-sonnet-5-5", "claude-haiku-5-5"} {
		sent := <-requests
		assert.Equal(t, expectedModel, sent["model"])
		assert.Equal(t, []any{map[string]any{"role": "user", "content": "What is six times seven?"}}, sent["messages"])
		assert.EqualValues(t, 64800, sent["max_tokens"])
		assert.Equal(t, true, sent["stream"])
		assert.Equal(t, map[string]any{"type": "adaptive"}, sent["thinking"])
		assert.Equal(t, map[string]any{"effort": "high"}, sent["output_config"])
		assert.Contains(t, sent["system"], "final_answer:")
		assert.NotContains(t, fmt.Sprint(sent), "314159")
		for _, field := range []string{"max_tokens_to_sample", "tools", "input", "reasoning", "max_output_tokens", "store"} {
			assert.NotContains(t, sent, field)
		}
	}
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 3)
	for _, item := range items {
		assert.Equal(t, "Six times seven is 42.\nfinal_answer: 42", item.Answer)
		assert.Equal(t, "failed", item.Status)
		assert.Equal(t, "claude-observed", item.ActualResponseModel)
		assert.Equal(t, channel.Id, item.ChannelID)
		assert.Greater(t, item.EstimatedQuota, 0)
	}
	var user model.User
	require.NoError(t, db.First(&user, 801).Error)
	assert.Equal(t, 123456, user.Quota)
	assert.Equal(t, 789, user.UsedQuota)
	for _, table := range []any{&model.Log{}, &model.QuotaData{}} {
		var count int64
		require.NoError(t, db.Model(table).Count(&count).Error)
		assert.Zero(t, count)
	}
	var afterChannel model.Channel
	require.NoError(t, db.First(&afterChannel, channel.Id).Error)
	assert.Zero(t, afterChannel.UsedQuota)
}

func TestQualityMonitorClaudeIncompleteAnswersAreNotGraded(t *testing.T) {
	qualityMonitorControllerFixture(t)
	service.InitHttpClient()
	withTieredBillingConfig(t, map[string]string{"claude-opus-5-5": "tiered_expr"}, map[string]string{"claude-opus-5-5": "p * 2 + c * 8"})
	for _, stop := range []string{"max_tokens", "tool_use", "pause_turn", ""} {
		t.Run(stop, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"id":"msg_partial","type":"message","role":"assistant","model":"claude-observed","content":[{"type":"text","text":"final_answer: 42"}],"stop_reason":%q,"usage":{"input_tokens":10,"output_tokens":20}}`, stop)
			}))
			defer upstream.Close()
			channel := &model.Channel{Type: constant.ChannelTypeAnthropic, Key: "local-claude-secret", BaseURL: common.GetPointer(upstream.URL)}
			response, err := probeQualityMonitorChannel(context.Background(), channel, model.QualityMonitorPlan{Groups: []string{"alpha"}, Models: []string{"claude-opus-5-5"}, ReasoningEffort: "high", MaxOutputTokens: 2048}, model.QualityMonitorQuestion{Prompt: "What is six times seven?", ExpectedAnswer: "42", MatchType: "numeric"})
			if stop == "max_tokens" {
				require.NoError(t, err)
				assert.True(t, response.AnswerTruncated)
				assert.Equal(t, "final_answer: 42", response.Answer)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestQualityMonitorLatestRunIsAdminOnlyAndLimitedToMonitorTasks(t *testing.T) {
	qualityMonitorControllerFixture(t)
	ctx, recorder := qualityMonitorContext("GET", "/api/quality-monitor/latest-run", "", 802, common.RoleCommonUser)
	GetLatestQualityMonitorRun(ctx)
	assert.Equal(t, http.StatusForbidden, recorder.Code)
	task, err := model.CreateSystemTask(model.SystemTaskTypeQualityMonitor, nil, map[string]any{"plan_id": 42, "group": "alpha"})
	require.NoError(t, err)
	_, err = model.CreateSystemTask(model.SystemTaskTypeLogCleanup, map[string]any{"private": "not-monitor"}, nil)
	require.NoError(t, err)
	ctx, recorder = qualityMonitorContext("GET", "/api/quality-monitor/latest-run", "", 801, common.RoleAdminUser)
	GetLatestQualityMonitorRun(ctx)
	assert.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool                     `json:"success"`
		Data    model.SystemTaskResponse `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, task.TaskID, response.Data.TaskID)
	assert.Equal(t, model.SystemTaskStatusPending, response.Data.Status)
	assert.NotContains(t, recorder.Body.String(), "not-monitor")
}
