package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Removing TEXT config serialization or using zero-value-skipping updates breaks
// these stored-plan and publication contracts.
func TestQualityMonitorPlanRoundTripAndPausedDefaults(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}, &QualityMonitorResult{}))
	t.Cleanup(func() {
		DB.Where("1 = 1").Delete(&QualityMonitorResult{})
		DB.Where("1 = 1").Delete(&QualityMonitorPlan{})
	})
	plan := QualityMonitorPlan{Name: "Routing check", Groups: []string{"alpha", "beta"}, Models: []string{"gpt-6-astra"}, IntervalMinutes: 10, ReasoningEffort: "high", MaxOutputTokens: 512, TimeoutSeconds: 30, Questions: []QualityMonitorQuestion{{ID: "q1", Prompt: "What is six times seven?", ExpectedAnswer: "42", MatchType: "exact"}}}
	require.NoError(t, SaveQualityMonitorPlan(&plan, true))
	assert.False(t, plan.Enabled)
	assert.False(t, plan.Published)
	assert.Zero(t, plan.NextRunAt)
	stored, err := GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.Equal(t, plan.Groups, stored.Groups)
	assert.Equal(t, plan.Questions, stored.Questions)
	stored.Enabled = true
	stored.Published = true
	require.NoError(t, SaveQualityMonitorPlan(stored, false))
	assert.GreaterOrEqual(t, stored.NextRunAt, common.GetTimestamp())
	stored.Enabled = false
	stored.Published = false
	require.NoError(t, SaveQualityMonitorPlan(stored, false))
	reloaded, err := GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.False(t, reloaded.Enabled)
	assert.False(t, reloaded.Published)
	assert.Zero(t, reloaded.NextRunAt)
}

func TestQualityMonitorLargeQuestionSetUsesPortableTextStorage(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}))
	t.Cleanup(func() { DB.Where("1 = 1").Delete(&QualityMonitorPlan{}) })
	plan := QualityMonitorPlan{Name: "large", Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}}
	for i := 0; i < 5; i++ {
		plan.Questions = append(plan.Questions, QualityMonitorQuestion{ID: fmt.Sprint(i), Prompt: strings.Repeat("p", 8192), ExpectedAnswer: strings.Repeat("e", 8192), MatchType: "exact"})
	}
	require.NoError(t, SaveQualityMonitorPlan(&plan, true))
	stored, err := GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.Equal(t, plan.Questions, stored.Questions)
	dialects := []struct {
		name      string
		dialector gorm.Dialector
		want      string
	}{
		{"mysql", mysql.New(mysql.Config{DSN: "local:local@tcp(127.0.0.1:1)/local", SkipInitializeWithVersion: true}), "LONGTEXT"},
		{"postgres", postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=local dbname=local sslmode=disable"}), "TEXT"},
	}
	for _, dialect := range dialects {
		t.Run(dialect.name, func(t *testing.T) {
			db, err := gorm.Open(dialect.dialector, &gorm.Config{DisableAutomaticPing: true, DryRun: true})
			require.NoError(t, err)
			stmt := &gorm.Statement{DB: db}
			require.NoError(t, stmt.Parse(&QualityMonitorPlan{}))
			field := stmt.Schema.LookUpField("QuestionsJSON")
			require.NotNil(t, field)
			assert.Equal(t, dialect.want, db.Migrator().FullDataTypeOf(field).SQL)
			require.NoError(t, stmt.Parse(&QualityMonitorResult{}))
			field = stmt.Schema.LookUpField("Answer")
			require.NotNil(t, field)
			assert.Equal(t, dialect.want, strings.ToUpper(db.Migrator().FullDataTypeOf(field).SQL), "long monitor answers must fit the database column")
			// The manual-run snapshot travels through the existing task table,
			// whose payload needs the same capacity as the persisted questions.
			require.NoError(t, stmt.Parse(&SystemTask{}))
			field = stmt.Schema.LookUpField("Payload")
			require.NotNil(t, field)
			assert.Equal(t, dialect.want, db.Migrator().FullDataTypeOf(field).SQL)
		})
	}
}

func TestQualityMonitorConfigEditPreservesConcurrentReservation(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}))
	t.Cleanup(func() { DB.Where("1 = 1").Delete(&QualityMonitorPlan{}) })
	plan := QualityMonitorPlan{Name: "Before", Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, Questions: []QualityMonitorQuestion{}, IntervalMinutes: 5}
	require.NoError(t, SaveQualityMonitorPlan(&plan, true))
	plan.Enabled = true
	require.NoError(t, SaveQualityMonitorPlan(&plan, false))
	reserved := common.GetTimestamp() + 600
	injected := false
	require.NoError(t, DB.Callback().Update().Before("gorm:update").Register("quality_monitor_reservation_test", func(tx *gorm.DB) {
		if injected || tx.Statement.Table != "quality_monitor_plans" {
			return
		}
		injected = true
		require.NoError(t, tx.Exec("UPDATE quality_monitor_plans SET last_run_at = ?, next_run_at = ? WHERE id = ?", 123, reserved, plan.ID).Error)
	}))
	defer DB.Callback().Update().Remove("quality_monitor_reservation_test")
	plan.Name = "Edited"
	require.NoError(t, SaveQualityMonitorPlan(&plan, false))
	stored, err := GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 123, stored.LastRunAt)
	assert.Equal(t, reserved, stored.NextRunAt)
	assert.Equal(t, "Edited", stored.Name)
}

