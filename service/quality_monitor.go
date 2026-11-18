package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

var ErrQualityMonitorBusy = errors.New("a quality monitor run is already active")

var qualityMonitorGPTModel = regexp.MustCompile(`^gpt-(?:[5-9]|[1-9][0-9]+)(?:\.[0-9]+)?(?:-[a-z0-9]+)*$`)

const qualityMonitorMaxTimeoutSeconds = 600

var qualityMonitorNumber = regexp.MustCompile(`^[+-]?[0-9]+(?:\.[0-9]+)?$`)
var qualityMonitorFinalNumber = regexp.MustCompile(`(?im)^\s*final_answer\s*[:：]\s*([+-]?[0-9]+(?:\.[0-9]+)?)\s*$`)
var qualityMonitorFinalLabel = regexp.MustCompile(`(?im)^\s*final_answer\s*[:：]`)
var qualityMonitorConclusionNumber = regexp.MustCompile(`(?i)(?:最终答案|最終答案|final answer|the answer|答案|最少(?:需要)?(?:取出)?|minimum(?: number)?(?: required)?)\s*(?:是|为|為|需要|取出|is|equals)?\s*[:：=]?\s*[*_$\\()\[\]{} ]*([+-]?[0-9]+(?:\.[0-9]+)?)`)
var qualityMonitorBoxedNumber = regexp.MustCompile(`\\boxed\s*\{\s*([+-]?[0-9]+(?:\.[0-9]+)?)(?:\s*\\text\{[^{}]*\})?\s*\}`)
var qualityMonitorBoxedConclusionPrefix = regexp.MustCompile(`(?i)^(?:(?:因此|所以)\s*)?(?:最终答案|最終答案|答案|最少|最终|最終|final answer|the answer|minimum)\s*(?:是|为|為|is)?\s*[:：=]?\s*$`)
var qualityMonitorNumberEnding = regexp.MustCompile("^[*_`$\\\\()\\[\\]{} \\t]*(?:个|個|颗|顆|只|次|件|人|枚|元|秒|items?|candies|pieces?)?[*_`$\\\\()\\[\\]{} \\t]*(?:$|[。.!！？?;；]|\\n)")

type QualityMonitorGroupOption struct {
	Name   string   `json:"name"`
	Models []string `json:"models"`
}
type QualityMonitorOptions struct {
	Models []string                    `json:"models"`
	Groups []QualityMonitorGroupOption `json:"groups"`
}

func QualityMonitorModels() []string {
	return []string{"gpt-6-astra", "gpt-6.1-sol", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}
}

// Probes use native Responses or Claude Messages adapters. Unsupported
// group/model combinations are persisted as skipped results.
func QualityMonitorChannelSupported(channelType int, modelName string) bool {
	apiType, _ := common.ChannelType2APIType(channelType)
	if modelName == "claude-opus-5-5" || modelName == "claude-sonnet-5-5" || modelName == "claude-haiku-5-5" {
		return apiType == constant.APITypeAnthropic
	}
	if !qualityMonitorGPTModel.MatchString(modelName) {
		return false
	}
	for _, part := range []string{"image", "audio", "realtime", "transcribe", "tts", "embedding", "compact"} {
		if strings.Contains(modelName, part) {
			return false
		}
	}
	// Codex drops max_output_tokens and cannot honor the frozen output budget.
	return apiType == constant.APITypeOpenAI
}

func GetQualityMonitorOptions(allowedGroups map[string]string) (QualityMonitorOptions, error) {
	result := QualityMonitorOptions{Models: QualityMonitorModels(), Groups: make([]QualityMonitorGroupOption, 0)}
	var abilities []model.AbilityWithChannel
	err := model.DB.Table("abilities").Select("abilities.*, channels.type as channel_type").Joins("join channels on channels.id = abilities.channel_id").Where("abilities.enabled = ? AND channels.status = ?", true, common.ChannelStatusEnabled).Scan(&abilities).Error
	if err != nil {
		return result, err
	}
	groups := map[string]map[string]bool{}
	models := map[string]bool{}
	for _, name := range result.Models {
		models[name] = true
	}
	for _, a := range abilities {
		if a.Group == "auto" {
			continue
		}
		if allowedGroups != nil {
			if _, ok := allowedGroups[a.Group]; !ok {
				continue
			}
		}
		if groups[a.Group] == nil {
			groups[a.Group] = map[string]bool{}
		}
		if QualityMonitorChannelSupported(a.ChannelType, a.Model) {
			groups[a.Group][a.Model] = true
			models[a.Model] = true
		}
	}
	additionalModels := make([]string, 0, len(models))
	for name := range models {
		known := false
		for _, existing := range result.Models {
			if existing == name {
				known = true
				break
			}
		}
		if !known {
			additionalModels = append(additionalModels, name)
		}
	}
	sort.Strings(additionalModels)
	result.Models = append(result.Models, additionalModels...)
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		models := make([]string, 0, len(result.Models))
		for _, m := range result.Models {
			if groups[name][m] {
				models = append(models, m)
			}
		}
		result.Groups = append(result.Groups, QualityMonitorGroupOption{Name: name, Models: models})
	}
	return result, nil
}

