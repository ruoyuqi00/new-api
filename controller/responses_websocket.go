package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var responsesSocketSessions = struct {
	sync.Mutex
	users map[int]int
}{users: make(map[int]int)}

// RelayResponsesWebSocket keeps transport state while each create is dispatched
// through the normal authenticated Responses route with a new billing context.
func RelayResponsesWebSocket(c *gin.Context, pipeline http.Handler) {
	if !websocket.IsWebSocketUpgrade(c.Request) {
		c.JSON(http.StatusUpgradeRequired, gin.H{"error": gin.H{"type": "invalid_request_error", "message": "WebSocket upgrade required"}})
		return
	}
	userID := c.GetInt("id")
	responsesSocketSessions.Lock()
	if responsesSocketSessions.users[userID] >= 64 {
		responsesSocketSessions.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"error": gin.H{"message": "WebSocket connection limit reached"}})
		return
	}
	responsesSocketSessions.users[userID]++
	responsesSocketSessions.Unlock()
	defer func() {
		responsesSocketSessions.Lock()
		responsesSocketSessions.users[userID]--
		if responsesSocketSessions.users[userID] == 0 {
			delete(responsesSocketSessions.users, userID)
		}
		responsesSocketSessions.Unlock()
	}()
	upgrader := websocket.Upgrader{HandshakeTimeout: 20 * time.Second}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(relaycommon.ResponsesWebSocketMaxMessageBytes)
	sessionCtx, stopSession := context.WithTimeout(c.Request.Context(), time.Hour)
	defer stopSession()
	session := relaycommon.NewResponsesWebSocketSession(sessionCtx)
	defer session.Close()
	client := &responsesSocketClient{conn: conn}
	frames := make(chan []byte, 16)
	readerDone := make(chan struct{})
	var queuedBytes atomic.Int64
	var turnMu sync.Mutex
	var cancelTurn context.CancelFunc
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
	})
	go func() {
		defer close(readerDone)
		defer func() {
			turnMu.Lock()
			if cancelTurn != nil {
				cancelTurn()
			}
			turnMu.Unlock()
		}()
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		for {
			kind, frame, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
			if kind != websocket.TextMessage || !gjson.ValidBytes(frame) || !gjson.ParseBytes(frame).IsObject() {
				_ = client.protocolError(http.StatusBadRequest, "invalid_request_error", "Expected a JSON text event", "")
				continue
			}
			streamID := gjson.GetBytes(frame, "stream_id").String()
			switch gjson.GetBytes(frame, "type").String() {
			case "response.cancel":
				if err := session.WriteControlEvent(frame); err != nil {
					_ = client.protocolError(http.StatusBadRequest, "invalid_request_error", "No active response to cancel", streamID)
				}
				continue
			case "response.create":
			default:
				_ = client.protocolError(http.StatusBadRequest, "invalid_request_error", "Only response.create and response.cancel events are supported", streamID)
				continue
			}
			if queuedBytes.Add(int64(len(frame))) > relaycommon.ResponsesWebSocketMaxMessageBytes {
				queuedBytes.Add(-int64(len(frame)))
				_ = client.protocolError(http.StatusTooManyRequests, "rate_limit_error", "WebSocket request queue is full", streamID)
				continue
			}
			select {
			case frames <- frame:
			default:
				queuedBytes.Add(-int64(len(frame)))
				_ = client.protocolError(http.StatusTooManyRequests, "rate_limit_error", "WebSocket request queue is full", streamID)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					_ = conn.Close()
					return
				}
			case <-readerDone:
				return
			case <-sessionCtx.Done():
				_ = conn.Close()
				return
			}
		}
	}()
	lastModel := c.Query("model")
	for {
		select {
		case <-readerDone:
			return
		case <-sessionCtx.Done():
			return
		case frame := <-frames:
			queuedBytes.Add(-int64(len(frame)))
			model := gjson.GetBytes(frame, "model").String()
			if model == "" {
				model = lastModel
			}
			streamID := gjson.GetBytes(frame, "stream_id").String()
			if model == "" {
				_ = client.protocolError(http.StatusBadRequest, "invalid_request_error", "A model is required for the first response.create", streamID)
				continue
			}
			body, err := sjson.DeleteBytes(frame, "type")
			if err == nil {
				body, err = sjson.SetBytes(body, "model", model)
			}
			if err == nil {
				body, err = sjson.SetBytes(body, "stream", true)
			}
			if err == nil && !gjson.GetBytes(body, "input").Exists() {
				body, err = sjson.SetRawBytes(body, "input", []byte("[]"))
			}
			if err != nil {
				_ = client.protocolError(http.StatusBadRequest, "invalid_request_error", "Invalid response.create", streamID)
				continue
			}
			lastModel = model
			turnCtx, cancel := context.WithCancel(sessionCtx)
			turnMu.Lock()
			cancelTurn = cancel
			turnMu.Unlock()
			select {
			case <-readerDone:
				cancel()
				return
			default:
			}
			turnCtx = relaycommon.WithResponsesWebSocketSession(turnCtx, session)
			generate := gjson.GetBytes(frame, "generate")
			turnCtx = relaycommon.WithResponsesWebSocketWarmup(turnCtx, generate.Exists() && generate.Type == gjson.False)
			request := c.Request.Clone(turnCtx)
			request.Method = http.MethodPost
			request.URL.Path = "/v1/responses"
			request.RequestURI = request.URL.RequestURI()
			request.Header = c.Request.Header.Clone()
			for _, name := range []string{"Connection", "Upgrade", "Sec-WebSocket-Key", "Sec-WebSocket-Version", "Sec-WebSocket-Extensions", "Sec-WebSocket-Protocol", "Accept-Encoding", "Content-Length", "X-Request-Id"} {
				request.Header.Del(name)
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "text/event-stream")
			request.Body = io.NopCloser(bytes.NewReader(body))
			request.ContentLength = int64(len(body))
			writer := &responsesSocketWriter{client: client, header: make(http.Header), status: http.StatusOK, streamID: streamID, disconnected: readerDone}
			pipeline.ServeHTTP(writer, request)
			writer.finish()
			cancel()
			turnMu.Lock()
			cancelTurn = nil
			turnMu.Unlock()
		}
	}
}

