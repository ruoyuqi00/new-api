package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMoonSubmissionDefersFinalUsageAccounting(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 700)
	seedChannel(t, 101)
	billing := &recordingTaskBillingSettler{preConsumed: 300}
	info := newPersistedTaskBillingTestInfo("task_moon_deferred", billing)
	info.ChannelBaseUrl = "https://moon.sixai.cc/v1"
	info.ChannelId = 101
	info.PriceData.Quota = 300
	_, err := PersistTaskSubmissionIntent(info, constant.TaskPlatform("sora"))
	require.NoError(t, err)
	require.NoError(t, CompleteTaskSubmission(info, constant.TaskPlatform("sora"), model.TaskStatusSubmitted, 300, "tvid_accepted", nil))
	c, _ := gin.CreateTestContext(nil)
	c.Request = httptest.NewRequest("POST", "/v1/videos", nil)
	require.NoError(t, FinalizePersistedTaskSubmissionBilling(c, info, nil, 300))
	assert.Empty(t, billing.settled)
	assert.Zero(t, countLogs(t))
	var user model.User
	require.NoError(t, model.DB.First(&user, 101).Error)
	assert.Zero(t, user.UsedQuota)
	assert.Zero(t, user.RequestCount)
}

func TestMoonFailureRefundIsAtomicAndOnce(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 700)
	seedToken(t, 101, 101, "sk-moon-refund", 700)
	seedChannel(t, 101)
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", 101).Update("used_quota", 300).Error)
	task := makeTask(101, 101, 300, 101, BillingSourceWallet, 0)
	task.TaskID = "task_moon_failure"
	task.SubmissionKey = &task.TaskID
	task.Lifecycle = model.TaskLifecycleMoonV1
	now := int64(1)
	task.MoonReservedAt = &now
	task.MoonReservedQuota = 300
	task.Status = model.TaskStatusFailure
	require.NoError(t, model.DB.Create(task).Error)
	assert.True(t, RefundTaskQuota(context.Background(), task, "failed"))
	assert.True(t, RefundTaskQuota(context.Background(), task, "failed"))
	assert.Equal(t, 1000, getUserQuota(t, 101))
	assert.Equal(t, 1000, getTokenRemainQuota(t, 101))
	assert.Zero(t, getTokenUsedQuota(t, 101))
	assert.Zero(t, getTaskQuota(t, task.ID))
	assert.Equal(t, int64(1), countLogs(t))
	assert.Equal(t, 300, getLastLog(t).Quota)
}

func seedReservedMoonTask(t *testing.T, subscription bool) *model.Task {
	t.Helper()
	seedUser(t, 101, 700)
	seedToken(t, 101, 101, "sk-moon-reserved", 700)
	seedChannel(t, 101)
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", 101).Update("used_quota", 300).Error)
	source := BillingSourceWallet
	if subscription {
		source = BillingSourceSubscription
		seedSubscription(t, 101, 101, 1000, 300)
	}
	task := makeTask(101, 101, 300, 101, source, 101)
	task.TaskID = "task_moon_reserved"
	task.SubmissionKey = &task.TaskID
	task.Lifecycle = model.TaskLifecycleMoonV1
	now := time.Now().Unix()
	task.MoonReservedAt = &now
	task.MoonReservedQuota = 300
	task.SubmitTime = now
	task.Platform = "sora"
	task.PrivateData.UpstreamTaskID = "tvid_existing"
	state := model.TaskSubmissionBillingPending
	task.SubmissionBillingState = &state
	stage := model.TaskSubmissionStageCompleted
	task.SubmissionStage = &stage
	require.NoError(t, model.DB.Create(task).Error)
	return task
}

