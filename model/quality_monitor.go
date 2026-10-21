package model

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Keep full long-form artwork while bounding each stored answer independently
// of the provider's token accounting.
const QualityMonitorMaxAnswerBytes = 2 << 20

type QualityMonitorQuestion struct {
	ID             string `json:"id"`
	Prompt         string `json:"prompt"`
	ExpectedAnswer string `json:"expected_answer"`
	MatchType      string `json:"match_type"`
}

// Five maximum-size prompts and reference answers exceed MySQL TEXT capacity.
// Keep JSON as text while selecting sufficient capacity for that dialect.
type QualityMonitorQuestionsJSON string

func (QualityMonitorQuestionsJSON) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db != nil && db.Dialector.Name() == "mysql" {
		return "LONGTEXT"
	}
	return "TEXT"
}

type QualityMonitorPlan struct {
	ID              int                         `json:"id" gorm:"primaryKey"`
	Name            string                      `json:"name" gorm:"type:varchar(128)"`
	Enabled         bool                        `json:"enabled" gorm:"index"`
	Published       bool                        `json:"published" gorm:"index"`
	Groups          []string                    `json:"groups" gorm:"-"`
	Models          []string                    `json:"models" gorm:"-"`
	Questions       []QualityMonitorQuestion    `json:"questions" gorm:"-"`
	GroupsJSON      string                      `json:"-" gorm:"type:text"`
	ModelsJSON      string                      `json:"-" gorm:"type:text"`
	QuestionsJSON   QualityMonitorQuestionsJSON `json:"-"`
	IntervalMinutes int                         `json:"interval_minutes"`
	ReasoningEffort string                      `json:"reasoning_effort" gorm:"type:varchar(16)"`
	MaxOutputTokens int                         `json:"max_output_tokens"`
	TimeoutSeconds  int                         `json:"timeout_seconds"`
	LastRunAt       int64                       `json:"last_run_at"`
	NextRunAt       int64                       `json:"next_run_at" gorm:"bigint;index"`
	CreatedAt       int64                       `json:"created_at" gorm:"bigint"`
	UpdatedAt       int64                       `json:"updated_at" gorm:"bigint"`
}

func (p *QualityMonitorPlan) BeforeSave(_ *gorm.DB) error {
	groups, err := common.Marshal(p.Groups)
	if err != nil {
		return err
	}
	models, err := common.Marshal(p.Models)
	if err != nil {
		return err
	}
	questions, err := common.Marshal(p.Questions)
	if err != nil {
		return err
	}
	p.GroupsJSON = string(groups)
	p.ModelsJSON = string(models)
	p.QuestionsJSON = QualityMonitorQuestionsJSON(questions)
	return nil
}

func (p *QualityMonitorPlan) AfterFind(_ *gorm.DB) error {
	if err := common.UnmarshalJsonStr(p.GroupsJSON, &p.Groups); err != nil {
		return err
	}
	if err := common.UnmarshalJsonStr(p.ModelsJSON, &p.Models); err != nil {
		return err
	}
	return common.UnmarshalJsonStr(string(p.QuestionsJSON), &p.Questions)
}

func SaveQualityMonitorPlan(p *QualityMonitorPlan, create bool) error {
	now := common.GetTimestamp()
	p.UpdatedAt = now
	if create {
		p.ID = 0
		p.Enabled = false
		p.Published = false
		p.CreatedAt = now
		p.LastRunAt = 0
		p.NextRunAt = 0
		return DB.Create(p).Error
	}
	existing, err := GetQualityMonitorPlan(p.ID)
	if err != nil {
		return err
	}
	if err := p.BeforeSave(nil); err != nil {
		return err
	}
	updates := map[string]any{"name": p.Name, "enabled": p.Enabled, "published": p.Published, "groups_json": p.GroupsJSON, "models_json": p.ModelsJSON, "questions_json": p.QuestionsJSON, "interval_minutes": p.IntervalMinutes, "reasoning_effort": p.ReasoningEffort, "max_output_tokens": p.MaxOutputTokens, "timeout_seconds": p.TimeoutSeconds, "updated_at": now}
	if !p.Enabled && existing.Enabled {
		updates["next_run_at"] = 0
	} else if p.Enabled && !existing.Enabled {
		updates["next_run_at"] = gorm.Expr("CASE WHEN next_run_at > ? THEN next_run_at ELSE ? END", now, now)
	}
	// Update config columns only: scheduling belongs to the worker, and Save's
	// insert fallback would otherwise recreate a concurrently deleted plan.
	if err := DB.Model(&QualityMonitorPlan{}).Where("id = ?", p.ID).Updates(updates).Error; err != nil {
		return err
	}
	current, err := GetQualityMonitorPlan(p.ID)
	if err == nil {
		*p = *current
	}
	return err
}

func GetQualityMonitorPlan(id int) (*QualityMonitorPlan, error) {
	var p QualityMonitorPlan
	err := DB.First(&p, id).Error
	return &p, err
}