func ValidateQualityMonitorPlan(p *model.QualityMonitorPlan, existingGroups ...[]string) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 100 {
		return errors.New("plan name must be 1–100 characters")
	}
	if len(p.Groups) < 1 || len(p.Groups) > 20 {
		return errors.New("select 1–20 groups")
	}
	if len(p.Models) < 1 || len(p.Models) > 20 {
		return errors.New("select 1–20 models")
	}
	if len(p.Questions) < 1 || len(p.Questions) > 5 {
		return errors.New("provide 1–5 questions")
	}
	if len(p.Groups)*len(p.Models)*len(p.Questions) > 100 {
		return errors.New("a run may contain at most 100 probes")
	}
	if p.IntervalMinutes < 1 || p.IntervalMinutes > 10080 {
		return errors.New("interval must be 1–10080 minutes")
	}
	if p.MaxOutputTokens < 128 || p.MaxOutputTokens > 64800 {
		return errors.New("output budget must be 128–64800 tokens")
	}
	if p.TimeoutSeconds < 10 || p.TimeoutSeconds > qualityMonitorMaxTimeoutSeconds {
		return errors.New("timeout must be 10–600 seconds")
	}
	switch p.ReasoningEffort {
	case "low", "medium", "high", "max":
	default:
		return errors.New("invalid reasoning effort")
	}
	seen := map[string]bool{}
	options, err := GetQualityMonitorOptions(nil)
	if err != nil {
		return err
	}
	allowedModels := map[string]bool{}
	for _, m := range options.Models {
		allowedModels[m] = true
	}
	for _, m := range p.Models {
		if !allowedModels[m] || seen[m] {
			return errors.New("invalid or duplicate model")
		}
		seen[m] = true
	}
	active := map[string]bool{}
	for _, g := range options.Groups {
		active[g.Name] = true
	}
	if len(existingGroups) > 0 {
		for _, g := range existingGroups[0] {
			active[g] = true
		}
	}
	seen = map[string]bool{}
	for _, g := range p.Groups {
		if !active[g] || seen[g] {
			return errors.New("invalid or duplicate active group")
		}
		seen[g] = true
	}
	seen = map[string]bool{}
	for _, q := range p.Questions {
		if strings.TrimSpace(q.ID) == "" || len(q.ID) > 64 || seen[q.ID] {
			return errors.New("question ids must be unique and 1–64 bytes")
		}
		seen[q.ID] = true
		if strings.TrimSpace(q.Prompt) == "" || len(q.Prompt) > 8<<10 {
			return errors.New("question prompt must be 1–8192 bytes")
		}
		if len(q.ExpectedAnswer) > 8<<10 {
			return errors.New("reference answer exceeds 8192 bytes")
		}
		switch q.MatchType {
		case "manual":
		case "exact", "contains":
			if strings.TrimSpace(q.ExpectedAnswer) == "" {
				return errors.New("automatic grading requires a reference answer")
			}
		case "numeric":
			if !qualityMonitorNumber.MatchString(strings.TrimSpace(q.ExpectedAnswer)) {
				return errors.New("numeric matching requires a single numeric reference answer")
			}
		default:
			return errors.New("invalid answer match type")
		}
	}
	return nil
}

func EvaluateQualityMonitorAnswer(kind, answer, expected string) string {
	answer = strings.ToLower(strings.TrimSpace(answer))
	expected = strings.ToLower(strings.TrimSpace(expected))
	if kind == "manual" {
		return "ungraded"
	}
	if kind == "numeric" {
		return evaluateQualityMonitorNumericAnswer(answer, expected)
	}
	if answer == "" || expected == "" {
		return "failed"
	}
	if kind == "exact" && answer == expected || kind == "contains" && strings.Contains(answer, expected) {
		return "passed"
	}
	return "failed"
}