func TestMoonActualSettlementAdjustsFundsAndCountsOnlyActualUsage(t *testing.T) {
	for _, subscription := range []bool{false, true} {
		t.Run(map[bool]string{false: "wallet", true: "subscription"}[subscription], func(t *testing.T) {
			truncate(t)
			task := seedReservedMoonTask(t, subscription)
			task.Status = model.TaskStatusSuccess
			RecalculateTaskQuota(context.Background(), task, 200, "actual usage")
			assert.Equal(t, 200, getTaskQuota(t, task.ID))
			assert.Equal(t, 800, getTokenRemainQuota(t, 101))
			assert.Equal(t, 200, getTokenUsedQuota(t, 101))
			if subscription {
				assert.Equal(t, int64(200), getSubscriptionUsed(t, 101))
				assert.Equal(t, 700, getUserQuota(t, 101))
			} else {
				assert.Equal(t, 800, getUserQuota(t, 101))
			}
			var user model.User
			require.NoError(t, model.DB.First(&user, 101).Error)
			assert.Equal(t, 200, user.UsedQuota)
			assert.Equal(t, 1, user.RequestCount)
			var channel model.Channel
			require.NoError(t, model.DB.First(&channel, 101).Error)
			assert.Equal(t, int64(200), channel.UsedQuota)
			assert.Equal(t, int64(1), countLogs(t))
		})
	}
}

func TestMoonSettlementRollsBackAllBalancesAndCanRetry(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.Status = model.TaskStatusSuccess
	require.NoError(t, model.DB.Where("id = ?", 101).Delete(&model.Channel{}).Error)
	RecalculateTaskQuota(context.Background(), task, 400, "actual usage")
	assert.Equal(t, 700, getUserQuota(t, 101))
	assert.Equal(t, 700, getTokenRemainQuota(t, 101))
	assert.Equal(t, 300, getTaskQuota(t, task.ID))
	seedChannel(t, 101)
	RecalculateTaskQuota(context.Background(), task, 400, "actual usage")
	assert.Equal(t, 600, getUserQuota(t, 101))
	assert.Equal(t, 600, getTokenRemainQuota(t, 101))
	assert.Equal(t, 400, getTaskQuota(t, task.ID))
}

func TestMoonConcurrentSettlementChargesOnce(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.Status = model.TaskStatusSuccess
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		copyTask := *task
		go func() { defer wg.Done(); RecalculateTaskQuota(context.Background(), &copyTask, 400, "actual") }()
	}
	wg.Wait()
	assert.Equal(t, 600, getUserQuota(t, 101))
	assert.Equal(t, 600, getTokenRemainQuota(t, 101))
	var user model.User
	require.NoError(t, model.DB.First(&user, 101).Error)
	assert.Equal(t, 1, user.RequestCount)
	assert.Equal(t, int64(1), countLogs(t))
}

func TestMoonLogFailureRetriesWithoutRepeatingAccounting(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.Status = model.TaskStatusSuccess
	broken, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	original := model.LOG_DB
	t.Cleanup(func() { model.LOG_DB = original })
	model.LOG_DB = broken
	RecalculateTaskQuota(context.Background(), task, 200, "actual")
	assert.Equal(t, 800, getUserQuota(t, 101))
	model.LOG_DB = original
	RecalculateTaskQuota(context.Background(), task, 200, "retry")
	assert.Equal(t, 800, getUserQuota(t, 101))
	assert.Equal(t, int64(1), countLogs(t))
}

func TestMoonReservationRejectsBatchingWithQueuedLegacyDebit(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 1000)
	seedToken(t, 301, 101, "sk-moon-reserve", 1000)
	seedChannel(t, 201)
	info := newPersistedTaskBillingTestInfo("task_moon_reserve", nil)
	info.Billing = nil
	info.ChannelBaseUrl = "https://moon.sixai.cc"
	info.PriceData.Quota = 500
	info.UserSetting.BillingPreference = "wallet_only"
	_, err := PersistTaskSubmissionIntent(info, "sora")
	require.NoError(t, err)
	original := common.BatchUpdateEnabled
	common.BatchUpdateEnabled = true
	t.Cleanup(func() { model.FlushPendingUsageUpdates(); common.BatchUpdateEnabled = original })
	require.NoError(t, model.DecreaseUserQuota(101, 800, false))
	assert.Equal(t, 1000, getUserQuota(t, 101), "legacy debit is queued")
	c, _ := gin.CreateTestContext(nil)
	apiErr := ReserveMoonTaskBilling(c, info, 500)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	assert.Equal(t, 1000, getUserQuota(t, 101))
	assert.Equal(t, 1000, getTokenRemainQuota(t, 301))
	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ?", info.PublicTaskID).First(&task).Error)
	assert.Nil(t, task.MoonReservedAt)
	model.FlushPendingUsageUpdates()
	assert.Equal(t, 200, getUserQuota(t, 101))
}

