package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQualityMonitorGroupRemovalRequiresAdminAndExplicitScope(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	plan := model.QualityMonitorPlan{Name: "old monitor", Groups: []string{"retired", "alpha"}, Models: []string{"gpt-6.2-sol"}}
	require.NoError(t, db.Create(&plan).Error)
	row := model.QualityMonitorResult{PlanID: plan.ID, Group: "retired", Status: "passed"}
	require.NoError(t, db.Create(&row).Error)
	for _, actor := range []struct{ id, role, code int }{{0, 0, http.StatusUnauthorized}, {802, common.RoleCommonUser, http.StatusForbidden}} {
		ctx, w := qualityMonitorContext(http.MethodDelete, "/groups", `{"group":"retired","clear_history":true}`, actor.id, actor.role)
		RemoveQualityMonitorGroup(ctx)
		assert.Equal(t, actor.code, w.Code)
	}
	for _, body := range []string{`{}`, `{"group":" "}`, `{"group":"retired","clear_history":"yes"}`} {
		ctx, w := qualityMonitorContext(http.MethodDelete, "/groups", body, 801, common.RoleAdminUser)
		RemoveQualityMonitorGroup(ctx)
		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	}
	ctx, w := qualityMonitorContext(http.MethodDelete, "/groups", `{"group":"retired","clear_history":true}`, 801, common.RoleAdminUser)
	RemoveQualityMonitorGroup(ctx)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	saved, err := model.GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"alpha"}, saved.Groups)
	var remaining int64
	require.NoError(t, db.Model(&model.QualityMonitorResult{}).Where("id = ?", row.ID).Count(&remaining).Error)
	assert.Zero(t, remaining)
}
