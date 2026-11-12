package xai

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	projectconstant "github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestXAIResponsesUsesBilledToolUsageJSONAndSSE(t *testing.T) {
	previous := projectconstant.StreamingTimeout
	projectconstant.StreamingTimeout = 30
	t.Cleanup(func() { projectconstant.StreamingTimeout = previous })
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "grok-test", RelayMode: relayconstant.RelayModeResponses, RelayFormat: types.RelayFormatOpenAIResponses, IsStream: stream, DisablePing: true,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelType: projectconstant.ChannelTypeXai, UpstreamModelName: "grok-test"}}
			adaptor := &Adaptor{}
			adaptor.Init(info)
			output := `{"type":"web_search_call","id":"ws_1","status":"completed"}`
			response := `{"id":"resp_1","model":"grok-test","status":"completed","output":[` + output + `],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3,"server_side_tool_usage_details":{"web_search_calls":0,"x_posts_fetched":7,"x_users_fetched":2,"num_sources_used":100}}}`
			body := response
			if stream {
				body = "data: {\"type\":\"response.output_item.done\",\"item\":" + output + "}\n\n" +
					"data: {\"type\":\"response.completed\",\"response\":" + response + "}\n\ndata: [DONE]\n\n"
			}
			_, relayErr := adaptor.DoResponse(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, info)
			require.Nil(t, relayErr)
			require.NotNil(t, info.ResponsesUsageInfo)
			for key, want := range map[string]int{"web_search": 0, "web_search_preview": 0, "x_search_posts": 7, "x_search_profiles": 2} {
				require.NotNil(t, info.BuiltInTools[key], key)
				assert.Equal(t, want, info.BuiltInTools[key].CallCount, key)
			}
			assert.Nil(t, info.BuiltInTools["num_sources_used"])
		})
	}
}
