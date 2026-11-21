package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesWebSocketDispatchesEachTurnAndReturnsProtocolErrors(t *testing.T) {
	router := gin.New()
	var turns atomic.Int32
	requests := make(chan string, 2)
	router.POST("/v1/responses", func(c *gin.Context) {
		data, err := c.GetRawData()
		if err != nil {
			c.Status(400)
			return
		}
		requests <- string(data)
		turn := turns.Add(1)
		if c.GetHeader("Authorization") != "Bearer client-fixture" || relaycommon.ResponsesWebSocketSessionFromContext(c.Request.Context()) == nil {
			c.JSON(401, gin.H{"error": gin.H{"message": "unauthorized"}})
			return
		}
		if turn == 2 {
			c.JSON(403, gin.H{"error": gin.H{"code": "model_forbidden", "message": "model not allowed"}})
			return
		}
		c.Header("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(c.Writer, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_test\"}}\n\n")
		c.Writer.Flush()
	})
	router.GET("/v1/responses", func(c *gin.Context) { RelayResponsesWebSocket(c, router) })
	server := httptest.NewServer(router)
	defer server.Close()
	header := http.Header{"Authorization": []string{"Bearer client-fixture"}}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", header)
	require.NoError(t, err)
	defer conn.Close()
	for _, input := range []string{
		`{"type":"response.create","model":"gpt-test","input":[],"vendor_extension":{"keep":true}}`,
		`{"type":"response.create","model":"gpt-forbidden","input":[],"stream_id":"other"}`,
	} {
		require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(input)))
		_, data, err := conn.ReadMessage()
		require.NoError(t, err)
		assert.True(t, gjson.ValidBytes(data))
		if gjson.Get(input, "model").String() == "gpt-test" {
			assert.Equal(t, "response.completed", gjson.GetBytes(data, "type").String())
		} else {
			assert.Equal(t, "error", gjson.GetBytes(data, "type").String())
			assert.EqualValues(t, 403, gjson.GetBytes(data, "status").Int())
			assert.Equal(t, "other", gjson.GetBytes(data, "stream_id").String())
		}
	}
	first, second := <-requests, <-requests
	assert.True(t, gjson.Get(first, "stream").Bool())
	assert.False(t, gjson.Get(first, "type").Exists())
	assert.True(t, gjson.Get(first, "vendor_extension.keep").Bool())
	assert.Equal(t, "gpt-forbidden", gjson.Get(second, "model").String())
	assert.EqualValues(t, 2, turns.Load())
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"conversation.item.create","item":{"content":"not authorized through create"}}`)))
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, "error", gjson.GetBytes(data, "type").String())
	assert.EqualValues(t, 2, turns.Load(), "control frames must not bypass policy or create another generation")
}
