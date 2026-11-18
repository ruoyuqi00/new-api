package controller

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func qualityMonitorAdmin(c *gin.Context) bool {
	if c.GetInt("id") < 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Authentication required", "data": nil})
		return false
	}
	if c.GetInt("role") < common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Administrator access required", "data": nil})
		return false
	}
	return true
}

func qualityMonitorAllowedGroups(c *gin.Context) (map[string]string, error) {
	if c.GetInt("id") < 1 {
		return nil, errors.New("authentication required")
	}
	if c.GetInt("role") >= common.RoleAdminUser {
		return nil, nil
	}
	var user model.User
	if err := model.DB.Select("id", "group").First(&user, c.GetInt("id")).Error; err != nil {
		return nil, err
	}
	return service.GetUserUsableGroups(user.Group), nil
}

func qualityMonitorFailure(c *gin.Context, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, gorm.ErrRecordNotFound) {
		status = http.StatusNotFound
	}
	if errors.Is(err, service.ErrQualityMonitorBusy) {
		status = http.StatusConflict
	}
	c.JSON(status, gin.H{"success": false, "message": err.Error(), "data": nil})
}

func GetQualityMonitorOptions(c *gin.Context) {
	groups, err := qualityMonitorAllowedGroups(c)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	options, err := service.GetQualityMonitorOptions(groups)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	filter := model.QualityMonitorResultFilter{Admin: c.GetInt("role") >= common.RoleAdminUser}
	for group := range groups {
		filter.AllowedGroups = append(filter.AllowedGroups, group)
	}
	scopes, err := model.ListQualityMonitorResultScopes(filter)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"models": options.Models, "groups": options.Groups, "result_scopes": scopes}})
}

func GetQualityMonitorPlans(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	plans, err := model.ListQualityMonitorPlans()
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": plans})
}

func GetLatestQualityMonitorRun(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	task, err := model.GetLatestSystemTask(model.SystemTaskTypeQualityMonitor)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	if task == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}

func CreateQualityMonitorPlan(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	var plan model.QualityMonitorPlan
	if err := c.ShouldBindJSON(&plan); err != nil {
		qualityMonitorFailure(c, errors.New("invalid plan configuration"))
		return
	}
	if err := service.ValidateQualityMonitorPlan(&plan); err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	if err := model.SaveQualityMonitorPlan(&plan, true); err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": plan})
}

