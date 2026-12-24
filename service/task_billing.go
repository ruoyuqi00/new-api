package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func ShouldRefundTaskSubmission(taskErr *dto.TaskError) bool {
	if taskErr == nil {
		return false
	}
	switch taskErr.SubmissionState() {
	case dto.TaskSubmissionAmbiguous, dto.TaskSubmissionAccepted:
		return false
	default:
		return true
	}
}

// FinalizeTaskSubmissionBilling selects exactly one terminal billing action for a task submission.
func FinalizeTaskSubmissionBilling(c *gin.Context, info *relaycommon.RelayInfo, taskErr *dto.TaskError, successfulQuota int) error {
	if info == nil || info.TaskRelayInfo == nil || !info.TaskRelayInfo.BeginBillingFinalization() {
		return nil
	}
	return finalizeTaskSubmissionBilling(c, info, taskErr, successfulQuota)
}

// FinalizePersistedTaskSubmissionBilling finalizes only the request that
// inserted the submission row. Async creation is fully pre-consumed before the
// upstream write, so durable completion is allowed only when no quota delta is
// required. The database claim is acquired before any terminal side effect;
// failures remain finalizing for operator review and are never replayed.
func FinalizePersistedTaskSubmissionBilling(c *gin.Context, info *relaycommon.RelayInfo, taskErr *dto.TaskError, successfulQuota int) error {
	if info == nil || info.TaskRelayInfo == nil || info.PublicTaskID == "" || !info.TaskRelayInfo.SubmissionIntentPersisted {
		return fmt.Errorf("missing public task submission identity")
	}
	var persisted model.Task
	if err := model.DB.Select("lifecycle", "private_data").
		Where("submission_key = ?", info.PublicTaskID).
		First(&persisted).Error; err != nil {
		return err
	}
	if persisted.Lifecycle == model.TaskLifecycleMoonV1 {
		return nil
	}
	if persisted.PrivateData.BillingContext != nil &&
		persisted.PrivateData.BillingContext.DeferUntilCompletion {
		return nil
	}
	billingState, err := model.GetTaskSubmissionBillingState(info.PublicTaskID)
	if err != nil {
		return err
	}
	if billingState != nil && *billingState == model.TaskSubmissionBillingFinalized {
		return nil
	}
	if billingState != nil && *billingState == model.TaskSubmissionBillingFinalizing {
		return nil
	}
	if billingState == nil || *billingState != model.TaskSubmissionBillingPending {
		return fmt.Errorf("task submission billing is not pending")
	}
	preConsumedQuota := info.FinalPreConsumedQuota
	if info.Billing != nil {
		preConsumedQuota = info.Billing.GetPreConsumedQuota()
	}
	if successfulQuota != preConsumedQuota {
		return fmt.Errorf("task submission quota %d does not match pre-consumed quota %d", successfulQuota, preConsumedQuota)
	}
	if !info.TaskRelayInfo.BeginBillingFinalization() {
		return nil
	}
	claimed, billingState, err := model.ClaimTaskSubmissionBillingFinalization(info.PublicTaskID)
	if err != nil {
		return err
	}
	if !claimed {
		if billingState != nil && (*billingState == model.TaskSubmissionBillingFinalizing || *billingState == model.TaskSubmissionBillingFinalized) {
			return nil
		}
		return fmt.Errorf("task submission billing is not claimable")
	}
	if err := finalizeTaskSubmissionBilling(c, info, taskErr, successfulQuota); err != nil {
		return err
	}
	finalized, err := model.MarkTaskSubmissionBillingFinalized(info.PublicTaskID)
	if err != nil {
		return err
	}
	if !finalized {
		return fmt.Errorf("task submission billing was not finalizing")
	}
	return nil
}

func finalizeTaskSubmissionBilling(c *gin.Context, info *relaycommon.RelayInfo, taskErr *dto.TaskError, successfulQuota int) error {
	if taskErr != nil && ShouldRefundTaskSubmission(taskErr) {
		if info.Billing != nil {
			info.Billing.Refund(c)
		}
		return nil
	}

	quota := successfulQuota
	if taskErr != nil {
		quota = FrozenTaskSubmissionQuota(info)
	}
	info.PriceData.Quota = quota
	if err := SettleBilling(c, info, quota); err != nil {
		return err
	}
	return LogTaskConsumption(c, info)
}

