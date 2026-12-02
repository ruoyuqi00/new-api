package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type moonQuoteTransport struct{ t *testing.T }

func (transport moonQuoteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	assert.Equal(transport.t, "/v1/video/quote", request.URL.Path)
	assert.Equal(transport.t, http.MethodPost, request.Method)
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"mode":"per_second","seconds":5,"resolution":"768p","base_unit_price":0.08,"unit_price":0.072,"total_credits":0.36}`)), Request: request}, nil
}

func TestMoonVideoQuoteUsesSellPriceWithoutCreatingOrCharging(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.User{}, &model.Token{}))
	prior := model.DB
	model.DB = db
	installMoonHTTPTransport(t, moonQuoteTransport{t: t})
	t.Cleanup(func() { model.DB = prior })
	require.NoError(t, db.Create(&model.User{Id: 46, Username: "quote-test", Quota: 10000000}).Error)
	prices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"minimax-h3":0.06}`))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/video/quote", strings.NewReader(`{"model":"minimax-h3","prompt":"Sea","seconds":5,"size":"1376x768"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyUserId, 46)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "minimax-h3")
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://moon.sixai.cc")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	VideoQuote(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var data struct {
		UnitPrice     float64 `json:"unit_price"`
		TotalCredits  float64 `json:"total_credits"`
		ReservedQuota int     `json:"reserved_quota"`
	}
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &data))
	assert.InDelta(t, 0.096, data.UnitPrice, 0.000001)
	assert.InDelta(t, 0.48, data.TotalCredits, 0.000001)
	assert.Equal(t, 240000, data.ReservedQuota)
	assert.NotContains(t, rec.Body.String(), "pricing_group")
	assert.NotContains(t, rec.Body.String(), "discount")
	var user model.User
	require.NoError(t, db.First(&user, 46).Error)
	assert.Equal(t, 10000000, user.Quota)
	assert.Zero(t, user.UsedQuota)
	var count int64
	require.NoError(t, db.Model(&model.Task{}).Count(&count).Error)
	assert.Zero(t, count)
}