func ListQualityMonitorPlans() ([]QualityMonitorPlan, error) {
	plans := make([]QualityMonitorPlan, 0)
	err := DB.Order("id desc").Find(&plans).Error
	return plans, err
}

func DeleteQualityMonitorPlan(id int) error { return DB.Delete(&QualityMonitorPlan{}, id).Error }

// Nullable fields distinguish unavailable or historical telemetry from a
// measured zero. UsageSource retains the adapter's upstream/estimated origin.
type QualityMonitorUsage struct {
	InputTokens     *int    `json:"input_tokens"`
	OutputTokens    *int    `json:"output_tokens"`
	TotalTokens     *int    `json:"total_tokens"`
	ReasoningTokens *int    `json:"reasoning_tokens"`
	CachedTokens    *int    `json:"cached_tokens"`
	UsageSource     *string `json:"usage_source" gorm:"type:varchar(32)"`
}

type QualityMonitorResult struct {
	QualityMonitorUsage
	ID             int    `json:"id" gorm:"primaryKey"`
	PlanID         int    `json:"plan_id" gorm:"index"`
	PlanName       string `json:"plan_name" gorm:"type:varchar(128)"`
	Group          string `json:"group" gorm:"type:varchar(64);index"`
	Model          string `json:"model" gorm:"type:varchar(255);index"`
	QuestionID     string `json:"question_id" gorm:"type:varchar(64)"`
	Prompt         string `json:"prompt" gorm:"type:text"`
	ExpectedAnswer string `json:"expected_answer" gorm:"type:text"`
	// Unbounded strings use LONGTEXT on MySQL and TEXT on PostgreSQL/SQLite.
	Answer                       string  `json:"answer"`
	Status                       string  `json:"status" gorm:"type:varchar(16)"`
	ReviewStatus                 string  `json:"review_status" gorm:"type:varchar(16)"`
	ReviewNote                   string  `json:"review_note,omitempty" gorm:"type:text"`
	ReviewedBy                   int     `json:"reviewed_by,omitempty"`
	ReviewedAt                   int64   `json:"reviewed_at" gorm:"bigint"`
	DurationMS                   int64   `json:"duration_ms"`
	CreatedAt                    int64   `json:"created_at" gorm:"bigint;index"`
	AnswerTruncated              bool    `json:"answer_truncated"`
	ReasoningEffort              string  `json:"reasoning_effort" gorm:"type:varchar(16)"`
	ChannelID                    int     `json:"channel_id,omitempty"`
	Error                        string  `json:"error,omitempty" gorm:"type:text"`
	ActualResponseModel          string  `json:"actual_response_model,omitempty" gorm:"type:varchar(255)"`
	EstimatedQuota               int     `json:"estimated_quota,omitempty"`
	PromptRoutingMatched         *bool   `json:"prompt_routing_matched"`
	PromptRoutingApplied         *bool   `json:"prompt_routing_applied"`
	PromptRoutingReason          *string `json:"prompt_routing_reason" gorm:"type:varchar(64)"`
	PromptRoutingRuleID          *string `json:"prompt_routing_rule_id" gorm:"type:varchar(64)"`
	PromptRoutingRuleName        *string `json:"prompt_routing_rule_name" gorm:"type:varchar(128)"`
	PromptRoutingRulePattern     *string `json:"prompt_routing_rule_pattern" gorm:"type:text"`
	PromptRoutingRuleMatchType   *string `json:"prompt_routing_rule_match_type" gorm:"type:varchar(16)"`
	PromptRoutingTargetChannelID *int    `json:"prompt_routing_target_channel_id"`
	PromptRoutingLimitBypassed   *bool   `json:"prompt_routing_limit_bypassed"`
}

