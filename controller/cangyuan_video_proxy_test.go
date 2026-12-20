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
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type cangyuanContentTransport struct{ t *testing.T }

func (tr cangyuanContentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(tr.t, "https://1.1.1.1/internal-video.mp4?signature=private", req.URL.String())
	assert.Empty(tr.t, req.Header.Get("Authorization"))
	assert.Equal(tr.t, "bytes=0-3", req.Header.Get("Range"))
	return &http.Response{
		StatusCode: http.StatusPartialContent,
		Header: http.Header{
			"Content-Type":        {"video/mp4"},
			"Content-Range":       {"bytes 0-3/100"},
			"Content-Disposition": {"attachment; filename=provider-name.mp4"},
			"X-Upstream-Trace":    {"provider-id"},
		},
		Body:    io.NopCloser(strings.NewReader("clip")),
		Request: req,
	}, nil
}

func TestCangyuanVideoProxyDoesNotPublishProviderHeaders(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.Channel{}))
	priorDB, priorCache := model.DB, common.MemoryCacheEnabled
	fetch := system_setting.GetFetchSetting()
	priorFetch := *fetch
	model.DB, common.MemoryCacheEnabled = db, false
	fetch.AllowedPorts = []string{"443"}
	fetch.DomainFilterMode, fetch.IpFilterMode = false, false
	fetch.DomainList, fetch.IpList = nil, nil
	installMoonHTTPTransport(t, cangyuanContentTransport{t: t})
	t.Cleanup(func() {
		model.DB, common.MemoryCacheEnabled = priorDB, priorCache
		*fetch = priorFetch
	})
	base := "https://direct-api.cangyuansuanli.cn"
	require.NoError(t, db.Create(&model.Channel{Id: 2747, Type: constant.ChannelTypeSora, BaseURL: &base, Key: "private-key"}).Error)
	task := &model.Task{
		TaskID: "task_public", UserId: 42, ChannelId: 2747, Status: model.TaskStatusSuccess,
		PrivateData: model.TaskPrivateData{CangyuanVideo: true, ResultURL: "https://1.1.1.1/internal-video.mp4?signature=private"},
	}
	require.NoError(t, db.Create(task).Error)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/task_public/content", nil)
	ctx.Request.Header.Set("Range", "bytes=0-3")
	ctx.Request.Header.Set("Authorization", "Bearer customer-key")
	ctx.Set("id", 42)
	ctx.Params = gin.Params{{Key: "task_id", Value: "task_public"}}
	VideoProxy(ctx)
	require.Equal(t, http.StatusPartialContent, recorder.Code, recorder.Body.String())
	assert.Equal(t, "clip", recorder.Body.String())
	assert.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
	assert.Empty(t, recorder.Header().Get("Content-Disposition"))
	assert.Empty(t, recorder.Header().Get("X-Upstream-Trace"))
}
