package relay_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayCapturePathsDoNotLogPayloadSentinels(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Dir(filepath.Dir(file))
	paths := []string{
		"relay/channel/claude/relay-claude.go",
		"relay/channel/ali/image.go",
		"relay/channel/jimeng/sign.go",
		"relay/channel/openai/relay-openai.go",
		"relay/channel/api_request.go",
		"relay/channel/gemini/relay-gemini.go",
		"relay/channel/task/doubao/adaptor.go",
		"relay/channel/task/hailuo/adaptor.go",
		"relay/channel/task/xai/adaptor.go",
		"relay/channel/task/ali/adaptor.go",
		"relay/channel/task/jimeng/adaptor.go",
		"relay/channel/task/sora/adaptor.go",
		"relay/channel/task/vidu/adaptor.go",
		"controller/task_video.go",
		"controller/midjourney.go",
		"relay/channel/aws/dto.go",
	}
	for _, relative := range paths {
		body, err := os.ReadFile(filepath.Join(root, relative))
		require.NoError(t, err, relative)
		sentinels := []string{
			"request" + "Body:",
			"text request " + "body:",
			"response " + "body:",
			"stream scanner " + "data:",
			"fullRequest" + "URL:",
			"lastStream" + "Data:",
			"body: " + "%s",
			"Log" + "Json",
		}
		for _, sentinel := range sentinels {
			require.NotContains(t, string(body), sentinel, "%s contains %q", relative, sentinel)
		}
	}
}
