package common

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesWebSocketRetainsOneUpstreamAndPreservesEachTurn(t *testing.T) {
	var connections atomic.Int32
	observed := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer upstream-fixture" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		connections.Add(1)
		for _, response := range []string{
			`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-test","usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`,
			`{"type":"response.completed","response":{"id":"resp_2","model":"gpt-test","usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`,
		} {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			observed <- string(payload)
			if conn.WriteMessage(websocket.TextMessage, []byte(response)) != nil {
				return
			}
			// The provider may repeat a terminal event. It must not become
			// the next turn's response or another settlement.
			if conn.WriteMessage(websocket.TextMessage, []byte(response)) != nil {
				return
			}
		}
	}))
	defer server.Close()
	session := NewResponsesWebSocketSession(context.Background())
	defer session.Close()
	for index, body := range []string{
		`{"model":"gpt-test","input":[],"stream":true,"vendor_extension":{"keep":true}}`,
		`{"model":"gpt-test","input":[],"stream":true,"previous_response_id":"resp_1","stream_id":"main"}`,
	} {
		request := httptest.NewRequest(http.MethodPost, server.URL+"/v1/responses", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer upstream-fixture")
		response, err := session.RoundTrip(request, 2737, "")
		require.NoError(t, err)
		payload, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
		assert.Equal(t, 1, strings.Count(string(payload), `"type":"response.completed"`))
		if index == 0 {
			assert.Contains(t, string(payload), `"id":"resp_1"`)
		} else {
			assert.Contains(t, string(payload), `"id":"resp_2"`)
		}
		frame := <-observed
		assert.Equal(t, "response.create", gjson.Get(frame, "type").String())
		assert.False(t, gjson.Get(frame, "stream").Exists())
		if index == 0 {
			assert.True(t, gjson.Get(frame, "vendor_extension.keep").Bool())
		} else {
			assert.Equal(t, "resp_1", gjson.Get(frame, "previous_response_id").String())
			assert.Equal(t, "main", gjson.Get(frame, "stream_id").String())
		}
	}
	assert.EqualValues(t, 1, connections.Load())
	assert.Equal(t, 2737, session.PinnedChannelID())
	request := httptest.NewRequest(http.MethodPost, server.URL+"/v1/responses", strings.NewReader(`{"model":"gpt-test"}`))
	_, err := session.RoundTrip(request, 99, "")
	assert.Error(t, err, "a stateful socket must never switch upstream channels")
}