func FrozenTaskSubmissionQuota(info *relaycommon.RelayInfo) int {
	if info == nil {
		return 0
	}
	if info.PriceData.FreeModel {
		return 0
	}
	quota := 0
	if info.Billing != nil {
		if preConsumed := info.Billing.GetPreConsumedQuota(); preConsumed > quota {
			quota = preConsumed
		}
	}
	if info.FinalPreConsumedQuota > quota {
		quota = info.FinalPreConsumedQuota
	}
	if info.PriceData.Quota > quota {
		quota = info.PriceData.Quota
	}
	return quota
}

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 实际扣费已由 BillingSession（PreConsumeBilling + SettleBilling）完成。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo) error {
	tokenName := c.GetString("token_name")
	logContent := fmt.Sprintf("操作 %s", info.Action)
	// 支持任务仅按次计费
	if info.TaskPerCallBilling {
		logContent = fmt.Sprintf("%s，按次计费", logContent)
	} else {
		if len(info.PriceData.OtherRatios) > 0 {
			var contents []string
			for key, ra := range info.PriceData.OtherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
			if len(contents) > 0 {
				logContent = fmt.Sprintf("%s, 计算参数：%s", logContent, strings.Join(contents, ", "))
			}
		}
	}
	other := make(map[string]interface{})
	other["is_task"] = true
	other["request_path"] = c.Request.URL.Path
	other["model_price"] = info.PriceData.ModelPrice
	if info.PriceData.ModelRatio > 0 {
		other["model_ratio"] = info.PriceData.ModelRatio
	}
	other["group_ratio"] = info.PriceData.GroupRatioInfo.GroupRatio
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other["user_group_ratio"] = info.PriceData.GroupRatioInfo.GroupSpecialRatio
	}
	if info.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = info.UpstreamModelName
	}
	attachQuotaClampAdminInfo(other, info.TaskQuotaClamp)
	submissionKey := ""
	if info.TaskRelayInfo != nil && info.TaskRelayInfo.SubmissionIntentPersisted {
		submissionKey = info.PublicTaskID
	}
	if err := model.RecordConsumeLogWithError(c, info.UserId, model.RecordConsumeLogParams{
		SubmissionKey: submissionKey,
		ChannelId:     info.ChannelId,
		ModelName:     info.OriginModelName,
		TokenName:     tokenName,
		Quota:         info.PriceData.Quota,
		Content:       logContent,
		TokenId:       info.TokenId,
		Group:         info.UsingGroup,
		Other:         other,
	}); err != nil {
		return err
	}
	if submissionKey == "" {
		model.UpdateUserUsedQuotaAndRequestCount(info.UserId, info.PriceData.Quota)
		model.UpdateChannelUsedQuota(info.ChannelId, info.PriceData.Quota)
		return nil
	}
	if err := model.MarkTaskSubmissionLogRecorded(info.PublicTaskID); err != nil {
		return err
	}
	return model.RecordTaskSubmissionUsage(info.PublicTaskID, info.UserId, info.ChannelId, info.PriceData.Quota)
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// resolveTokenKey 通过 TokenId 运行时获取令牌 Key（用于 Redis 缓存操作）。
// 如果令牌已被删除或查询失败，返回空字符串。
func resolveTokenKey(ctx context.Context, tokenId int, taskID string) string {
	token, err := model.GetTokenById(tokenId)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("获取令牌 key 失败 (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
		return ""
	}
	return token.Key
}

// taskIsSubscription 判断任务是否通过订阅计费。
func taskIsSubscription(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceSubscription && task.PrivateData.SubscriptionId > 0
}