func UpdateQualityMonitorPlan(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 1 {
		qualityMonitorFailure(c, errors.New("invalid plan id"))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	var plan model.QualityMonitorPlan
	if err := c.ShouldBindJSON(&plan); err != nil {
		qualityMonitorFailure(c, errors.New("invalid plan configuration"))
		return
	}
	plan.ID = id
	existing, err := model.GetQualityMonitorPlan(id)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	if err := service.ValidateQualityMonitorPlan(&plan, existing.Groups); err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	if err := model.SaveQualityMonitorPlan(&plan, false); err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": plan})
}

func DeleteQualityMonitorPlan(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 1 {
		qualityMonitorFailure(c, errors.New("invalid plan id"))
		return
	}
	if _, err := model.GetQualityMonitorPlan(id); err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	if err := model.DeleteQualityMonitorPlan(id); err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
}

func RemoveQualityMonitorGroup(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	var input struct {
		Group        string `json:"group"`
		ClearHistory bool   `json:"clear_history"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		qualityMonitorFailure(c, errors.New("invalid monitor group removal"))
		return
	}
	result, err := service.RemoveQualityMonitorGroup(input.Group, input.ClearHistory)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	recordManageAudit(c, "quality_monitor.group_remove", map[string]interface{}{"group": input.Group, "clear_history": input.ClearHistory, "updated_plans": result.UpdatedPlans, "deleted_results": result.DeletedResults})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": result})
}

func RunQualityMonitorPlan(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 1 {
		qualityMonitorFailure(c, errors.New("invalid plan id"))
		return
	}
	task, err := service.StartQualityMonitorRun(id)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"task_id": task.TaskID}})
}

func ReviewQualityMonitorResult(c *gin.Context) {
	if !qualityMonitorAdmin(c) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 1 {
		qualityMonitorFailure(c, errors.New("invalid result id"))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var review struct {
		Status *string `json:"status"`
		Note   string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&review); err != nil || review.Status == nil {
		qualityMonitorFailure(c, errors.New("invalid review"))
		return
	}
	result, err := model.ReviewQualityMonitorResult(id, *review.Status, review.Note, c.GetInt("id"))
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": result})
}

func GetQualityMonitorResults(c *gin.Context) {
	groups, err := qualityMonitorAllowedGroups(c)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	planID, _ := strconv.Atoi(c.Query("plan_id"))
	if page < 1 || page > 1000000 || pageSize < 1 || pageSize > 100 || planID < 0 {
		qualityMonitorFailure(c, errors.New("invalid result pagination or filter"))
		return
	}
	filter := model.QualityMonitorResultFilter{Admin: c.GetInt("role") >= common.RoleAdminUser, Group: c.Query("group"), Model: c.Query("model"), PlanID: planID, Page: page, PageSize: pageSize}
	for group := range groups {
		filter.AllowedGroups = append(filter.AllowedGroups, group)
	}
	items, total, err := model.ListQualityMonitorResults(filter)
	if err != nil {
		qualityMonitorFailure(c, err)
		return
	}
	// An explicit public view prevents new internal fields from becoming visible.
	if !filter.Admin {
		public := make([]gin.H, 0, len(items))
		for _, r := range items {
			public = append(public, gin.H{"id": r.ID, "plan_id": r.PlanID, "plan_name": r.PlanName, "group": r.Group, "model": r.Model, "question_id": r.QuestionID, "prompt": r.Prompt, "expected_answer": r.ExpectedAnswer, "answer": r.Answer, "status": r.Status, "review_status": r.ReviewStatus, "reviewed_at": r.ReviewedAt, "duration_ms": r.DurationMS, "created_at": r.CreatedAt, "answer_truncated": r.AnswerTruncated, "reasoning_effort": r.ReasoningEffort})
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": public, "total": total}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": items, "total": total}})
}

var qualityMonitorArtworkExplanation = regexp.MustCompile(`(?i)(解释|区别|原理|讲解|\b(explain|difference)\b|what is|how does)`)
var qualityMonitorArtworkAction = regexp.MustCompile(`(?i)(生成|制作|创建|绘制|画|写|实现|输出|返回|给我|\b(create|generate|draw|build|render|make|write|implement|provide|return|output)\b)`)
var qualityMonitorArtworkSubject = regexp.MustCompile(`(?i)(\b(html|svg|canvas|animation|animated)\b|动画)`)
var qualityMonitorArtworkNoExplanation = regexp.MustCompile(`(?i)(不要|无需|不用|不需要|别)(任何)?(解释|讲解)|\b(do not|don't)\s+explain\b|\b(no|without)\s+explanations?\b`)

// Keep the intent check aligned with getArtworkPresentation in the monitor UI.
func qualityMonitorArtworkInstructions(prompt string) string {
	intent := qualityMonitorArtworkNoExplanation.ReplaceAllString(prompt, "")
	if qualityMonitorArtworkExplanation.MatchString(intent) || !qualityMonitorArtworkAction.MatchString(strings.ReplaceAll(intent, "动画", "")) || !qualityMonitorArtworkSubject.MatchString(prompt) {
		return ""
	}
	format := "HTML"
	lower := strings.ToLower(prompt)
	if strings.Contains(lower, "svg") && !strings.Contains(lower, "html") && !strings.Contains(lower, "canvas") {
		format = "SVG"
	}
	return "Return exactly one complete standalone " + format + " document as your final text reply, containing the requested artwork or animation. Include all required styles, scripts, and artwork inline, without external dependencies. Do not include explanations, reasoning, Markdown fences, drafts, external artifact links, or instructions for opening another site. Return the actual source code in the reply, not a description or a link."
}

func probeQualityMonitorChannel(ctx context.Context, channel *model.Channel, plan model.QualityMonitorPlan, question model.QualityMonitorQuestion) (service.QualityMonitorProbeResult, error) {
	input, err := common.Marshal(question.Prompt)
	if err != nil {
		return service.QualityMonitorProbeResult{}, err
	}
	budget := uint(plan.MaxOutputTokens)
	stream := true
	instructions := ""
	if question.MatchType == "numeric" {
		instructions = "Solve the question independently. You may explain your reasoning. End your reply with one separate line in the format final_answer: NUMBER, using a single integer or decimal without units. If no single numeric answer can be determined, do not invent one and omit that line."
	} else {
		instructions = qualityMonitorArtworkInstructions(question.Prompt)
	}
	var request dto.Request
	endpoint := constant.EndpointTypeOpenAIResponse
	if strings.HasPrefix(plan.Models[0], "claude-") {
		outputConfig, marshalErr := common.Marshal(dto.OutputConfigForEffort{Effort: plan.ReasoningEffort})
		if marshalErr != nil {
			return service.QualityMonitorProbeResult{}, marshalErr
		}
		claudeRequest := &dto.ClaudeRequest{Model: plan.Models[0], Messages: []dto.ClaudeMessage{{Role: "user", Content: question.Prompt}}, MaxTokens: &budget, Stream: &stream, Thinking: &dto.Thinking{Type: "adaptive"}, OutputConfig: outputConfig}
		if instructions != "" {
			claudeRequest.System = instructions
		}
		request = claudeRequest
		endpoint = constant.EndpointTypeAnthropic
	} else {
		responsesRequest := &dto.OpenAIResponsesRequest{Model: plan.Models[0], Input: input, Reasoning: &dto.Reasoning{Effort: plan.ReasoningEffort}, MaxOutputTokens: &budget, Stream: &stream, Store: []byte("false")}
		if instructions != "" {
			responsesRequest.Instructions, err = common.Marshal(instructions)
		}
		if err != nil {
			return service.QualityMonitorProbeResult{}, err
		}
		request = responsesRequest
	}
	result := testChannel(ctx, channel, 0, plan.Models[0], string(endpoint), true, "", channelTestOptions{Request: request, Group: plan.Groups[0]})
	if result.localErr != nil {
		if result.newAPIError != nil {
			return service.QualityMonitorProbeResult{}, result.newAPIError
		}
		return service.QualityMonitorProbeResult{}, result.localErr
	}
	return service.QualityMonitorProbeResult{Answer: result.responseContent, AnswerTruncated: result.responseTruncated, ActualResponseModel: result.actualResponseModel, EstimatedQuota: result.estimatedQuota, Usage: result.monitorUsage}, nil
}

type qualityMonitorHandler struct{}

func (qualityMonitorHandler) Type() string { return model.SystemTaskTypeQualityMonitor }
func (qualityMonitorHandler) Enabled() bool {
	now := common.GetTimestamp()
	if service.HasDueQualityMonitorPlans(now) {
		return true
	}
	excess, err := model.HasExcessQualityMonitorResults()
	return err == nil && excess
}
func (qualityMonitorHandler) Interval() time.Duration { return 0 }
func (qualityMonitorHandler) NewPayload() any         { return nil }
func (qualityMonitorHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	err := service.RunQualityMonitorTask(ctx, task, runnerID, probeQualityMonitorChannel)
	status := model.SystemTaskStatusSucceeded
	if err != nil {
		status = model.SystemTaskStatusFailed
	}
	finishSystemTaskHandler(task, runnerID, status, nil, err)
}