type responsesSocketClient struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (client *responsesSocketClient) write(data []byte, streamID string) error {
	if streamID != "" && !gjson.GetBytes(data, "stream_id").Exists() {
		var err error
		data, err = sjson.SetBytes(data, "stream_id", streamID)
		if err != nil {
			return err
		}
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	_ = client.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return client.conn.WriteMessage(websocket.TextMessage, data)
}

func (client *responsesSocketClient) protocolError(status int, code, message, streamID string) error {
	data, err := common.Marshal(gin.H{"type": "error", "status": status, "error": gin.H{"type": code, "message": message}})
	if err != nil {
		return err
	}
	return client.write(data, streamID)
}

type responsesSocketWriter struct {
	client       *responsesSocketClient
	header       http.Header
	status       int
	streamID     string
	pending      []byte
	disconnected <-chan struct{}
}

func (w *responsesSocketWriter) Header() http.Header    { return w.header }
func (w *responsesSocketWriter) WriteHeader(status int) { w.status = status }

func (w *responsesSocketWriter) Write(data []byte) (int, error) {
	if len(w.pending)+len(data) > relaycommon.ResponsesWebSocketMaxMessageBytes {
		return 0, fmt.Errorf("Responses WebSocket event exceeds the message limit")
	}
	w.pending = append(w.pending, data...)
	if strings.Contains(w.header.Get("Content-Type"), "text/event-stream") {
		for {
			index := bytes.Index(w.pending, []byte("\n\n"))
			if index < 0 {
				break
			}
			frame := w.pending[:index]
			w.pending = w.pending[index+2:]
			for _, line := range bytes.Split(frame, []byte("\n")) {
				if !bytes.HasPrefix(line, []byte("data:")) {
					continue
				}
				payload := bytes.TrimSpace(line[5:])
				if bytes.Equal(payload, []byte("[DONE]")) || len(payload) == 0 {
					continue
				}
				if err := w.client.write(payload, w.streamID); err != nil {
					return 0, err
				}
			}
		}
	}
	return len(data), nil
}

func (w *responsesSocketWriter) Flush() {}

func (w *responsesSocketWriter) finish() {
	if w.status < http.StatusBadRequest || len(w.pending) == 0 {
		return
	}
	var payload map[string]any
	if common.Unmarshal(w.pending, &payload) != nil || payload["error"] == nil {
		_ = w.client.protocolError(w.status, "server_error", "The request could not be completed", w.streamID)
		return
	}
	payload["type"], payload["status"] = "error", w.status
	data, err := common.Marshal(payload)
	if err == nil {
		_ = w.client.write(data, w.streamID)
	}
}