func TestQualityMonitorConcurrentDeleteDoesNotRecreatePlan(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}))
	plan := QualityMonitorPlan{Name: "Before", Groups: []string{}, Models: []string{}, Questions: []QualityMonitorQuestion{}}
	require.NoError(t, SaveQualityMonitorPlan(&plan, true))
	injected := false
	require.NoError(t, DB.Callback().Update().Before("gorm:update").Register("quality_monitor_delete_test", func(tx *gorm.DB) {
		if injected || tx.Statement.Table != "quality_monitor_plans" {
			return
		}
		injected = true
		require.NoError(t, tx.Exec("DELETE FROM quality_monitor_plans WHERE id = ?", plan.ID).Error)
	}))
	defer DB.Callback().Update().Remove("quality_monitor_delete_test")
	require.Error(t, SaveQualityMonitorPlan(&plan, false))
	var count int64
	require.NoError(t, DB.Model(&QualityMonitorPlan{}).Where("id = ?", plan.ID).Count(&count).Error)
	assert.Zero(t, count)
}

// Group visibility and plan deletion must not expose private history or erase
// answers that are still within the retained result count.
func TestQualityMonitorResultsPermissionsRetentionAndPlanDeletion(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}, &QualityMonitorResult{}))
	t.Cleanup(func() {
		DB.Where("1 = 1").Delete(&QualityMonitorResult{})
		DB.Where("1 = 1").Delete(&QualityMonitorPlan{})
	})
	published := QualityMonitorPlan{Name: "Published", Published: true, Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, Questions: []QualityMonitorQuestion{}}
	private := QualityMonitorPlan{Name: "Private", Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, Questions: []QualityMonitorQuestion{}}
	require.NoError(t, DB.Create(&published).Error)
	require.NoError(t, DB.Create(&private).Error)
	now := common.GetTimestamp()
	rows := []QualityMonitorResult{{PlanID: published.ID, Group: "alpha", Model: "gpt-6-astra", Answer: "42", CreatedAt: now}, {PlanID: published.ID, Group: "beta", Model: "gpt-6-astra", Answer: "secret-group", CreatedAt: now}, {PlanID: private.ID, Group: "alpha", Model: "gpt-6-astra", Answer: "private", CreatedAt: now}}
	require.NoError(t, DB.Create(&rows).Error)
	items, total, err := ListQualityMonitorResults(QualityMonitorResultFilter{Page: 1, PageSize: 20, AllowedGroups: []string{"alpha"}})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, "42", items[0].Answer)
	require.NoError(t, DeleteQualityMonitorPlan(published.ID))
	_, total, err = ListQualityMonitorResults(QualityMonitorResultFilter{Admin: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	var remaining int64
	require.NoError(t, DB.Model(&QualityMonitorResult{}).Count(&remaining).Error)
	assert.EqualValues(t, 3, remaining)
}

func TestQualityMonitorRetentionKeepsLatestTwentyInEachScope(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}, &QualityMonitorResult{}))
	t.Cleanup(func() { DB.Where("1 = 1").Delete(&QualityMonitorResult{}) })
	scopes := []QualityMonitorResult{
		{PlanID: 1, Group: "alpha", Model: "gpt-6-astra", QuestionID: "q1"},
		{PlanID: 2, Group: "alpha", Model: "gpt-6-astra", QuestionID: "q1"},
		{PlanID: 1, Group: "beta", Model: "gpt-6-astra", QuestionID: "q1"},
		{PlanID: 1, Group: "alpha", Model: "gpt-6.1-sol", QuestionID: "q1"},
		{PlanID: 1, Group: "alpha", Model: "gpt-6-astra", QuestionID: "q2"},
	}
	wantIDs := make([]int, 0, 100)
	for _, scope := range scopes {
		for i := 0; i < 22; i++ {
			row := scope
			row.CreatedAt = common.GetTimestamp() - 40*86400
			row.ChannelID = i % 2
			row.Status = []string{"passed", "failed", "error", "skipped"}[i%4]
			require.NoError(t, DB.Create(&row).Error)
			if i >= 2 {
				wantIDs = append(wantIDs, row.ID)
			}
		}
	}
	deleted, err := CleanupQualityMonitorResults()
	require.NoError(t, err)
	assert.EqualValues(t, 10, deleted)
	items, total, err := ListQualityMonitorResults(QualityMonitorResultFilter{Admin: true, PageSize: 100})
	require.NoError(t, err)
	assert.EqualValues(t, 100, total, "retained answers remain readable after 30 days")
	gotIDs := make([]int, 0, len(items))
	for _, item := range items {
		gotIDs = append(gotIDs, item.ID)
	}
	assert.ElementsMatch(t, wantIDs, gotIDs)
}

func TestQualityMonitorRetentionDeletesBoundedBatches(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorResult{}))
	t.Cleanup(func() { DB.Where("1 = 1").Delete(&QualityMonitorResult{}) })
	rows := make([]QualityMonitorResult, 521)
	for i := range rows {
		rows[i] = QualityMonitorResult{PlanID: 1, Group: "alpha", Model: "gpt-6-astra", QuestionID: "q1", CreatedAt: common.GetTimestamp()}
	}
	require.NoError(t, DB.CreateInBatches(&rows, 50).Error)
	deleted, err := CleanupQualityMonitorResults()
	require.NoError(t, err)
	assert.EqualValues(t, 500, deleted)
	deleted, err = CleanupQualityMonitorResults()
	require.NoError(t, err)
	assert.EqualValues(t, 1, deleted)
	var ids []int
	require.NoError(t, DB.Model(&QualityMonitorResult{}).Order("id asc").Pluck("id", &ids).Error)
	wantIDs := make([]int, 0, 20)
	for _, row := range rows[501:] {
		wantIDs = append(wantIDs, row.ID)
	}
	assert.Equal(t, wantIDs, ids)
}
