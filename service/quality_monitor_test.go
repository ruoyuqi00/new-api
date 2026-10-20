package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func qualityMonitorFixture(t *testing.T) model.QualityMonitorPlan {
	t.Helper()
	db := setupYucoreMediaCatalogTest(t)
	require.NoError(t, db.AutoMigrate(&model.QualityMonitorPlan{}, &model.QualityMonitorResult{}, &model.SystemTask{}, &model.SystemTaskLock{}))
	channel := model.Channel{Type: constant.ChannelTypeOpenAI, Name: "alpha", Key: "secret", Status: common.ChannelStatusEnabled, Models: "gpt-6-astra", Group: "alpha"}
	require.NoError(t, db.Create(&channel).Error)
	priority := int64(10)
	require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: "gpt-6-astra", ChannelId: channel.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
	return model.QualityMonitorPlan{Name: "Quality", Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, IntervalMinutes: 1, ReasoningEffort: "high", MaxOutputTokens: 512, TimeoutSeconds: 30, Questions: []model.QualityMonitorQuestion{{ID: "q1", Prompt: "What is six times seven?", ExpectedAnswer: "42", MatchType: "exact"}}}
}

func TestQualityMonitorMaximumQuestionSetManualEnqueueRoundTrip(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Questions = nil
	for i := 0; i < 5; i++ {
		plan.Questions = append(plan.Questions, model.QualityMonitorQuestion{ID: fmt.Sprintf("q%d", i), Prompt: strings.Repeat("p", 8192), ExpectedAnswer: strings.Repeat("e", 8192), MatchType: "exact"})
	}
	require.NoError(t, ValidateQualityMonitorPlan(&plan))
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	persisted, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, persisted)
	assert.Greater(t, len(persisted.Payload), 65535)
	var payload qualityMonitorTaskPayload
	require.NoError(t, persisted.DecodePayload(&payload))
	require.NotNil(t, payload.Plan)
	assert.Equal(t, plan.Questions, payload.Plan.Questions)
	assert.Equal(t, plan.Groups, payload.Plan.Groups)
	assert.Equal(t, plan.Models, payload.Plan.Models)
	assert.Equal(t, "high", payload.Plan.ReasoningEffort)
}

func TestQualityMonitorAllowsLongRunningProbesWithinSixMinutes(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.TimeoutSeconds = 600
	require.NoError(t, ValidateQualityMonitorPlan(&plan))
	plan.TimeoutSeconds = 601
	require.Error(t, ValidateQualityMonitorPlan(&plan))
}

func TestQualityMonitorAcceptsOutputBudgetsThrough64800Tokens(t *testing.T) {
	plan := qualityMonitorFixture(t)
	for _, budget := range []int{128, 8193, 32768, 64800} {
		plan.MaxOutputTokens = budget
		require.NoError(t, ValidateQualityMonitorPlan(&plan), "budget %d", budget)
	}
	for _, budget := range []int{127, 64801} {
		plan.MaxOutputTokens = budget
		require.Error(t, ValidateQualityMonitorPlan(&plan), "budget %d", budget)
	}
}

func TestQualityMonitorPersistsCompleteSVGAbove64KiB(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Questions = []model.QualityMonitorQuestion{{ID: "drawing", Prompt: "Draw a pelican cycling as SVG", MatchType: "manual"}}
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "svg-runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	answer := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><desc>` + strings.Repeat("鹈鹕骑车", 16384) + `</desc><circle cx="50" cy="50" r="20"/></svg>`
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "svg-runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{Answer: answer}, nil
	}))
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, answer, items[0].Answer)
	assert.False(t, items[0].AnswerTruncated)
	assert.Equal(t, "ungraded", items[0].Status)
}

