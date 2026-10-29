package helper

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The trailing bytes cannot be read until the terminal callback completes.
// This models an upstream flushing its terminator before finishing HTTP.
type streamHTTPFinishBody struct {
	initial         []byte
	tail            []byte
	terminalHandled chan struct{}
	closed          chan struct{}
	closeOnce       sync.Once
	eofRead         atomic.Bool
	closedEarly     atomic.Bool
	tailBytes       atomic.Int64
}

func (b *streamHTTPFinishBody) Read(p []byte) (int, error) {
	if len(b.initial) > 0 {
		n := copy(p, b.initial)
		b.initial = b.initial[n:]
		return n, nil
	}
	select {
	case <-b.terminalHandled:
	case <-b.closed:
		return 0, io.ErrClosedPipe
	}
	if len(b.tail) > 0 {
		n := copy(p, b.tail)
		b.tail = b.tail[n:]
		b.tailBytes.Add(int64(n))
		return n, nil
	}
	b.eofRead.Store(true)
	return 0, io.EOF
}

func (b *streamHTTPFinishBody) Close() error {
	b.closeOnce.Do(func() {
		b.closedEarly.Store(!b.eofRead.Load())
		close(b.closed)
	})
	return nil
}

func TestStreamScannerHandlerCompletesHTTPBodyAfterTerminal(t *testing.T) {
	for _, handlerDone := range []bool{false, true} {
		name := "done_sentinel"
		if handlerDone {
			name = "protocol_terminal_event"
		}
		t.Run(name, func(t *testing.T) {
			configureStreamScannerRecoveryTest(t)
			c, _, info := setupStreamTest(t, nil)
			info.DisablePing = true
			info.EnableStreamRecovery()
			info.StartStreamRecoveryAttempt(c.Request.Context())
			info.MarkStreamAccepted()
			t.Cleanup(info.FinishStreamRecovery)
			body := &streamHTTPFinishBody{
				initial:         []byte("data: final\n\ndata: [DONE]\n\n"),
				tail:            []byte("\n: upstream finished bookkeeping\n\ndata: ignored_after_terminal\n\n"),
				terminalHandled: make(chan struct{}), closed: make(chan struct{}),
			}
			var handled []string
			streamScannerHandler(c, &http.Response{Body: body}, info, func(data string, sr *StreamResult) {
				handled = append(handled, data)
				info.MarkStreamTerminalUsage()
				if handlerDone {
					sr.Done()
				}
			}, streamScannerOptions{dataHandled: func() { close(body.terminalHandled) }})

			assert.False(t, body.closedEarly.Load(), "protocol completion must allow the upstream HTTP response to finish normally")
			assert.True(t, body.eofRead.Load())
			assert.Equal(t, "eof", info.StreamStatus.HTTPFinish)
			assert.Equal(t, []string{"final"}, handled, "tail bytes must not become new output or overwrite usage")
			assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
			assert.Equal(t, relaycommon.StreamUsageStateExact, info.GetStreamRecoverySnapshot().UsageState)
		})
	}
}

func TestStreamScannerHandlerBoundsHTTPFinishingBytes(t *testing.T) {
	configureStreamScannerRecoveryTest(t)
	c, _, info := setupStreamTest(t, nil)
	info.DisablePing = true
	info.EnableStreamRecovery()
	info.StartStreamRecoveryAttempt(c.Request.Context())
	info.MarkStreamAccepted()
	t.Cleanup(info.FinishStreamRecovery)
	body := &streamHTTPFinishBody{
		initial:         []byte("data: final\n\ndata: [DONE]\n\n"),
		tail:            []byte(strings.Repeat(": ignored\n", 200000)),
		terminalHandled: make(chan struct{}), closed: make(chan struct{}),
	}
	streamScannerHandler(c, &http.Response{Body: body}, info, func(data string, _ *StreamResult) {
		require.Equal(t, "final", data)
		info.MarkStreamTerminalUsage()
	}, streamScannerOptions{dataHandled: func() { close(body.terminalHandled) }})
	assert.LessOrEqual(t, body.tailBytes.Load(), int64(128<<10))
	assert.True(t, body.closedEarly.Load(), "an excessive tail must be closed rather than consumed without a limit")
	assert.Equal(t, "size_limit", info.StreamStatus.HTTPFinish)
	assert.Equal(t, relaycommon.StreamUsageStateExact, info.GetStreamRecoverySnapshot().UsageState)
}

func TestStreamRecoveryFinalUsageAfterDisconnectLeavesTransportTimeToFinish(t *testing.T) {
	configureStreamScannerRecoveryTest(t)
	c, _, info := setupStreamTest(t, nil)
	info.EnableStreamRecovery()
	upstream := info.StartStreamRecoveryAttempt(c.Request.Context())
	info.MarkStreamAccepted()
	t.Cleanup(info.FinishStreamRecovery)
	require.True(t, info.TryDetachStream())
	info.MarkStreamTerminalUsage()
	assert.NoError(t, upstream.Err(), "final usage is saved, but closing HTTP early can still produce client_gone upstream")
	info.FinishStreamRecovery()
	assert.ErrorIs(t, upstream.Err(), context.Canceled)
}

func TestStreamScannerHandlerBoundsHTTPFinishingTime(t *testing.T) {
	configureStreamScannerRecoveryTest(t)
	c, _, info := setupStreamTest(t, nil)
	info.DisablePing = true
	info.EnableStreamRecovery()
	info.StartStreamRecoveryAttempt(c.Request.Context())
	info.MarkStreamAccepted()
	t.Cleanup(info.FinishStreamRecovery)
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
	terminalHandled := make(chan struct{})
	timeout := make(chan time.Time, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		streamScannerHandler(c, &http.Response{Body: reader}, info, func(_ string, sr *StreamResult) {
			info.MarkStreamTerminalUsage()
			sr.Done()
		}, streamScannerOptions{
			terminalTimeoutDone: timeout,
			dataHandled:         func() { close(terminalHandled) },
		})
	}()
	_, err := io.WriteString(writer, "data: terminal\n\n")
	require.NoError(t, err)
	waitStreamScannerSignal(t, terminalHandled, "terminal was not handled")
	select {
	case <-done:
		t.Fatal("closed upstream without waiting for HTTP completion")
	default:
	}
	timeout <- time.Time{}
	waitStreamScannerSignal(t, done, "stalled HTTP completion did not respect the finish deadline")
	_, err = writer.Write([]byte("late"))
	assert.ErrorIs(t, err, io.ErrClosedPipe)
	assert.Equal(t, relaycommon.StreamUsageStateExact, info.GetStreamRecoverySnapshot().UsageState)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	assert.Equal(t, "timeout", info.StreamStatus.HTTPFinish)
}