// taskAdjustFunding 调整任务的资金来源（钱包或订阅），delta > 0 表示扣费，delta < 0 表示退还。
func taskAdjustFunding(task *model.Task, delta int) error {
	if taskIsSubscription(task) {
		return model.PostConsumeUserSubscriptionDelta(task.PrivateData.SubscriptionId, int64(delta))
	}
	if delta > 0 {
		return model.DecreaseUserQuota(task.UserId, delta, false)
	}
	return model.IncreaseUserQuota(task.UserId, -delta, false)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 需要通过 resolveTokenKey 运行时获取 key（不从 PrivateData 中读取）。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int) {
	if task.PrivateData.TokenId <= 0 || delta == 0 {
		return
	}
	tokenKey := resolveTokenKey(ctx, task.PrivateData.TokenId, task.TaskID)
	if tokenKey == "" {
		return
	}
	var err error
	if delta > 0 {
		err = model.DecreaseTokenQuota(task.PrivateData.TokenId, tokenKey, delta)
	} else {
		err = model.IncreaseTokenQuota(task.PrivateData.TokenId, tokenKey, -delta)
	}
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("调整令牌额度失败 (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) map[string]interface{} {
	other := make(map[string]interface{})
	if bc := task.PrivateData.BillingContext; bc != nil {
		other["model_price"] = bc.ModelPrice
		if bc.ModelRatio > 0 {
			other["model_ratio"] = bc.ModelRatio
		}
		other["group_ratio"] = bc.GroupRatio
		if len(bc.OtherRatios) > 0 {
			for k, v := range bc.OtherRatios {
				other[k] = v
			}
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = props.UpstreamModelName
	}
	return other
}

func ensureTaskAdminInfo(other map[string]interface{}) map[string]interface{} {
	if other == nil {
		return nil
	}
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo == nil {
		adminInfo = make(map[string]interface{})
		other["admin_info"] = adminInfo
	}
	return adminInfo
}

func attachQuotaClampAdminInfo(other map[string]interface{}, clamp *common.QuotaClamp) {
	if clamp == nil {
		return
	}
	adminInfo := ensureTaskAdminInfo(other)
	if adminInfo == nil {
		return
	}
	adminInfo["quota_saturation"] = clamp.AuditMap()
}

func attachTaskNodeAdminInfo(other map[string]interface{}, task *model.Task) {
	if task == nil {
		return
	}
	nodeName := strings.TrimSpace(task.PrivateData.NodeName)
	if nodeName == "" {
		nodeName = strings.TrimSpace(common.NodeName)
	}
	if nodeName == "" {
		return
	}
	adminInfo := ensureTaskAdminInfo(other)
	if adminInfo == nil {
		return
	}
	adminInfo["node_name"] = nodeName
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，将预扣的 quota 退还给用户（支持钱包和订阅），并退还令牌额度。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	if task == nil {
		return false
	}
	if task.Lifecycle == model.TaskLifecycleMoonV1 {
		task.FailReason = reason
		return settleMoonTaskBilling(ctx, task, 0, false) == nil
	}
	if task.SubmissionKey != nil {
		logger.LogWarn(ctx, fmt.Sprintf("skip refund for upstream-charged task %s", task.TaskID))
		return false
	}
	quota := task.Quota
	if quota == 0 {
		return true
	}

	// 1. 退还资金来源（钱包或订阅）
	if err := taskAdjustFunding(task, -quota); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("退还资金来源失败 task %s: %s", task.TaskID, err.Error()))
		return false
	}

	// 2. 退还令牌额度
	taskAdjustTokenQuota(ctx, task, -quota)

	task.Quota = 0
	if task.ID != 0 {
		if err := task.UpdateQuota(); err != nil {
			logger.LogError(ctx, fmt.Sprintf("任务退款后回写 quota 失败 task %s: %s", task.TaskID, err.Error()))
		}
	}

	// 3. 记录日志
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["reason"] = reason
	attachTaskNodeAdminInfo(other, task)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		Content:   "",
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     quota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
		NodeName:  task.PrivateData.NodeName,
	})
	return true
}

// RecalculateTaskQuota 通用的异步差额结算。
// actualQuota 是任务完成后的实际应扣额度，与预扣额度 (task.Quota) 做差额结算。
// reason 用于日志记录（例如 "token重算" 或 "adaptor调整"）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason string, quotaClamps ...*common.QuotaClamp) {
	if task != nil && task.Lifecycle == model.TaskLifecycleMoonV1 {
		if err := settleMoonTaskBilling(ctx, task, actualQuota, true); err != nil {
			logger.LogError(ctx, fmt.Sprintf("Moon settlement pending for %s: %v", task.TaskID, err))
		}
		return
	}
	if task == nil || actualQuota <= 0 {
		return
	}
	preConsumedQuota := task.Quota
	if task.SubmissionKey != nil && actualQuota < preConsumedQuota {
		logger.LogWarn(ctx, fmt.Sprintf("skip post-submit quota reduction for upstream-charged task %s", task.TaskID))
		return
	}
	quotaDelta := actualQuota - preConsumedQuota

	if quotaDelta == 0 {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 预扣费准确（%s，%s）",
			task.TaskID, logger.LogQuota(actualQuota), reason))
		return
	}

	logger.LogInfo(ctx, fmt.Sprintf("任务 %s 差额结算：delta=%s（实际：%s，预扣：%s，%s）",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason,
	))

	// 调整资金来源
	if err := taskAdjustFunding(task, quotaDelta); err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算资金调整失败 task %s: %s", task.TaskID, err.Error()))
		return
	}

	// 调整令牌额度
	taskAdjustTokenQuota(ctx, task, quotaDelta)

	task.Quota = actualQuota
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算回写 quota 失败 task %s: %s", task.TaskID, err.Error()))
	}

	var logType int
	var logQuota int
	if quotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = quotaDelta
		model.UpdateUserUsedQuotaAndRequestCount(task.UserId, quotaDelta)
		model.UpdateChannelUsedQuota(task.ChannelId, quotaDelta)
	} else {
		logType = model.LogTypeRefund
		logQuota = -quotaDelta
	}
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["pre_consumed_quota"] = preConsumedQuota
	other["actual_quota"] = actualQuota
	attachQuotaClampAdminInfo(other, firstQuotaClamp(quotaClamps...))
	attachTaskNodeAdminInfo(other, task)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   logType,
		Content:   reason,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     logQuota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
		NodeName:  task.PrivateData.NodeName,
	})
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) {
	actualQuota, clamp, ok := calculateTaskQuotaByTokens(task, totalTokens)
	if !ok {
		return
	}

	reason := fmt.Sprintf("token重算：tokens=%d", totalTokens)
	RecalculateTaskQuota(ctx, task, actualQuota, reason, clamp.WithOp("task_token_recalculation"))
}

