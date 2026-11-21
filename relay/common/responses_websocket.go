package common

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type responsesSocketContextKey struct{}
type responsesSocketWarmupKey struct{}

const ResponsesWebSocketMaxMessageBytes = 64 << 20

// ResponsesWebSocketSession owns one upstream account connection. Each turn
// gets a fresh HTTP-shaped body so the existing policy and billing path runs.
type ResponsesWebSocketSession struct {
	ctx       context.Context
	mu        sync.Mutex
	writeMu   sync.Mutex
	conn      *websocket.Conn
	channelID int
	endpoint  string
	active    *responsesSocketBody
	seen      map[string]bool
	closed    chan struct{}
	closeOnce sync.Once
}

type responsesSocketBody struct {
	session  *ResponsesWebSocketSession
	frames   chan []byte
	pending  []byte
	terminal bool
}

func NewResponsesWebSocketSession(ctx context.Context) *ResponsesWebSocketSession {
	return &ResponsesWebSocketSession{ctx: ctx, seen: make(map[string]bool), closed: make(chan struct{})}
}

func WithResponsesWebSocketSession(ctx context.Context, session *ResponsesWebSocketSession) context.Context {
	return context.WithValue(ctx, responsesSocketContextKey{}, session)
}

func ResponsesWebSocketSessionFromContext(ctx context.Context) *ResponsesWebSocketSession {
	session, _ := ctx.Value(responsesSocketContextKey{}).(*ResponsesWebSocketSession)
	return session
}

func (s *ResponsesWebSocketSession) PinnedChannelID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.channelID
}

func (s *ResponsesWebSocketSession) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		if conn != nil {
			_ = conn.Close()
		}
	})
	return nil
}