func TestQualityMonitorPrunesAfterEachAnswerBeforeNextProbe(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Questions = append(plan.Questions, model.QualityMonitorQuestion{ID: "q2", Prompt: "Next question", MatchType: "manual"})
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	for i := 0; i < 20; i++ {
		require.NoError(t, model.DB.Create(&model.QualityMonitorResult{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra", QuestionID: "q1", Answer: "old", CreatedAt: common.GetTimestamp()}).Error)
	}
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "retention-runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "retention-runner", func(_ context.Context, _ *model.Channel, _ model.QualityMonitorPlan, question model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		if question.ID == "q2" {
			var count int64
			require.NoError(t, model.DB.Model(&model.QualityMonitorResult{}).Where("plan_id = ? AND question_id = ?", plan.ID, "q1").Count(&count).Error)
			assert.EqualValues(t, 20, count, "cleanup must not wait for the full plan to finish")
		}
		return QualityMonitorProbeResult{Answer: "42"}, nil
	}))
}

func TestQualityMonitorTruncatedAnswerCannotAutoPass(t *testing.T) {
	plan := qualityMonitorFixture(t)
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{Answer: "42" + strings.Repeat(" ", 2097150) + "WRONG"}, nil
	}))
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.True(t, items[0].AnswerTruncated)
	assert.Equal(t, "failed", items[0].Status)
}

func TestQualityMonitorManualRunOnlyExecutesSelectedPlan(t *testing.T) {
	selected := qualityMonitorFixture(t)
	require.NoError(t, model.SaveQualityMonitorPlan(&selected, true))
	other := selected
	other.Name = "Other due plan"
	other.Questions = []model.QualityMonitorQuestion{{ID: "other", Prompt: "Do not run", MatchType: "manual"}}
	require.NoError(t, model.SaveQualityMonitorPlan(&other, true))
	other.Enabled = true
	require.NoError(t, model.SaveQualityMonitorPlan(&other, false))
	before, err := model.GetQualityMonitorPlan(other.ID)
	require.NoError(t, err)
	task, err := StartQualityMonitorRun(selected.ID)
	require.NoError(t, err)
	var state struct {
		PlanID int `json:"plan_id"`
	}
	require.NoError(t, common.UnmarshalJsonStr(task.State, &state))
	assert.Equal(t, selected.ID, state.PlanID, "pending runs must identify their selected plan")
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	calls := 0
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "runner", func(_ context.Context, _ *model.Channel, plan model.QualityMonitorPlan, question model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		calls++
		assert.Equal(t, selected.ID, plan.ID)
		assert.Equal(t, selected.Questions[0].Prompt, question.Prompt)
		return QualityMonitorProbeResult{Answer: "42"}, nil
	}))
	assert.Equal(t, 1, calls)
	after, err := model.GetQualityMonitorPlan(other.ID)
	require.NoError(t, err)
	assert.Equal(t, before.LastRunAt, after.LastRunAt)
	assert.Equal(t, before.NextRunAt, after.NextRunAt)
	items, total, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, PlanID: selected.ID})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, selected.ID, items[0].PlanID)
}

func TestQualityMonitorCodexAndDisabledChannelsAreSkipped(t *testing.T) {
	qualityMonitorFixture(t)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("name = ?", "alpha").Update("type", constant.ChannelTypeCodex).Error)
	channel, err := SelectQualityMonitorChannel("alpha", "gpt-6-astra")
	require.NoError(t, err)
	assert.Nil(t, channel)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("name = ?", "alpha").Update("type", constant.ChannelTypeOpenAI).Update("status", common.ChannelStatusManuallyDisabled).Error)
	channel, err = SelectQualityMonitorChannel("alpha", "gpt-6-astra")
	require.NoError(t, err)
	assert.Nil(t, channel)
}

func TestQualityMonitorDisabledPriorityDoesNotHideActiveFallback(t *testing.T) {
	qualityMonitorFixture(t)
	priority := int64(100)
	disabled := model.Channel{Name: "disabled", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusManuallyDisabled, Key: "unused", Models: "gpt-6-astra", Group: "alpha"}
	require.NoError(t, model.DB.Create(&disabled).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "alpha", Model: "gpt-6-astra", ChannelId: disabled.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
	channel, err := SelectQualityMonitorChannel("alpha", "gpt-6-astra")
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, "alpha", channel.Name)
}