type moonPollingFixture struct {
	body          string
	result        relaycommon.TaskInfo
	actual        int
	authoritative bool
	fetched       []string
}

func (a *moonPollingFixture) Init(*relaycommon.RelayInfo) {}
func (a *moonPollingFixture) FetchTask(_ string, _ string, body map[string]any, _ string) (*http.Response, error) {
	a.fetched = append(a.fetched, body["task_id"].(string))
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(a.body))}, nil
}
func (a *moonPollingFixture) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) {
	result := a.result
	return &result, nil
}
func (a *moonPollingFixture) AdjustBillingOnComplete(*model.Task, *relaycommon.TaskInfo) int {
	return a.actual
}
func (a *moonPollingFixture) MoonActualQuota(*model.Task, *relaycommon.TaskInfo) (int, bool) {
	return a.actual, a.authoritative
}

func TestMoonPollingSettlesActualUsageBeforeTerminalTransition(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 101).Error)
	fixture := &moonPollingFixture{body: `{"status":"completed","usage":{"total_tokens":20}}`, result: relaycommon.TaskInfo{Status: model.TaskStatusSuccess, Url: "https://moon.sixai.cc/result", TotalTokens: 20}, actual: 200, authoritative: true}
	require.NoError(t, updateVideoSingleTask(context.Background(), fixture, &ch, "tvid_existing", map[string]*model.Task{"tvid_existing": task}))
	assert.Equal(t, 800, getUserQuota(t, 101))
	assert.Equal(t, 200, getTaskQuota(t, task.ID))
	var saved model.Task
	require.NoError(t, model.DB.First(&saved, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusSuccess, saved.Status)
	assert.NotNil(t, saved.MoonSettledAt)
	assert.Equal(t, 20, getLastLog(t).CompletionTokens)
}

func TestMoonUnknownNeverUsesPublicTaskIDAndClosesOnlyAfter24Hours(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.Status = model.TaskStatusUnknown
	task.PrivateData.UpstreamTaskID = ""
	require.NoError(t, task.Update())
	assert.Empty(t, task.GetUpstreamTaskID())
	fixture := &moonPollingFixture{}
	previousFactory := GetTaskAdaptorFunc
	previousUpdate := constant.UpdateTask
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return fixture }
	constant.UpdateTask = false
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory; constant.UpdateTask = previousUpdate })
	RunTaskPollingOnce(context.Background(), nil)
	assert.Empty(t, fixture.fetched)
	assert.Equal(t, 700, getUserQuota(t, 101))
	require.NoError(t, model.DB.Model(task).Updates(map[string]any{"submit_time": time.Now().Add(-25 * time.Hour).Unix(), "updated_at": 0, "moon_next_poll_at": 0}).Error)
	RunTaskPollingOnce(context.Background(), nil)
	assert.Empty(t, fixture.fetched)
	assert.Equal(t, 1000, getUserQuota(t, 101))
}

func TestMoonPollingRunsWithGlobalPollingDisabledAndLeavesLegacyUntouched(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	legacy := makeTask(101, 101, 300, 0, BillingSourceWallet, 0)
	legacy.TaskID = "task_legacy_untouched"
	legacy.Platform = "sora"
	legacy.PrivateData.UpstreamTaskID = "legacy_upstream"
	legacy.SubmitTime = time.Now().Add(-48 * time.Hour).Unix()
	require.NoError(t, model.DB.Create(legacy).Error)
	fixture := &moonPollingFixture{body: `{"status":"completed"}`, result: relaycommon.TaskInfo{Status: model.TaskStatusSuccess}, actual: 200, authoritative: true}
	previousFactory := GetTaskAdaptorFunc
	previousUpdate := constant.UpdateTask
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return fixture }
	constant.UpdateTask = false
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory; constant.UpdateTask = previousUpdate })
	RunTaskPollingOnce(context.Background(), nil)
	assert.Equal(t, []string{"tvid_existing"}, fixture.fetched)
	assert.Equal(t, 200, getTaskQuota(t, task.ID))
	var saved model.Task
	require.NoError(t, model.DB.First(&saved, legacy.ID).Error)
	assert.Equal(t, legacy.Status, saved.Status)
	assert.Equal(t, 300, saved.Quota)
}