// Numeric grading compares an explicit conclusion, never a substring from the
// reasoning. Ambiguous answers remain available for manual review.
func evaluateQualityMonitorNumericAnswer(answer, expected string) string {
	if !qualityMonitorNumber.MatchString(expected) || answer == "" {
		return "ungraded"
	}
	reference, err := decimal.NewFromString(expected)
	if err != nil {
		return "ungraded"
	}
	// Examples and quotations are not the model's conclusion.
	lines := strings.Split(answer, "\n")
	inCode := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCode = !inCode
			lines[i] = ""
		} else if inCode || strings.HasPrefix(trimmed, ">") {
			lines[i] = ""
		}
	}
	answer = strings.TrimSpace(strings.Join(lines, "\n"))
	candidates := qualityMonitorFinalNumber.FindAllStringSubmatch(answer, -1)
	if len(candidates) != len(qualityMonitorFinalLabel.FindAllStringIndex(answer, -1)) {
		return "ungraded"
	}
	firstParagraph := strings.SplitN(answer, "\n\n", 2)[0]
	conclusions, valid := qualityMonitorNumericConclusions(firstParagraph)
	if !valid {
		return "ungraded"
	}
	candidates = append(candidates, conclusions...)
	// Validate every final label, including indeterminate labels in the opening.
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#* "))
		if strings.HasPrefix(line, "最终答案") || strings.HasPrefix(line, "最終答案") || strings.HasPrefix(line, "final answer") {
			conclusions, valid := qualityMonitorNumericConclusions(line)
			boxed, boxedValid := qualityMonitorNumericBoxedConclusions(line)
			if !valid || !boxedValid || len(conclusions)+len(boxed) == 0 {
				return "ungraded"
			}
			candidates = append(candidates, conclusions...)
			candidates = append(candidates, boxed...)
		}
	}
	boxed, valid := qualityMonitorNumericBoxedConclusions(answer)
	if !valid {
		return "ungraded"
	}
	candidates = append(candidates, boxed...)
	if len(candidates) == 0 {
		plain := strings.Trim(answer, " *_`\n\r\t")
		if qualityMonitorNumber.MatchString(plain) {
			candidates = [][]string{{plain, plain}}
		}
	}
	if len(candidates) == 0 {
		return "ungraded"
	}
	conclusion, err := decimal.NewFromString(candidates[0][1])
	if err != nil {
		return "ungraded"
	}
	for _, candidate := range candidates[1:] {
		number, err := decimal.NewFromString(candidate[1])
		if err != nil || !number.Equal(conclusion) {
			return "ungraded"
		}
	}
	if conclusion.Equal(reference) {
		return "passed"
	}
	return "failed"
}

func qualityMonitorNumericConclusions(text string) ([][]string, bool) {
	var conclusions [][]string
	for _, match := range qualityMonitorConclusionNumber.FindAllStringSubmatchIndex(text, -1) {
		lineStart := strings.LastIndex(text[:match[0]], "\n") + 1
		prefix := strings.Trim(strings.TrimSpace(text[lineStart:match[0]]), "*_#")
		if prefix != "" && prefix != "因此" && prefix != "所以" {
			continue
		}
		tail := text[match[1]:]
		// Reject fractions, ranges and calculations instead of extracting their
		// first operand as a complete answer.
		if !qualityMonitorNumberEnding.MatchString(tail) {
			return nil, false
		}
		conclusions = append(conclusions, []string{text[match[0]:match[1]], text[match[2]:match[3]]})
	}
	return conclusions, true
}

func qualityMonitorNumericBoxedConclusions(text string) ([][]string, bool) {
	var conclusions [][]string
	for _, match := range qualityMonitorBoxedNumber.FindAllStringSubmatchIndex(text, -1) {
		lineStart := strings.LastIndex(text[:match[0]], "\n") + 1
		prefix := strings.Trim(text[lineStart:match[0]], " *_#$\\[\t")
		standalone := strings.Trim(text[:match[0]], " *_`$\\[\r\n\t") == "" && strings.Trim(text[match[1]:], " *_`$\\]。.!\r\n\t") == ""
		if !standalone && !qualityMonitorBoxedConclusionPrefix.MatchString(prefix) {
			continue
		}
		if !qualityMonitorNumberEnding.MatchString(text[match[1]:]) {
			return nil, false
		}
		conclusions = append(conclusions, []string{text[match[0]:match[1]], text[match[2]:match[3]]})
	}
	return conclusions, true
}