func TestQualityMonitorClaudeTargetsUseNativeChannels(t *testing.T) {
	plan := qualityMonitorFixture(t)
	models := []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}
	nativePriority, incompatiblePriority := int64(10), int64(100)
	for _, name := range models {
		native := model.Channel{Name: name, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "unused", Models: name, Group: "alpha", Priority: &nativePriority}
		require.NoError(t, model.DB.Create(&native).Error)
		require.NoError(t, model.DB.Create(&model.Ability{Group: "alpha", Model: name, ChannelId: native.Id, Enabled: true, Priority: &nativePriority, Weight: 100}).Error)
		incompatible := model.Channel{Name: "responses-only", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "unused", Models: name, Group: "alpha", Priority: &incompatiblePriority}
		require.NoError(t, model.DB.Create(&incompatible).Error)
		require.NoError(t, model.DB.Create(&model.Ability{Group: "alpha", Model: name, ChannelId: incompatible.Id, Enabled: true, Priority: &incompatiblePriority, Weight: 100}).Error)
		selected, err := SelectQualityMonitorChannel("alpha", name)
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, native.Id, selected.Id)
	}
	options, err := GetQualityMonitorOptions(map[string]string{"alpha": "Alpha"})
	require.NoError(t, err)
	require.Len(t, options.Groups, 1)
	assert.ElementsMatch(t, append([]string{"gpt-6-astra", "gpt-6.1-sol"}, models...), options.Models)
	assert.ElementsMatch(t, append([]string{"gpt-6-astra"}, models...), options.Groups[0].Models)
	plan.Models = []string{"gpt-6-astra", "gpt-6.1-sol", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}
	require.NoError(t, ValidateQualityMonitorPlan(&plan))
	plan.Models = []string{"claude-opus-4-7"}
	require.Error(t, ValidateQualityMonitorPlan(&plan))
}

func TestQualityMonitorSnapshotAndLostLeaseCannotSubmitNextQuestion(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Questions = append(plan.Questions, model.QualityMonitorQuestion{ID: "q2", Prompt: "second", MatchType: "manual"})
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	plan.Enabled = true
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, false))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	plan.Questions[0].Prompt = "edited after enqueue"
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, false))
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	calls := 0
	err = RunQualityMonitorTask(context.Background(), claimed, "runner", func(ctx context.Context, ch *model.Channel, snapshot model.QualityMonitorPlan, q model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		calls++
		assert.Equal(t, "What is six times seven?", q.Prompt)
		require.NoError(t, model.DB.Model(&model.SystemTaskLock{}).Where("task_id = ?", task.TaskID).Update("locked_until", common.GetTimestamp()-1).Error)
		require.NoError(t, model.ExpireStaleSystemTaskLocks(common.GetTimestamp()))
		return QualityMonitorProbeResult{Answer: "42"}, nil
	})
	require.ErrorIs(t, err, model.ErrSystemTaskLockLost)
	assert.Equal(t, 1, calls)
	stored, err := model.GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	// The failed worker must preserve the conservative full-budget reservation.
	assert.GreaterOrEqual(t, stored.NextRunAt, stored.LastRunAt+120)
	persisted, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	assert.Equal(t, model.SystemTaskStatusFailed, persisted.Status)
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "What is six times seven?", items[0].Prompt)
}

func TestQualityMonitorDiagnosticPreservesStageWithoutSensitiveMessage(t *testing.T) {
	plan := qualityMonitorFixture(t)
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{}, types.NewError(errors.New("Bearer secret-private-key"), types.ErrorCodeModelPriceError)
	}))
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "Model pricing is not configured or invalid", items[0].Error)
}

