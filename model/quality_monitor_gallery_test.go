package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Scope metadata and result pages must apply the same visibility and filters,
// including retained results whose plan has since been deleted.
func TestQualityMonitorResultScopesFollowResultVisibilityFilters(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&QualityMonitorPlan{}, &QualityMonitorResult{}))
	t.Cleanup(func() {
		DB.Where("1 = 1").Delete(&QualityMonitorResult{})
		DB.Where("1 = 1").Delete(&QualityMonitorPlan{})
	})
	published := QualityMonitorPlan{Name: "Published", Published: true}
	other := QualityMonitorPlan{Name: "Other published", Published: true}
	private := QualityMonitorPlan{Name: "Private"}
	deleted := QualityMonitorPlan{Name: "Deleted", Published: true}
	for _, plan := range []*QualityMonitorPlan{&published, &other, &private, &deleted} {
		require.NoError(t, DB.Create(plan).Error)
	}
	rows := []QualityMonitorResult{
		{PlanID: published.ID, Group: "alpha", Model: "first", QuestionID: "q1"},
		{PlanID: published.ID, Group: "alpha", Model: "first", QuestionID: "q2"},
		{PlanID: published.ID, Group: "alpha", Model: "second", QuestionID: "q1"},
		{PlanID: published.ID, Group: "beta", Model: "first", QuestionID: "q1"},
		{PlanID: other.ID, Group: "alpha", Model: "first", QuestionID: "q1"},
		{PlanID: private.ID, Group: "alpha", Model: "first", QuestionID: "q1"},
		{PlanID: deleted.ID, Group: "alpha", Model: "first", QuestionID: "q1"},
	}
	require.NoError(t, DB.Create(&rows).Error)
	require.NoError(t, DeleteQualityMonitorPlan(deleted.ID))
	for _, tc := range []struct {
		name   string
		filter QualityMonitorResultFilter
		want   []QualityMonitorGalleryScope
	}{
		{
			name:   "all public scopes ignore page bounds and deduplicate questions",
			filter: QualityMonitorResultFilter{AllowedGroups: []string{"alpha"}, Page: 2, PageSize: 1},
			want:   []QualityMonitorGalleryScope{{PlanID: published.ID, Group: "alpha", Model: "first"}, {PlanID: published.ID, Group: "alpha", Model: "second"}, {PlanID: other.ID, Group: "alpha", Model: "first"}},
		},
		{
			name: "no allowed groups", filter: QualityMonitorResultFilter{}, want: []QualityMonitorGalleryScope{},
		},
		{
			name: "forbidden group filter", filter: QualityMonitorResultFilter{AllowedGroups: []string{"alpha"}, Group: "beta"}, want: []QualityMonitorGalleryScope{},
		},
		{
			name: "private plan filter", filter: QualityMonitorResultFilter{AllowedGroups: []string{"alpha"}, PlanID: private.ID}, want: []QualityMonitorGalleryScope{},
		},
		{
			name: "deleted plan filter", filter: QualityMonitorResultFilter{AllowedGroups: []string{"alpha"}, PlanID: deleted.ID}, want: []QualityMonitorGalleryScope{},
		},
		{
			name: "published plan filter", filter: QualityMonitorResultFilter{AllowedGroups: []string{"alpha"}, PlanID: other.ID},
			want: []QualityMonitorGalleryScope{{PlanID: other.ID, Group: "alpha", Model: "first"}},
		},
		{
			name: "group and model filter", filter: QualityMonitorResultFilter{AllowedGroups: []string{"alpha", "beta"}, Group: "alpha", Model: "second"},
			want: []QualityMonitorGalleryScope{{PlanID: published.ID, Group: "alpha", Model: "second"}},
		},
		{
			name: "admin includes private and deleted plans", filter: QualityMonitorResultFilter{Admin: true},
			want: []QualityMonitorGalleryScope{{PlanID: published.ID, Group: "alpha", Model: "first"}, {PlanID: published.ID, Group: "alpha", Model: "second"}, {PlanID: published.ID, Group: "beta", Model: "first"}, {PlanID: other.ID, Group: "alpha", Model: "first"}, {PlanID: private.ID, Group: "alpha", Model: "first"}, {PlanID: deleted.ID, Group: "alpha", Model: "first"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scopes, err := ListQualityMonitorResultScopes(tc.filter)
			require.NoError(t, err)
			assert.NotNil(t, scopes, "empty metadata must serialize as an array")
			assert.ElementsMatch(t, tc.want, scopes)
			filter := tc.filter
			filter.Page = 1
			filter.PageSize = 100
			items, _, err := ListQualityMonitorResults(filter)
			require.NoError(t, err)
			resultScopes := make([]QualityMonitorGalleryScope, 0)
			seen := make(map[QualityMonitorGalleryScope]bool)
			for _, item := range items {
				scope := QualityMonitorGalleryScope{PlanID: item.PlanID, Group: item.Group, Model: item.Model}
				if !seen[scope] {
					resultScopes = append(resultScopes, scope)
					seen[scope] = true
				}
			}
			assert.ElementsMatch(t, tc.want, resultScopes)
		})
	}
}