type qualityMonitorTaskPayload struct {
	Plan *model.QualityMonitorPlan `json:"plan,omitempty"`
}
type QualityMonitorProbeResult struct {
	Answer              string
	AnswerTruncated     bool
	ActualResponseModel string
	EstimatedQuota      int
	Usage               model.QualityMonitorUsage
}

// The callback receives a frozen plan with the selected group and model as its
// sole Groups/Models entries; the other configuration fields retain the snapshot.
type QualityMonitorProbe func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error)

func StartQualityMonitorRun(planID int) (*model.SystemTask, error) {
	plan, err := model.GetQualityMonitorPlan(planID)
	if err != nil {
		return nil, err
	}
	if len(plan.Groups) == 0 || len(plan.Models) == 0 {
		return nil, errors.New("select at least one monitor group and model")
	}
	if active, err := model.GetActiveSystemTask(model.SystemTaskTypeQualityMonitor); err != nil {
		return nil, err
	} else if active != nil {
		return nil, ErrQualityMonitorBusy
	}
	task, err := model.CreateSystemTask(model.SystemTaskTypeQualityMonitor, qualityMonitorTaskPayload{Plan: plan}, map[string]any{"plan_id": plan.ID})
	if err != nil {
		if active, lookupErr := model.GetActiveSystemTask(model.SystemTaskTypeQualityMonitor); lookupErr == nil && active != nil {
			return nil, ErrQualityMonitorBusy
		}
		return nil, err
	}
	notifySystemTaskRunner()
	return task, nil
}

func HasDueQualityMonitorPlans(now int64) bool {
	var count int64
	return model.DB.Model(&model.QualityMonitorPlan{}).Where("enabled = ? AND next_run_at <= ?", true, now).Count(&count).Error == nil && count > 0
}

