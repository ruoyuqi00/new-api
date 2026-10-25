package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelfLogStatsCannotProbePrivateChannels(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Log{}))
	now := time.Now().Unix()
	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 42, Username: "privacy-user", CreatedAt: now, Type: model.LogTypeConsume, ChannelId: 2640, Quota: 100},
		{UserId: 42, Username: "privacy-user", CreatedAt: now, Type: model.LogTypeConsume, ChannelId: 2635, Quota: 200},
	}).Error)

	for _, query := range []string{"?channel=2640", "?channel=999999"} {
		t.Run(query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/log/self/stat"+query, nil)
			ctx.Set("username", "privacy-user")
			GetLogsSelfStat(ctx)
			assert.Equal(t, http.StatusOK, recorder.Code)
			var body struct {
				Success bool `json:"success"`
				Data    struct {
					Quota int `json:"quota"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &body))
			assert.True(t, body.Success)
			assert.Equal(t, 300, body.Data.Quota)
		})
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/log/stat?username=privacy-user&channel=2640", nil)
	GetLogsStat(ctx)
	var adminBody struct {
		Data struct {
			Quota int `json:"quota"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &adminBody))
	assert.Equal(t, 100, adminBody.Data.Quota)
}
