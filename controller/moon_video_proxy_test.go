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
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func installMoonHTTPTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })
	if client := service.GetHttpClient(); client != nil {
		previousClient := *client
		client.Transport = transport
		t.Cleanup(func() { *client = previousClient })
	}
}

type moonContentTransport struct {
	t      *testing.T
	method string
	status int
}

func (tr moonContentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(tr.t, "moon.sixai.cc", req.URL.Hostname())
	assert.Equal(tr.t, "/v1/videos/upstream-id/content", req.URL.Path)
	assert.Equal(tr.t, tr.method, req.Method)
	assert.Equal(tr.t, "bytes=0-3", req.Header.Get("Range"))
	assert.Equal(tr.t, "version-one", req.Header.Get("If-Range"))
	assert.Equal(tr.t, "Bearer selected-task-key", req.Header.Get("Authorization"))
	assert.Equal(tr.t, "Moon-API/1.0", req.Header.Get("User-Agent"))
	header := http.Header{"Content-Type": {"video/mp4"}, "Accept-Ranges": {"bytes"}, "Content-Range": {"bytes 0-3/100"}, "Content-Length": {"4"}}
	if tr.status == http.StatusRequestedRangeNotSatisfiable {
		header.Set("Content-Range", "bytes */100")
	}
	body := "clip"
	if tr.method == http.MethodHead {
		body = ""
	}
	return &http.Response{StatusCode: tr.status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func TestMoonVideoContentSupportsRangeAndHead(t *testing.T) {
	for _, tc := range []struct {
		method string
		status int
	}{
		{http.MethodGet, http.StatusPartialContent},
		{http.MethodHead, http.StatusPartialContent},
		{http.MethodGet, http.StatusRequestedRangeNotSatisfiable},
	} {
		t.Run(tc.method+http.StatusText(tc.status), func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			require.NoError(t, db.AutoMigrate(&model.Task{}, &model.Channel{}))
			priorDB, priorCache := model.DB, common.MemoryCacheEnabled
			fetch := system_setting.GetFetchSetting()
			priorFetch := *fetch
			model.DB, common.MemoryCacheEnabled = db, false
			fetch.EnableSSRFProtection = false
			installMoonHTTPTransport(t, moonContentTransport{t: t, method: tc.method, status: tc.status})
			t.Cleanup(func() {
				model.DB = priorDB
				common.MemoryCacheEnabled = priorCache
				*fetch = priorFetch
			})
			base := "https://moon.sixai.cc"
			require.NoError(t, db.Create(&model.Channel{Id: 2598, Type: constant.ChannelTypeOpenAI, BaseURL: &base, Key: "different-current-key"}).Error)
			require.NoError(t, db.Create(&model.Task{TaskID: "task_test", UserId: 46, ChannelId: 2598, Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{Key: "selected-task-key", UpstreamTaskID: "upstream-id"}}).Error)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(tc.method, "/v1/videos/task_test/content", nil)
			ctx.Request.Header.Set("Range", "bytes=0-3")
			ctx.Request.Header.Set("If-Range", "version-one")
			ctx.Set("id", 46)
			ctx.Params = gin.Params{{Key: "task_id", Value: "task_test"}}
			VideoProxy(ctx)
			assert.Equal(t, tc.status, recorder.Code)
			assert.Equal(t, "bytes", recorder.Header().Get("Accept-Ranges"))
			assert.Contains(t, recorder.Header().Get("Content-Range"), "100")
			if tc.method == http.MethodHead {
				assert.Empty(t, recorder.Body.String())
			}
		})
	}
}