func TestMoonAvailableResultWithPendingUsageSurvives24HourClosure(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.SubmitTime = time.Now().Add(-25 * time.Hour).Unix()
	require.NoError(t, task.Update())
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 101).Error)
	fixture := &moonPollingFixture{body: `{"status":"usage_pending","url":"https://moon.sixai.cc/result"}`, result: relaycommon.TaskInfo{Status: model.TaskStatusInProgress, Url: "https://moon.sixai.cc/result"}}
	fixture.body = `{"status":"usage_pending","url":"https://private.invalid/result","billing":{"actual_amount":9},"provider_task_id":"sensitive-provider-id"}`
	require.NoError(t, updateVideoSingleTask(context.Background(), fixture, &ch, "tvid_existing", map[string]*model.Task{"tvid_existing": task}))
	assert.Equal(t, 700, getUserQuota(t, 101))
	var saved model.Task
	require.NoError(t, model.DB.First(&saved, task.ID).Error)
	assert.Nil(t, saved.MoonSettledAt)
	assert.EqualValues(t, model.TaskStatusInProgress, saved.Status)
	assert.NotContains(t, string(saved.Data), "private.invalid")
	assert.NotContains(t, string(saved.Data), "sensitive-provider-id")
	assert.NotContains(t, string(saved.Data), "actual_amount")
}

func TestMoonFundingPendingRetainsResultAndPreventsNegativeBalance(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 101).Error)
	fixture := &moonPollingFixture{body: `{"status":"completed","usage":{"total_tokens":1200}}`, result: relaycommon.TaskInfo{Status: model.TaskStatusSuccess, Url: "https://moon.sixai.cc/result"}, actual: 1200, authoritative: true}
	require.NoError(t, updateVideoSingleTask(context.Background(), fixture, &ch, "tvid_existing", map[string]*model.Task{"tvid_existing": task}))
	assert.Equal(t, 700, getUserQuota(t, 101))
	assert.Equal(t, 700, getTokenRemainQuota(t, 101))
	var saved model.Task
	require.NoError(t, model.DB.First(&saved, task.ID).Error)
	assert.Nil(t, saved.MoonSettledAt)
	assert.Empty(t, saved.PrivateData.ResultURL, "unsettled results must stay private")
	assert.Equal(t, "settlement_balance_required", saved.FailReason)
	assert.True(t, saved.PrivateData.MoonResultAvailable)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 101).Update("quota", 2000).Error)
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", 101).Update("remain_quota", 2000).Error)
	require.NoError(t, updateVideoSingleTask(context.Background(), fixture, &ch, "tvid_existing", map[string]*model.Task{"tvid_existing": &saved}))
	assert.Equal(t, 1100, getUserQuota(t, 101))
	assert.EqualValues(t, model.TaskStatusSuccess, saved.Status)
	assert.Empty(t, saved.FailReason)
}

func TestMoonRejectedIntentRefundRemainsDurableAndCannotBeSent(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	stage := model.TaskSubmissionStagePreWrite
	task.SubmissionStage = &stage
	require.NoError(t, task.Update())
	info := newPersistedTaskBillingTestInfo(task.TaskID, nil)
	info.ChannelBaseUrl = "https://moon.sixai.cc"
	info.SubmissionIntentPersisted = true
	require.NoError(t, DeleteTaskSubmissionIntent(info))
	assert.Equal(t, 1000, getUserQuota(t, 101))
	assert.Error(t, MarkTaskSubmissionWritePossible(info))
	var saved model.Task
	require.NoError(t, model.DB.First(&saved, task.ID).Error)
	assert.NotNil(t, saved.MoonSettledAt)
}