func (s *ResponsesWebSocketSession) WriteControlEvent(data []byte) error {
	s.mu.Lock()
	conn := s.conn
	active := s.active != nil
	s.mu.Unlock()
	if conn == nil || !active || gjson.GetBytes(data, "type").String() != "response.cancel" {
		return errors.New("no active response to cancel")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return conn.WriteMessage(websocket.TextMessage, data)
}

func (s *ResponsesWebSocketSession) RoundTrip(request *http.Request, channelID int, proxy string) (*http.Response, error) {
	data, err := io.ReadAll(io.LimitReader(request.Body, ResponsesWebSocketMaxMessageBytes+1))
	if err != nil || len(data) > ResponsesWebSocketMaxMessageBytes || !gjson.ValidBytes(data) {
		return nil, errors.New("invalid Responses WebSocket request")
	}
	data, err = sjson.SetBytes(data, "type", "response.create")
	if err == nil {
		data, err = sjson.DeleteBytes(data, "stream")
	}
	if err == nil {
		data, err = sjson.DeleteBytes(data, "background")
	}
	if err != nil {
		return nil, errors.New("invalid Responses WebSocket request")
	}
	endpoint := *request.URL
	switch endpoint.Scheme {
	case "https":
		endpoint.Scheme = "wss"
	case "http":
		endpoint.Scheme = "ws"
	default:
		return nil, errors.New("invalid Responses WebSocket upstream scheme")
	}
	s.mu.Lock()
	select {
	case <-s.closed:
		s.mu.Unlock()
		return nil, errors.New("Responses WebSocket session closed; reconnect")
	default:
	}
	if s.active != nil || s.channelID != 0 && (s.channelID != channelID || s.endpoint != endpoint.String()) {
		s.mu.Unlock()
		return nil, errors.New("Responses WebSocket session cannot change upstream; reconnect")
	}
	if s.conn == nil {
		dialer := *websocket.DefaultDialer
		dialer.HandshakeTimeout = 20 * time.Second
		if proxy != "" {
			proxyURL, parseErr := url.Parse(proxy)
			if parseErr != nil {
				s.mu.Unlock()
				return nil, errors.New("invalid channel proxy")
			}
			dialer.Proxy = http.ProxyURL(proxyURL)
		}
		headers := request.Header.Clone()
		for _, name := range []string{"Connection", "Upgrade", "Sec-WebSocket-Key", "Sec-WebSocket-Version", "Sec-WebSocket-Extensions", "Sec-WebSocket-Protocol", "Content-Length", "Content-Type", "Accept-Encoding"} {
			headers.Del(name)
		}
		conn, response, dialErr := dialer.DialContext(request.Context(), endpoint.String(), headers)
		if dialErr != nil {
			if response != nil && response.Body != nil {
				_ = response.Body.Close()
			}
			s.mu.Unlock()
			return nil, errors.New("Responses WebSocket upstream handshake failed")
		}
		conn.SetReadLimit(ResponsesWebSocketMaxMessageBytes)
		s.conn, s.channelID, s.endpoint = conn, channelID, endpoint.String()
		go s.readUpstream(conn)
		go s.keepAlive(conn)
	}
	body := &responsesSocketBody{session: s, frames: make(chan []byte, 32)}
	s.active = body
	conn := s.conn
	s.mu.Unlock()
	s.writeMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	err = conn.WriteMessage(websocket.TextMessage, data)
	s.writeMu.Unlock()
	if err != nil {
		_ = s.Close()
		return nil, errors.New("Responses WebSocket upstream write failed; request will not be replayed")
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: body, ContentLength: -1, Request: request}, nil
}

func (s *ResponsesWebSocketSession) readUpstream(conn *websocket.Conn) {
	defer s.Close()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(15 * time.Minute))
		kind, data, err := conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage || !gjson.ValidBytes(data) {
			return
		}
		event := gjson.GetBytes(data, "type").String()
		id := gjson.GetBytes(data, "response.id").String()
		if id == "" {
			id = gjson.GetBytes(data, "response_id").String()
		}
		terminal := responsesSocketTerminal(event)
		s.mu.Lock()
		body := s.active
		duplicate := id != "" && s.seen[id]
		if terminal && id != "" && !duplicate {
			// Bound memory on long-lived connections while retaining the most
			// recent terminal IDs (the only ones a provider can still repeat).
			if len(s.seen) >= 1024 {
				clear(s.seen)
			}
			s.seen[id] = true
		}
		s.mu.Unlock()
		if body == nil || duplicate {
			continue
		}
		select {
		case body.frames <- data:
		case <-s.closed:
			return
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *ResponsesWebSocketSession) keepAlive(conn *websocket.Conn) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				_ = s.Close()
				return
			}
		case <-s.closed:
			return
		case <-s.ctx.Done():
			_ = s.Close()
			return
		}
	}
}

func responsesSocketTerminal(event string) bool {
	return event == "response.completed" || event == "response.done" || event == "response.incomplete" || event == "response.failed" || event == "response.cancelled" || event == "error"
}

func (b *responsesSocketBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(b.pending) == 0 && b.terminal {
		return 0, io.EOF
	}
	if len(b.pending) == 0 {
		var frame []byte
		select {
		case frame = <-b.frames:
		default:
			select {
			case frame = <-b.frames:
			case <-b.session.closed:
				return 0, io.ErrUnexpectedEOF
			case <-b.session.ctx.Done():
				return 0, b.session.ctx.Err()
			}
		}
		b.terminal = responsesSocketTerminal(gjson.GetBytes(frame, "type").String())
		b.pending = append(append([]byte("data: "), frame...), '\n', '\n')
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}

func (b *responsesSocketBody) Close() error {
	b.session.mu.Lock()
	if b.session.active == b {
		b.session.active = nil
	}
	b.session.mu.Unlock()
	if !b.terminal {
		return b.session.Close()
	}
	return nil
}

// ResponsesWebSocketWarmup reports the explicit no-generation request. It is
// still authorized and pre-consumed; only a confirmed empty terminal refunds it.
func ResponsesWebSocketWarmup(request *http.Request) bool {
	warmup, _ := request.Context().Value(responsesSocketWarmupKey{}).(bool)
	return ResponsesWebSocketSessionFromContext(request.Context()) != nil && warmup
}

func WithResponsesWebSocketWarmup(ctx context.Context, warmup bool) context.Context {
	return context.WithValue(ctx, responsesSocketWarmupKey{}, warmup)
}