func RunQualityMonitorTask(ctx context.Context, task *model.SystemTask, runnerID string, probe QualityMonitorProbe) (runErr error) {
	payload := qualityMonitorTaskPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		return err
	}
	var plan model.QualityMonitorPlan
	if payload.Plan != nil {
		plan = *payload.Plan
		current, err := model.GetQualityMonitorPlan(plan.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		groups := make([]string, 0, len(plan.Groups))
		for _, selected := range plan.Groups {
			for _, configured := range current.Groups {
				if selected == configured {
					groups = append(groups, selected)
					break
				}
			}
		}
		plan.Groups = groups
		if len(plan.Groups) == 0 {
			return nil
		}
	} else {
		err := model.DB.Where("enabled = ? AND next_run_at <= ?", true, common.GetTimestamp()).Order("next_run_at asc, id asc").First(&plan).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_, err = model.CleanupQualityMonitorResults()
			return err
		}
		if err != nil {
			return err
		}
	}
	now := common.GetTimestamp()
	calls := len(plan.Groups) * len(plan.Models) * len(plan.Questions)
	if calls < 1 || calls > 100 || plan.TimeoutSeconds < 10 || plan.TimeoutSeconds > qualityMonitorMaxTimeoutSeconds || plan.IntervalMinutes < 1 || plan.IntervalMinutes > 10080 {
		return errors.New("invalid stored quality monitor plan")
	}
	// Reserve the entire possible run before the first paid request. A crashed
	// worker is never resumed; the next run waits beyond this run's full budget.
	reservedNext := now + int64(calls*plan.TimeoutSeconds+plan.IntervalMinutes*60)
	if err := model.DB.Model(&model.QualityMonitorPlan{}).Where("id = ?", plan.ID).Updates(map[string]any{"last_run_at": now, "next_run_at": reservedNext}).Error; err != nil {
		return err
	}
	defer func() {
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]any{"plan_id": plan.ID, "completed": true}); err != nil {
			if runErr == nil {
				runErr = err
			}
			return
		}
		var current model.QualityMonitorPlan
		err := model.DB.First(&current, plan.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return
		}
		if err != nil {
			if runErr == nil {
				runErr = err
			}
			return
		}
		next := int64(0)
		if current.Enabled {
			next = common.GetTimestamp() + int64(current.IntervalMinutes*60)
		}
		err = model.DB.Model(&model.QualityMonitorPlan{}).Where("id = ? AND last_run_at = ?", plan.ID, now).Updates(map[string]any{"next_run_at": next}).Error
		if runErr == nil {
			runErr = err
		}
	}()
	for _, group := range plan.Groups {
		for _, modelName := range plan.Models {
			for _, question := range plan.Questions {
				if err := ctx.Err(); err != nil {
					return err
				}
				// Fence every submission against the durable lease as well as heartbeat
				// cancellation. An old worker cannot submit the next probe after takeover.
				if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]any{"plan_id": plan.ID, "group": group, "model": modelName, "question_id": question.ID}); err != nil {
					return err
				}
				result := model.QualityMonitorResult{PlanID: plan.ID, PlanName: plan.Name, Group: group, Model: modelName, QuestionID: question.ID, Prompt: question.Prompt, ExpectedAnswer: question.ExpectedAnswer, ReasoningEffort: plan.ReasoningEffort, CreatedAt: common.GetTimestamp(), Status: "skipped"}
				channel, lease, err := selectQualityMonitorProbeChannel(ctx, &result)
				if err != nil {
					return err
				}
				if channel == nil {
					if result.Error == "" {
						result.Error = "No compatible active channel for this group and model"
					}
				} else {
					result.ChannelID = channel.Id
					selected := plan
					selected.Groups = []string{group}
					selected.Models = []string{modelName}
					probeCtx, cancel := context.WithTimeout(ctx, time.Duration(plan.TimeoutSeconds)*time.Second)
					started := time.Now()
					response, probeErr := probe(probeCtx, channel, selected, question)
					result.DurationMS = time.Since(started).Milliseconds()
					if probeErr != nil {
						result.Status = "error"
						result.Error = "Upstream probe failed"
						var apiError *types.NewAPIError
						if errors.As(probeErr, &apiError) {
							switch apiError.GetErrorCode() {
							case types.ErrorCodeModelPriceError:
								result.Error = "Model pricing is not configured or invalid"
							case types.ErrorCodeDoRequestFailed:
								result.Error = "Unable to contact upstream"
							case types.ErrorCodeConvertRequestFailed:
								result.Error = "Provider request conversion failed"
							case types.ErrorCodeChannelModelMappedError:
								result.Error = "Channel model mapping is invalid"
							case types.ErrorCodeChannelParamOverrideInvalid:
								result.Error = "Channel request overrides are invalid"
							case types.ErrorCodeGetChannelFailed, types.ErrorCodeChannelNoAvailableKey:
								result.Error = "No available channel credential or provider account"
							case types.ErrorCodeBadResponseBody:
								result.Error = "Upstream returned an invalid or incomplete response"
							case types.ErrorCodeReadResponseBodyFailed:
								result.Error = "Unable to read upstream response"
							case types.ErrorCodeBadResponseStatusCode:
								if apiError.StatusCode >= 100 && apiError.StatusCode <= 599 {
									result.Error = fmt.Sprintf("Upstream HTTP %d", apiError.StatusCode)
								}
							}
						}
						if errors.Is(probeErr, context.DeadlineExceeded) || errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
							result.Error = "Probe timed out"
						}
					} else {
						result.Answer = response.Answer
						result.AnswerTruncated = response.AnswerTruncated
						if len(result.Answer) > model.QualityMonitorMaxAnswerBytes {
							end := model.QualityMonitorMaxAnswerBytes
							for end > 0 && !utf8.ValidString(result.Answer[:end]) {
								end--
							}
							result.Answer = result.Answer[:end]
							result.AnswerTruncated = true
						}
						result.ActualResponseModel = response.ActualResponseModel
						result.EstimatedQuota = response.EstimatedQuota
						result.QualityMonitorUsage = response.Usage
						result.Status = EvaluateQualityMonitorAnswer(question.MatchType, result.Answer, question.ExpectedAnswer)
						if result.AnswerTruncated && question.MatchType != "manual" {
							result.Status = "failed"
							if question.MatchType == "numeric" {
								result.Status = "ungraded"
							}
						}
					}
					cancel()
					lease.Release()
				}
				if err := model.CreateQualityMonitorResult(&result); err != nil {
					return err
				}
			}
		}
	}
	_, err := model.CleanupQualityMonitorResults()
	return err
}