func TestMoonPublicVideoUsesLocalDownloadOnlyAfterSettlement(t *testing.T) {
	task := &model.Task{Lifecycle: model.TaskLifecycleMoonV1, TaskID: "task_public", Status: model.TaskStatusInProgress, FailReason: "settlement_balance_required", PrivateData: model.TaskPrivateData{ResultURL: "https://private.invalid/result"}}
	assert.Empty(t, task.ToOpenAIVideo().Metadata)
	task.Status = model.TaskStatusSuccess
	video := task.ToOpenAIVideo()
	assert.NotContains(t, video.Metadata["url"], "private.invalid")
	assert.Contains(t, video.Metadata["url"], "/v1/videos/task_public/content")
}

func TestMoonPollingBackoffPreventsUnknownTasksStarvingReadyTasks(t *testing.T) {
	truncate(t)
	first := seedReservedMoonTask(t, false)
	first.PrivateData.UpstreamTaskID = ""
	first.Status = model.TaskStatusUnknown
	require.NoError(t, first.Update())
	for i := 1; i < 100; i++ {
		unknown := *first
		unknown.ID = 0
		unknown.TaskID = fmt.Sprintf("task_unknown_%d", i)
		unknown.SubmissionKey = &unknown.TaskID
		require.NoError(t, model.DB.Create(&unknown).Error)
	}
	ready := *first
	ready.ID = 0
	ready.TaskID = "task_ready_after_unknown"
	ready.SubmissionKey = &ready.TaskID
	ready.PrivateData.UpstreamTaskID = "tvid_ready"
	ready.Status = model.TaskStatusSubmitted
	require.NoError(t, model.DB.Create(&ready).Error)
	fixture := &moonPollingFixture{body: `{"status":"in_progress"}`, result: relaycommon.TaskInfo{Status: model.TaskStatusInProgress}}
	previousFactory := GetTaskAdaptorFunc
	previousUpdate := constant.UpdateTask
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return fixture }
	constant.UpdateTask = false
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory; constant.UpdateTask = previousUpdate })
	RunTaskPollingOnce(context.Background(), nil)
	RunTaskPollingOnce(context.Background(), nil)
	assert.Equal(t, []string{"tvid_ready"}, fixture.fetched)
}

func TestMoonUsagePendingWithoutURLIsNotRefundedAfter24Hours(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.SubmitTime = time.Now().Add(-25 * time.Hour).Unix()
	require.NoError(t, task.Update())
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 101).Error)
	fixture := &moonPollingFixture{body: `{"status":"usage_pending"}`, result: relaycommon.TaskInfo{Status: model.TaskStatusInProgress}}
	require.NoError(t, updateVideoSingleTask(context.Background(), fixture, &ch, "tvid_existing", map[string]*model.Task{"tvid_existing": task}))
	assert.Equal(t, 700, getUserQuota(t, 101))
	var saved model.Task
	require.NoError(t, model.DB.First(&saved, task.ID).Error)
	assert.Nil(t, saved.MoonSettledAt)
	assert.True(t, saved.PrivateData.MoonResultAvailable)
}

func TestMoonFundingPendingBlocksNewSeedanceReservations(t *testing.T) {
	truncate(t)
	pending := seedReservedMoonTask(t, false)
	pending.FailReason = "settlement_balance_required"
	require.NoError(t, pending.Update())
	info := newPersistedTaskBillingTestInfo("task_new_seedance", nil)
	info.Billing = nil
	info.ChannelBaseUrl = "https://moon.sixai.cc"
	info.OriginModelName = "seedance2.5-30-10-10-PT"
	info.TokenId = 101
	info.ChannelId = 101
	info.PriceData.Quota = 100
	info.UserSetting.BillingPreference = "wallet_only"
	_, err := PersistTaskSubmissionIntent(info, "sora")
	require.NoError(t, err)
	c, _ := gin.CreateTestContext(nil)
	apiErr := ReserveMoonTaskBilling(c, info, 100)
	require.NotNil(t, apiErr)
	assert.Contains(t, apiErr.Error(), "settlement_balance_required")
	assert.Equal(t, 700, getUserQuota(t, 101))
}