func TestQualityMonitorRejectsUnsafeConfigurations(t *testing.T) {
	plan := qualityMonitorFixture(t)
	require.NoError(t, ValidateQualityMonitorPlan(&plan))
	cases := []struct {
		name   string
		change func(*model.QualityMonitorPlan)
	}{
		{"unsupported model", func(p *model.QualityMonitorPlan) { p.Models = []string{"gpt-4o"} }},
		{"zero interval", func(p *model.QualityMonitorPlan) { p.IntervalMinutes = 0 }},
		{"excessive interval", func(p *model.QualityMonitorPlan) { p.IntervalMinutes = 10081 }},
		{"duplicate ids", func(p *model.QualityMonitorPlan) { p.Questions = append(p.Questions, p.Questions[0]) }},
		{"too many calls", func(p *model.QualityMonitorPlan) {
			p.Groups = make([]string, 20)
			p.Models = []string{"gpt-6-astra", "gpt-6.1-sol"}
			p.Questions = make([]model.QualityMonitorQuestion, 5)
		}},
		{"unknown group", func(p *model.QualityMonitorPlan) { p.Groups = []string{"missing"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { p := plan; tc.change(&p); require.Error(t, ValidateQualityMonitorPlan(&p)) })
	}
}

func TestQualityMonitorAnswerDecisions(t *testing.T) {
	cases := []struct{ kind, answer, expected, want string }{
		{"exact", "  FORTY TWO ", "forty two", "passed"}, {"exact", "42", "43", "failed"},
		{"contains", "The answer is Forty Two.", "forty two", "passed"}, {"contains", "", "", "failed"},
		{"manual", "42", "", "ungraded"}, {"exact", "  ", "", "failed"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, EvaluateQualityMonitorAnswer(tc.kind, tc.answer, tc.expected))
	}
}

func TestQualityMonitorNumericConclusionMatching(t *testing.T) {
	cases := []struct{ name, answer, expected, want string }{
		{"explanation after correct opening", "最少取出 **21 个**。\n\n取9个圆形和12个五角星形，9+12=21。如果不利用形状，则需要29个。", "21", "passed"},
		{"wrong conclusion mentions reference in reasoning", "最少需要 **29 个**。\n21个不能保证，因此答案是29个。", "21", "failed"},
		{"substring is not a number match", "答案是121。", "21", "failed"},
		{"boxed conclusion", "计算过程：9+12=21。\n因此最少为\\[\\boxed{21\\text{ 个}}\\]。", "21", "passed"},
		{"late labelled boxed conclusion", "计算过程：9+12=21。\n\n最终答案：\\boxed{21}。", "21", "passed"},
		{"late boxed expression requires review", "final_answer: 21\n\n最终答案：\\boxed{21}+8=29。", "21", "ungraded"},
		{"final label after calculations", "先计算7+9+12=28，再加1。\n最终答案：29个。", "21", "failed"},
		{"unlabelled reasoning is not a conclusion", "9个与12个合计21个，但是仍需继续验证。", "21", "ungraded"},
		{"conflicting conclusions need review", "答案是21个。\n最终答案：29个。", "21", "ungraded"},
		{"plain answer", " **21** ", "21", "passed"},
		{"english conclusion", "The answer is **21**.\nHere is the reasoning: 9 + 12 = 21.", "21", "passed"},
		{"equivalent decimal", "Final answer: -0.50", "-0.5", "passed"},
		{"fractional digit changes value", "答案是21.1个。", "21", "failed"},
		{"no numeric conclusion", "暂时无法确定。", "21", "ungraded"},
		{"invalid numeric reference", "答案是21个。", "twenty one", "ungraded"},
		{"fraction is not its numerator", "答案是21/2。", "21", "ungraded"},
		{"expression is not its first operand", "答案是21+8=29。", "21", "ungraded"},
		{"range is not a single conclusion", "答案是21到29。", "21", "ungraded"},
		{"alternative is not a single conclusion", "答案是21或者29。", "21", "ungraded"},
		{"labelled correction to wrong value", "答案是21个。\n\n最终答案：29个。", "21", "ungraded"},
		{"explicit final field after explanation", "21个不能保证，所以取29个。\nfinal_answer: 29", "21", "failed"},
		{"conclusion in quoted code is not authoritative", "```text\n答案是21\n```\n以上是假设，还需要验证。", "21", "ungraded"},
		{"explicit field conflicts with labelled conclusion", "Final answer: 29.\nfinal_answer: 21", "21", "ungraded"},
		{"boxed operand is not final", "计算过程：\\boxed{21}+8=29。", "21", "ungraded"},
		{"boxed intermediate is not a conclusion", "计算过程：\\boxed{21}。这只是中间值，还需要验证。", "21", "ungraded"},
		{"hypothetical boxed answer is not a conclusion", "假设答案为\\boxed{21}。这不能保证，必须取29个。", "21", "ungraded"},
		{"multiline hypothetical box needs review", "假设答案为\n\\boxed{21}。\n这不能保证，必须取29个。", "21", "ungraded"},
		{"standalone boxed answer", "\\[\\boxed{21}\\]。", "21", "passed"},
		{"indeterminate final label in opening paragraph", "答案是21个。\n最终答案：无法确定。", "21", "ungraded"},
		{"hypothetical is not a conclusion", "假设答案是21个。这不足以保证，必须取29个。", "21", "ungraded"},
		{"negated conclusion is not an answer", "答案不是21个，而是29个。", "21", "ungraded"},
		{"conflicting boxed explanation", "最少取出21个。\n\n因此最终为\\boxed{29}。", "21", "ungraded"},
		{"malformed final field needs review", "final_answer: 21\nfinal_answer: 29 or 30", "21", "ungraded"},
		{"ambiguous labelled final answer", "Final answer: 21 or 29.\nfinal_answer: 21", "21", "ungraded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, EvaluateQualityMonitorAnswer("numeric", tc.answer, tc.expected))
		})
	}
	assert.Equal(t, "failed", EvaluateQualityMonitorAnswer("exact", "答案是21个。", "21"), "existing exact semantics must remain strict")
}

func TestQualityMonitorNumericTruncatedAnswerRequiresReview(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Questions[0].MatchType = "numeric"
	plan.Questions[0].ExpectedAnswer = "21"
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{Answer: "答案是21个。", AnswerTruncated: true}, nil
	}))
	var result model.QualityMonitorResult
	require.NoError(t, model.DB.First(&result).Error)
	assert.Equal(t, "ungraded", result.Status)
	assert.True(t, result.AnswerTruncated)
}