// Monitoring uses the same matching and candidate checks as ordinary requests,
// with a private rule copy that never reserves a real customer's allowance.
func selectQualityMonitorProbeChannel(ctx context.Context, result *model.QualityMonitorResult) (*model.Channel, *model.ChannelPoolLease, error) {
	result.PromptRoutingMatched = common.GetPointer(false)
	result.PromptRoutingApplied = common.GetPointer(false)
	result.PromptRoutingReason = common.GetPointer("disabled")
	requestPath := "/v1/responses"
	if strings.HasPrefix(result.Model, "claude-") {
		requestPath = "/v1/messages"
	}
	if operation_setting.IsPromptRoutingEnabled() {
		rules, err := operation_setting.ParsePromptRoutingRules(operation_setting.GetPromptRoutingRulesJSON())
		if err != nil {
			return nil, nil, err
		}
		body, err := common.Marshal(map[string]any{"input": result.Prompt, "messages": []map[string]string{{"role": "user", "content": result.Prompt}}})
		if err != nil {
			return nil, nil, err
		}
		result.PromptRoutingReason = common.GetPointer("no_match")
		match := MatchPromptRoutingRules(rules, requestPath, body, result.Model, []string{result.Group})
		if match != nil {
			result.PromptRoutingMatched = common.GetPointer(true)
			result.PromptRoutingRuleID = common.GetPointer(match.Rule.ID)
			result.PromptRoutingRuleName = common.GetPointer(match.Rule.Name)
			result.PromptRoutingRulePattern = common.GetPointer(match.Rule.Pattern)
			result.PromptRoutingRuleMatchType = common.GetPointer(match.Rule.MatchType)
			result.PromptRoutingTargetChannelID = common.GetPointer(match.Rule.ChannelIDs[0])
			result.PromptRoutingLimitBypassed = common.GetPointer(match.Rule.LimitEnabled)
			result.PromptRoutingReason = common.GetPointer("targets_unavailable")
			match.Rule.LimitEnabled = false
			c := &gin.Context{Request: (&http.Request{Method: http.MethodPost, URL: &url.URL{Path: requestPath}}).WithContext(ctx)}
			SetPromptRoutingMatch(c, match)
			param := &RetryParam{Ctx: c, ModelName: result.Model, TokenGroup: result.Group, RequestPath: requestPath}
			for range match.Rule.ChannelIDs {
				channel, _ := NextPromptRoutingChannel(param)
				if channel == nil {
					break
				}
				param.SkipChannelID(channel.Id)
				if !QualityMonitorChannelSupported(channel.Type, result.Model) {
					continue
				}
				lease, acquired, err := model.AcquireChannelPoolLease(channel)
				if err != nil {
					return nil, nil, err
				}
				if !acquired {
					continue
				}
				result.PromptRoutingApplied = common.GetPointer(true)
				result.PromptRoutingReason = common.GetPointer("applied")
				result.PromptRoutingTargetChannelID = common.GetPointer(channel.Id)
				return channel, lease, nil
			}
		}
	}
	channel, err := SelectQualityMonitorChannel(result.Group, result.Model)
	if err != nil || channel == nil {
		return channel, nil, err
	}
	lease, acquired, err := model.AcquireChannelPoolLease(channel)
	if err != nil {
		return nil, nil, err
	}
	if !acquired {
		result.Error = "Channel capacity is currently unavailable"
		return nil, nil, nil
	}
	return channel, lease, nil
}

func SelectQualityMonitorChannel(group, modelName string) (*model.Channel, error) {
	var abilities []struct {
		ChannelID     int
		ChannelType   int
		ChannelStatus int
	}
	err := model.DB.Model(&model.Ability{}).Select("abilities.channel_id, channels.type as channel_type, channels.status as channel_status").Joins("left join channels on channels.id = abilities.channel_id").Where(map[string]any{"abilities.group": group, "abilities.model": modelName, "abilities.enabled": true}).Scan(&abilities).Error
	if err != nil {
		return nil, err
	}
	skip := map[int]struct{}{}
	for _, a := range abilities {
		if a.ChannelStatus != common.ChannelStatusEnabled || !QualityMonitorChannelSupported(a.ChannelType, modelName) {
			skip[a.ChannelID] = struct{}{}
		}
	}
	requestPath := "/v1/responses"
	if strings.HasPrefix(modelName, "claude-") {
		requestPath = "/v1/messages"
	}
	channel, err := model.GetChannelWithOptions(group, modelName, 0, requestPath, model.ChannelSelectionOptions{SkipChannelIDs: skip})
	if err != nil {
		return nil, fmt.Errorf("quality monitor channel selection failed: %w", err)
	}
	if channel != nil && (channel.Status != common.ChannelStatusEnabled || !QualityMonitorChannelSupported(channel.Type, modelName)) {
		return nil, nil
	}
	return channel, nil
}