func TestMoonSubscriptionReservationCommitsOriginalFundingSource(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 1000)
	seedToken(t, 301, 101, "sk-moon-sub-reserve", 1000)
	seedChannel(t, 201)
	require.NoError(t, model.DB.Create(&model.SubscriptionPlan{Id: 101, Title: "Moon plan", QuotaResetPeriod: "never"}).Error)
	seedSubscription(t, 101, 101, 1000, 0)
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("id = ?", 101).Update("plan_id", 101).Error)
	info := newPersistedTaskBillingTestInfo("task_moon_subscription", nil)
	info.Billing = nil
	info.ChannelBaseUrl = "https://moon.sixai.cc"
	info.PriceData.Quota = 300
	info.UserSetting.BillingPreference = "subscription_only"
	_, err := PersistTaskSubmissionIntent(info, "sora")
	require.NoError(t, err)
	c, _ := gin.CreateTestContext(nil)
	require.Nil(t, ReserveMoonTaskBilling(c, info, 300))
	require.Nil(t, ReserveMoonTaskBilling(c, info, 300))
	assert.Equal(t, BillingSourceSubscription, info.BillingSource)
	assert.Equal(t, 101, info.SubscriptionId)
	assert.Equal(t, 1000, getUserQuota(t, 101))
	assert.Equal(t, int64(300), getSubscriptionUsed(t, 101))
	assert.Equal(t, 700, getTokenRemainQuota(t, 301))
}

func TestMoonSubscriptionRefundDoesNotConsumeNewPeriodUsage(t *testing.T) {
	for _, actual := range []int{0, 200} {
		t.Run(fmt.Sprintf("actual_%d", actual), func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 1000)
			seedToken(t, 301, 101, "sk-moon-sub-period", 1000)
			seedChannel(t, 201)
			require.NoError(t, model.DB.Create(&model.SubscriptionPlan{Id: 101, Title: "Moon plan", QuotaResetPeriod: "never"}).Error)
			seedSubscription(t, 101, 101, 1000, 0)
			require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("id = ?", 101).Updates(map[string]any{"plan_id": 101, "last_reset_time": 100}).Error)
			info := newPersistedTaskBillingTestInfo("task_moon_sub_period", nil)
			info.Billing = nil
			info.ChannelBaseUrl = "https://moon.sixai.cc"
			info.PriceData.Quota = 300
			info.UserSetting.BillingPreference = "subscription_only"
			_, err := PersistTaskSubmissionIntent(info, "sora")
			require.NoError(t, err)
			c, _ := gin.CreateTestContext(nil)
			require.Nil(t, ReserveMoonTaskBilling(c, info, 300))
			_, err = PersistTaskSubmissionIntent(info, "sora")
			require.NoError(t, err)
			require.NoError(t, CompleteTaskSubmission(info, "sora", model.TaskStatusSubmitted, 300, "tvid_period", nil))
			require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("id = ?", 101).Updates(map[string]any{"amount_used": 200, "last_reset_time": 200}).Error)
			var task model.Task
			require.NoError(t, model.DB.Where("submission_key = ?", info.PublicTaskID).First(&task).Error)
			require.NoError(t, settleMoonTaskBilling(context.Background(), &task, actual, actual > 0))
			assert.Equal(t, int64(200), getSubscriptionUsed(t, 101), "refund belongs to expired reservation period")
			assert.Equal(t, 1000-actual, getTokenRemainQuota(t, 301))
		})
	}
}

func TestMoonPendingUsageWithArrayDataRetainsReservation(t *testing.T) {
	truncate(t)
	task := seedReservedMoonTask(t, false)
	task.SubmitTime = time.Now().Add(-25 * time.Hour).Unix()
	require.NoError(t, task.Update())
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 101).Error)
	fixture := &moonPollingFixture{body: `{"status":"usage_pending","data":[]}`, result: relaycommon.TaskInfo{Status: model.TaskStatusInProgress}}
	require.NoError(t, updateVideoSingleTask(context.Background(), fixture, &ch, "tvid_existing", map[string]*model.Task{"tvid_existing": task}))
	assert.Equal(t, 700, getUserQuota(t, 101))
}