func calculateTaskQuotaByTokens(task *model.Task, totalTokens int) (int, *common.QuotaClamp, bool) {
	if task == nil || totalTokens <= 0 {
		return 0, nil, false
	}
	modelName := taskModelName(task)
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	if !hasRatioSetting || modelRatio <= 0 {
		return 0, nil, false
	}
	group := task.Group
	if group == "" {
		user, err := model.GetUserById(task.UserId, false)
		if err == nil {
			group = user.Group
		}
	}
	if group == "" {
		return 0, nil, false
	}
	groupRatio := ratio_setting.GetGroupRatio(group)
	userGroupRatio, hasUserGroupRatio := ratio_setting.GetGroupGroupRatio(group, group)
	finalGroupRatio := groupRatio
	if hasUserGroupRatio {
		finalGroupRatio = userGroupRatio
	}
	otherMultiplier := 1.0
	if bc := task.PrivateData.BillingContext; bc != nil {
		for _, r := range bc.OtherRatios {
			if r != 1.0 && r > 0 {
				otherMultiplier *= r
			}
		}
	}
	actualQuota, clamp := taskTokenRecalculatedQuotaChecked(totalTokens, modelRatio, finalGroupRatio, otherMultiplier)
	return actualQuota, clamp, true
}

func FinalizeDeferredTaskBilling(ctx context.Context, task *model.Task, actualQuota int, success bool, completionTokens int, quotaClamp ...*common.QuotaClamp) error {
	if task == nil || task.PrivateData.BillingContext == nil ||
		!task.PrivateData.BillingContext.DeferUntilCompletion {
		return nil
	}
	if actualQuota < 0 {
		return fmt.Errorf("negative deferred task quota: %d", actualQuota)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reservedQuota := task.Quota

	settled, err := model.SettleDeferredTaskQuota(task, actualQuota, success)
	if err != nil {
		return err
	}
	if settled.SubmissionLogRecordedAt != nil {
		return nil
	}

	other := taskBillingOther(settled)
	other["task_id"] = settled.TaskID
	other["is_task"] = true
	if completionTokens > 0 {
		other["completion_tokens"] = completionTokens
	}
	attachQuotaClampAdminInfo(other, firstQuotaClamp(quotaClamp...))
	attachTaskNodeAdminInfo(other, settled)

	if success {
		c, _ := gin.CreateTestContext(nil)
		c.Request, _ = http.NewRequestWithContext(ctx, http.MethodGet, "/v1/videos/"+settled.TaskID, nil)
		if err := model.RecordConsumeLogWithError(c, settled.UserId, model.RecordConsumeLogParams{
			SubmissionKey:    stringValue(settled.SubmissionKey),
			ChannelId:        settled.ChannelId,
			CompletionTokens: completionTokens,
			ModelName:        taskModelName(settled),
			Quota:            settled.Quota,
			Content:          "异步任务完成",
			TokenId:          settled.PrivateData.TokenId,
			Group:            settled.Group,
			Other:            other,
		}); err != nil {
			return err
		}
	} else {
		if err := model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
			SubmissionKey: stringValue(settled.SubmissionKey),
			UserId:        settled.UserId,
			LogType:       model.LogTypeRefund,
			Content:       settled.FailReason,
			ChannelId:     settled.ChannelId,
			ModelName:     taskModelName(settled),
			Quota:         reservedQuota,
			TokenId:       settled.PrivateData.TokenId,
			Group:         settled.Group,
			Other:         other,
			NodeName:      settled.PrivateData.NodeName,
		}); err != nil {
			return err
		}
	}
	return model.MarkDeferredTaskBillingFinalized(settled.ID)
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func taskTokenRecalculatedQuota(totalTokens int, modelRatio, groupRatio, otherMultiplier float64) int {
	quota, _ := taskTokenRecalculatedQuotaChecked(totalTokens, modelRatio, groupRatio, otherMultiplier)
	return quota
}

func taskTokenRecalculatedQuotaChecked(totalTokens int, modelRatio, groupRatio, otherMultiplier float64) (int, *common.QuotaClamp) {
	return common.QuotaFromFloatChecked(float64(totalTokens) * modelRatio * groupRatio * otherMultiplier)
}

func firstQuotaClamp(clamps ...*common.QuotaClamp) *common.QuotaClamp {
	for _, clamp := range clamps {
		if clamp != nil {
			return clamp
		}
	}
	return nil
}