func TestQualityMonitorNumericRuleValidationAndFullAnswerPreserved(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Questions[0].MatchType = "numeric"
	plan.Questions[0].ExpectedAnswer = "21"
	require.NoError(t, ValidateQualityMonitorPlan(&plan))
	plan.Questions[0].ExpectedAnswer = "21个"
	require.Error(t, ValidateQualityMonitorPlan(&plan))
	plan.Questions[0].ExpectedAnswer = "21"
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "numeric-runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	answer := "最少取出 **21 个**。\n\n取9个圆形和12个五角星形，理由如下。"
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "numeric-runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{Answer: answer}, nil
	}))
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "passed", items[0].Status)
	assert.Equal(t, answer, items[0].Answer)
}

func TestQualityMonitorManualRunPausedAndGlobalConflict(t *testing.T) {
	plan := qualityMonitorFixture(t)
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	task, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	_, err = StartQualityMonitorRun(plan.ID)
	require.ErrorIs(t, err, ErrQualityMonitorBusy)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	_, ok, err = model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "other", common.GetTimestamp()+60)
	require.NoError(t, err)
	assert.False(t, ok)
	err = RunQualityMonitorTask(context.Background(), claimed, "runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{Answer: "42", ActualResponseModel: "gpt-6-astra-actual", EstimatedQuota: 5}, nil
	})
	require.NoError(t, err)
	stored, err := model.GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.False(t, stored.Enabled)
	assert.Zero(t, stored.NextRunAt)
	items, total, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, "passed", items[0].Status)
	assert.Equal(t, "42", items[0].Answer)
}

func TestQualityMonitorFailedScheduleAdvancesAndUnsupportedPairSkips(t *testing.T) {
	plan := qualityMonitorFixture(t)
	plan.Models = append(plan.Models, "gpt-6.1-sol")
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	plan.Enabled = true
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, false))
	require.True(t, HasDueQualityMonitorPlans(common.GetTimestamp()))
	task, err := model.CreateSystemTask(model.SystemTaskTypeQualityMonitor, nil, nil)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "runner", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	err = RunQualityMonitorTask(context.Background(), claimed, "runner", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		return QualityMonitorProbeResult{}, errors.New("upstream failed with secret")
	})
	require.NoError(t, err)
	assert.False(t, HasDueQualityMonitorPlans(common.GetTimestamp()))
	items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, "skipped", items[0].Status)
	assert.Equal(t, "error", items[1].Status)
	assert.NotContains(t, items[1].Error, "secret")
}