// ReviewQualityMonitorResult keeps the captured answer and automatic verdict
// intact. An empty review status restores the automatic verdict.
func ReviewQualityMonitorResult(id int, status, note string, reviewerID int) (*QualityMonitorResult, error) {
	if reviewerID < 1 || (status != "" && status != "passed" && status != "failed") {
		return nil, errors.New("invalid review")
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 2000 {
		return nil, errors.New("review note exceeds 2000 characters")
	}
	var result QualityMonitorResult
	if err := DB.First(&result, id).Error; err != nil {
		return nil, err
	}
	if status != "" && (result.Status == "error" || result.Status == "skipped" || strings.TrimSpace(result.Answer) == "") {
		return nil, errors.New("only returned answers can be reviewed")
	}
	if status == "" {
		note = ""
	}
	updates := map[string]any{"review_status": status, "review_note": note, "reviewed_by": reviewerID, "reviewed_at": common.GetTimestamp()}
	if err := DB.Model(&QualityMonitorResult{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	// Re-read also handles a concurrently deleted result, without Save's insert fallback.
	err := DB.First(&result, id).Error
	return &result, err
}

type QualityMonitorResultFilter struct {
	Admin         bool
	AllowedGroups []string
	Group         string
	Model         string
	PlanID        int
	Page          int
	PageSize      int
}

func qualityMonitorResultsQuery(f QualityMonitorResultFilter) *gorm.DB {
	query := DB.Model(&QualityMonitorResult{})
	if !f.Admin {
		if len(f.AllowedGroups) == 0 {
			return query.Where("1 = 0")
		}
		query = query.Where(commonGroupCol+" IN ?", f.AllowedGroups).Where("plan_id IN (?)", DB.Model(&QualityMonitorPlan{}).Select("id").Where("published = ?", true))
		// Hide transport failures before counting, pagination, and scope discovery.
		// Wrong answers and pending reviews still belong in the public history.
		query = query.Where("status NOT IN ?", []string{"error", "skipped"})
	}
	if f.Group != "" {
		query = query.Where(commonGroupCol+" = ?", f.Group)
	}
	if f.Model != "" {
		query = query.Where("model = ?", f.Model)
	}
	if f.PlanID > 0 {
		query = query.Where("plan_id = ?", f.PlanID)
	}
	return query
}

// Gallery metadata deliberately exposes only the dimensions needed to browse
// persisted results, independently of live channel abilities and pagination.
type QualityMonitorGalleryScope struct {
	PlanID int    `json:"plan_id"`
	Group  string `json:"group"`
	Model  string `json:"model"`
}

func ListQualityMonitorResultScopes(f QualityMonitorResultFilter) ([]QualityMonitorGalleryScope, error) {
	scopes := make([]QualityMonitorGalleryScope, 0)
	columns := "plan_id, " + commonGroupCol + ", model"
	err := qualityMonitorResultsQuery(f).Distinct(columns).Order(columns).Scan(&scopes).Error
	return scopes, err
}

func ListQualityMonitorResults(f QualityMonitorResultFilter) ([]QualityMonitorResult, int64, error) {
	items := make([]QualityMonitorResult, 0)
	query := qualityMonitorResultsQuery(f)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = 20
	}
	if f.PageSize > 100 {
		f.PageSize = 100
	}
	err := query.Order("id desc").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&items).Error
	return items, total, err
}

// A result count belongs to a plan/group/model/question, regardless of which
// channel answered or whether the probe succeeded. IDs define history order.
const qualityMonitorRetainedResults = 20

type qualityMonitorResultScope struct {
	PlanID     int
	Group      string
	Model      string
	QuestionID string
}

func qualityMonitorOverflowScopes(limit int) ([]qualityMonitorResultScope, error) {
	var scopes []qualityMonitorResultScope
	columns := "plan_id, " + commonGroupCol + ", model, question_id"
	err := DB.Model(&QualityMonitorResult{}).Select(columns).Group(columns).
		Having("COUNT(*) > ?", qualityMonitorRetainedResults).Order(columns).Limit(limit).Scan(&scopes).Error
	return scopes, err
}

func HasExcessQualityMonitorResults() (bool, error) {
	scopes, err := qualityMonitorOverflowScopes(1)
	return len(scopes) > 0, err
}

func pruneQualityMonitorScope(db *gorm.DB, scope qualityMonitorResultScope, limit int) (int64, error) {
	where := map[string]any{"plan_id": scope.PlanID, "group": scope.Group, "model": scope.Model, "question_id": scope.QuestionID}
	var boundary []int
	if err := db.Model(&QualityMonitorResult{}).Where(where).Order("id desc").Offset(qualityMonitorRetainedResults-1).Limit(1).Pluck("id", &boundary).Error; err != nil {
		return 0, err
	}
	if len(boundary) == 0 {
		return 0, nil
	}
	var ids []int
	if err := db.Model(&QualityMonitorResult{}).Where(where).Where("id < ?", boundary[0]).Order("id asc").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	result := db.Where("id IN ?", ids).Delete(&QualityMonitorResult{})
	return result.RowsAffected, result.Error
}

func CreateQualityMonitorResult(result *QualityMonitorResult) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(result).Error; err != nil {
			return err
		}
		_, err := pruneQualityMonitorScope(tx, qualityMonitorResultScope{PlanID: result.PlanID, Group: result.Group, Model: result.Model, QuestionID: result.QuestionID}, 500)
		return err
	})
}

// Bound legacy cleanup to 500 rows per task. The scheduler keeps requesting
// cleanup-only tasks while any scope still exceeds its retained count.
func CleanupQualityMonitorResults() (int64, error) {
	scopes, err := qualityMonitorOverflowScopes(25)
	if err != nil {
		return 0, err
	}
	var deleted int64
	for _, scope := range scopes {
		count, err := pruneQualityMonitorScope(DB, scope, 500-int(deleted))
		deleted += count
		if err != nil || deleted >= 500 {
			return deleted, err
		}
	}
	return deleted, nil
}
