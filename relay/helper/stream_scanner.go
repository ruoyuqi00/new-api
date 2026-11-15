package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/pkg/groupavailability"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"

	"github.com/gin-gonic/gin"
)

const (
	InitialScannerBufferSize    = 64 << 10
	DefaultMaxScannerBufferSize = 128 << 20
	DefaultPingInterval         = 10 * time.Second
	streamWriteTimeout          = 30 * time.Second
	streamHTTPFinishMaxBytes    = 64 << 10
	eventStreamHeadersCopiedKey = "event_stream_upstream_headers_copied"
)

func getScannerBufferSize() int {
	if constant.StreamScannerMaxBufferMB > 0 {
		return constant.StreamScannerMaxBufferMB << 20
	}
	return DefaultMaxScannerBufferSize
}

func NewStreamScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, InitialScannerBufferSize), getScannerBufferSize())
	return scanner
}

var errStreamDrainLimit = errors.New("stream drain byte limit reached")
var errStreamHTTPFinishLimit = errors.New("stream HTTP finish byte limit reached")

type streamDrainReader struct {
	reader    io.Reader
	info      *relaycommon.RelayInfo
	exhausted bool
	terminal  *atomic.Bool
	tailBytes int64
}

func (r *streamDrainReader) Read(p []byte) (int, error) {
	if r.exhausted {
		return 0, errStreamDrainLimit
	}
	if len(p) == 0 {
		return 0, nil
	}
	// Bound a read that was already in flight when the terminal was handled.
	if r.terminal != nil {
		if len(p) > streamHTTPFinishMaxBytes {
			p = p[:streamHTTPFinishMaxBytes]
		}
		if r.terminal.Load() {
			remaining := int64(streamHTTPFinishMaxBytes) - r.tailBytes
			if remaining <= 0 {
				return 0, errStreamHTTPFinishLimit
			}
			if int64(len(p)) > remaining {
				p = p[:int(remaining)]
			}
			n, err := r.reader.Read(p)
			r.tailBytes += int64(n)
			return n, err
		}
	}

	snapshot := r.info.GetStreamRecoverySnapshot()
	if !snapshot.Enabled {
		return r.reader.Read(p)
	}
	limit := int64(math.MaxInt64)
	maxBytesMB := constant.StreamUsageDrainMaxBytesMB
	if maxBytesMB <= 0 {
		maxBytesMB = 32
	}
	if int64(maxBytesMB) <= math.MaxInt64/(1024*1024) {
		limit = int64(maxBytesMB) * 1024 * 1024
	}

	detachedBeforeRead := snapshot.Detached
	remaining := limit
	if detachedBeforeRead {
		remaining -= snapshot.DrainedBytes
		if remaining <= 0 {
			r.exhausted = true
			return 0, errStreamDrainLimit
		}
	}
	// Eligible connected reads are also capped so a detach that occurs while
	// the underlying Read is blocked cannot consume more than a fresh budget.
	if int64(len(p)) > remaining {
		p = p[:int(remaining)]
	}

	n, err := r.reader.Read(p)
	if n <= 0 || (!detachedBeforeRead && !r.info.IsStreamDetached()) {
		return n, err
	}
	if !r.info.AddDrainedStreamBytes(int64(n)) {
		if r.info.GetStreamRecoverySnapshot().DrainResult == relaycommon.StreamDrainResultSizeLimit {
			r.exhausted = true
			return n, errStreamDrainLimit
		}
		return n, err
	}
	if r.info.GetStreamRecoverySnapshot().DrainedBytes < limit {
		return n, err
	}

	// No additional byte is read to distinguish exact exhaustion from an EOF.
	// The request goroutine adjudicates size_limit after buffered events drain.
	r.exhausted = true
	return n, errStreamDrainLimit
}

type streamWriteTryLocker interface {
	TryLock() bool
	Unlock()
}

func tryWriteStreamPing(writeMutex streamWriteTryLocker, pendingData *atomic.Int64, write func() error) (bool, error) {
	if pendingData.Load() > 0 || !writeMutex.TryLock() {
		return false, nil
	}
	defer writeMutex.Unlock()
	if pendingData.Load() > 0 {
		return false, nil
	}
	return true, write()
}

func handleStreamPingError(c *gin.Context, info *relaycommon.RelayInfo, err error) bool {
	if requestContextDone(c) {
		return false
	}
	info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPingFail, err)
	return true
}

func copyCodexSSEHeaders(c *gin.Context, resp *http.Response) {
	if c == nil || c.Writer == nil || resp == nil {
		return
	}
	for _, name := range []string{"X-Reasoning-Included", "X-Codex-Turn-State"} {
		values := resp.Header.Values(name)
		if !service.ShouldCopyUpstreamHeader(c, name, values) {
			continue
		}
		for _, value := range values {
			if value != "" {
				c.Writer.Header().Add(name, value)
			}
		}
	}
}

func PrepareEventStreamHeaders(c *gin.Context, resp *http.Response) {
	if c == nil || c.Writer == nil {
		return
	}
	if resp != nil {
		if _, exists := c.Get(eventStreamHeadersCopiedKey); !exists {
			c.Set(eventStreamHeadersCopiedKey, true)
			copyCodexSSEHeaders(c, resp)
		}
	}
	SetEventStreamHeaders(c)
}

type streamScannerOptions struct {
	pingTicks             <-chan time.Time
	firstTokenTimeoutDone <-chan time.Time
	writePing             func(*gin.Context) error
	pingTickDone          func()
	dataQueued            func(string)
	dataHandled           func()
	cleanupDone           func(int64)
	terminalTimeoutDone   <-chan time.Time
}

// ShouldEnableStreamPing applies the global setting and the scoped Codex keepalive.
func ShouldEnableStreamPing(info *relaycommon.RelayInfo, settings *operation_setting.GeneralSetting, customTicks <-chan time.Time) bool {
	if info != nil && info.DisablePing {
		return false
	}
	return customTicks != nil || settings != nil && settings.PingIntervalEnabled || info != nil && info.CodexRemoteCompaction
}

// StreamPingInterval uses ten-second keepalives for Codex remote compaction.
func StreamPingInterval(info *relaycommon.RelayInfo, settings *operation_setting.GeneralSetting) time.Duration {
	if info != nil && info.CodexRemoteCompaction {
		return DefaultPingInterval
	}
	if settings != nil {
		if interval := time.Duration(settings.PingIntervalSeconds) * time.Second; interval > 0 {
			return interval
		}
	}
	return DefaultPingInterval
}

func ExtendWriteDeadline(c *gin.Context) {
	if c == nil || c.Writer == nil {
		return
	}
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(streamWriteTimeout))
}

func StreamScannerHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, dataHandler func(data string, sr *StreamResult)) {
	streamScannerHandler(c, resp, info, dataHandler, streamScannerOptions{})
}

func firstTokenTimeoutEnabled(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	if groupavailability.IsTextRequestPath(info.RequestURLPath) {
		return true
	}
	path := strings.TrimSuffix(strings.SplitN(info.RequestURLPath, "?", 2)[0], "/")
	if strings.HasPrefix(path, "/v1/images") ||
		strings.HasPrefix(path, "/v1/audio") ||
		strings.HasPrefix(path, "/v1/videos") {
		return false
	}
	return info.RelayFormat == types.RelayFormatClaude ||
		info.GetFinalRequestRelayFormat() == types.RelayFormatClaude
}

func streamScannerHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, dataHandler func(data string, sr *StreamResult), options streamScannerOptions) {
	if resp == nil || dataHandler == nil {
		return
	}

	info.StreamStatus = relaycommon.NewStreamStatus()

	ctx, cancel := context.WithCancel(context.Background())
	streamingTimeout := time.Duration(constant.StreamingTimeout) * time.Second
	firstTokenTimeoutDone := options.firstTokenTimeoutDone
	var firstTokenTimer *time.Timer
	if firstTokenTimeoutDone == nil && firstTokenTimeoutEnabled(info) && constant.StreamFirstTokenTimeoutSeconds > 0 {
		firstTokenTimer = time.NewTimer(time.Duration(constant.StreamFirstTokenTimeoutSeconds) * time.Second)
		firstTokenTimeoutDone = firstTokenTimer.C
	} else if !firstTokenTimeoutEnabled(info) {
		firstTokenTimeoutDone = nil
	}

	var (
		stopChan             = make(chan bool, 3)
		terminalReady        = make(chan struct{})
		terminalSeen         atomic.Bool
		terminalOnce         sync.Once
		detachReady          = make(chan struct{})
		pingErrors           = make(chan error, 1)
		drainReader          = &streamDrainReader{reader: resp.Body, info: info, terminal: &terminalSeen}
		scanner              = NewStreamScanner(drainReader)
		ticker               = time.NewTicker(streamingTimeout)
		pingTicker           *time.Ticker
		writeMutex           sync.Mutex
		pendingData          atomic.Int64 // transient priority hint, not stream state
		firstContentReceived atomic.Bool
		firstContentReady    = make(chan struct{})
		firstContentOnce     sync.Once
		drainLimit           atomic.Bool
		scannerReadErr       error
		scannerEOF           bool
		httpFinishTimedOut   bool
		wg                   sync.WaitGroup
		cleanupOnce          sync.Once
		stopOnce             sync.Once
		terminalTimer        *time.Timer
	)

	stop := func() {
		stopOnce.Do(func() {
			close(stopChan)
		})
	}
	finishProtocol := func() {
		terminalOnce.Do(func() {
			terminalSeen.Store(true)
			close(terminalReady)
		})
	}

	generalSettings := operation_setting.GetGeneralSetting()
	pingTicks := options.pingTicks
	pingEnabled := ShouldEnableStreamPing(info, generalSettings, pingTicks)
	pingInterval := StreamPingInterval(info, generalSettings)
	if pingEnabled && pingTicks == nil {
		pingTicker = time.NewTicker(pingInterval)
		pingTicks = pingTicker.C
	}
	writePing := options.writePing
	if writePing == nil {
		writePing = PingData
	}

	logger.LogDebug(c, "relay timeout seconds: %d", common.RelayTimeout)
	logger.LogDebug(c, "relay max idle conns: %d", common.RelayMaxIdleConns)
	logger.LogDebug(c, "relay max idle conns per host: %d", common.RelayMaxIdleConnsPerHost)
	logger.LogDebug(c, "streaming timeout seconds: %d", int64(streamingTimeout.Seconds()))
	logger.LogDebug(c, "ping interval seconds: %d", int64(pingInterval.Seconds()))

	cleanup := func() {
		cleanupOnce.Do(func() {
			cancel()
			stop()
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			ticker.Stop()
			if firstTokenTimer != nil {
				firstTokenTimer.Stop()
			}
			if pingTicker != nil {
				pingTicker.Stop()
			}
			if terminalTimer != nil {
				terminalTimer.Stop()
			}
			wg.Wait()
			pendingData.Store(0)
			if options.cleanupDone != nil {
				options.cleanupDone(pendingData.Load())
			}
		})
	}
	// Do not return the gin.Context to Gin's pool until all stream goroutines
	// have stopped using it.
	defer cleanup()

	scanner.Split(bufio.ScanLines)
	if info.DeferStreamResponseHeaders {
		SetEventStreamHeaders(c)
	} else {
		PrepareEventStreamHeaders(c, resp)
	}

	ctx = context.WithValue(ctx, "stop_chan", stopChan)

	if pingEnabled && pingTicks != nil {
		wg.Add(1)
		gopool.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					logger.LogError(c, fmt.Sprintf("ping goroutine panic: %v", r))
					info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("ping panic: %v", r))
					stop()
				}
				logger.LogDebug(c, "ping goroutine exited")
				wg.Done()
			}()

			pingTimeout := time.NewTimer(30 * time.Minute)
			defer pingTimeout.Stop()

			for {
				select {
				case <-pingTicks:
					if requestContextDone(c) || info.IsStreamDetached() || terminalSeen.Load() {
						return
					}
					stopped := false
					wrote, err := tryWriteStreamPing(&writeMutex, &pendingData, func() error {
						select {
						case <-stopChan:
							stopped = true
							return nil
						case <-ctx.Done():
							stopped = true
							return nil
						case <-terminalReady:
							stopped = true
							return nil
						default:
						}
						ExtendWriteDeadline(c)
						if info.BeforeStreamPing != nil {
							if err := info.BeforeStreamPing(); err != nil {
								return err
							}
						}
						return writePing(c)
					})
					if options.pingTickDone != nil {
						options.pingTickDone()
					}
					if stopped {
						return
					}
					if !wrote {
						continue
					}
					if err != nil {
						select {
						case pingErrors <- err:
						default:
						}
						return
					}
					logger.LogDebug(c, "ping data sent")
				case <-ctx.Done():
					return
				case <-stopChan:
					return
				case <-c.Request.Context().Done():
					return
				case <-pingTimeout.C:
					logger.LogError(c, "ping goroutine max duration reached")
					return
				}
			}
		})
	}

	dataChan := make(chan string, 10)

	wg.Add(1)
	gopool.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				logger.LogError(c, fmt.Sprintf("data handler goroutine panic: %v", r))
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("handler panic: %v", r))
			}
			stop()
			wg.Done()
		}()

		sr := newStreamResult(info.StreamStatus)
		handlerCompleted := false
		for data := range dataChan {
			if handlerCompleted {
				pendingData.Add(-1)
				continue
			}
			sr.reset()
			func() {
				defer pendingData.Add(-1)
				writeMutex.Lock()
				defer writeMutex.Unlock()
				ExtendWriteDeadline(c)
				dataHandler(data, sr)
				if sr.done {
					finishProtocol()
					handlerCompleted = true
				} else if sr.IsStopped() {
					// Publish the stop while holding the same lock as keepalive
					// writes so a ready ping cannot commit a failed attempt.
					stop()
				}
			}()
			if options.dataHandled != nil {
				options.dataHandled()
			}
			if sr.IsStopped() && !sr.done {
				return
			}
		}
	})

	wg.Add(1)
	common.RelayCtxGo(ctx, func() {
		defer func() {
			if errors.Is(scanner.Err(), errStreamDrainLimit) {
				drainLimit.Store(true)
			}
			close(dataChan)
			if r := recover(); r != nil {
				logger.LogError(c, fmt.Sprintf("scanner goroutine panic: %v", r))
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("scanner panic: %v", r))
			}
			stop()
			logger.LogDebug(c, "scanner goroutine exited")
			wg.Done()
		}()

		for scanner.Scan() {
			select {
			case <-stopChan:
				return
			case <-ctx.Done():
				return
			default:
			}
			if terminalSeen.Load() {
				continue
			}
			select {
			case <-c.Request.Context().Done():
				select {
				case <-detachReady:
				case <-ctx.Done():
					return
				case <-stopChan:
					return
				}
			default:
			}

			ticker.Reset(streamingTimeout)
			data := scanner.Text()
			logger.LogDebug(c, "stream scanner bytes: %d", len(data))

			if len(data) < 6 {
				continue
			}
			if data[:5] != "data:" && data[:6] != "[DONE]" {
				continue
			}
			data = data[5:]
			data = strings.TrimSpace(data)
			if data == "" {
				continue
			}
			if !strings.HasPrefix(data, "[DONE]") {
				info.SetFirstResponseTime()
				info.ReceivedResponseCount++
				firstContentReceived.Store(true)
				firstContentOnce.Do(func() { close(firstContentReady) })
				CaptureActualResponseModelJSON(info, common.StringToByteSlice(data))

				pendingData.Add(1)
				select {
				case dataChan <- data:
				case <-ctx.Done():
					pendingData.Add(-1)
					return
				case <-stopChan:
					pendingData.Add(-1)
					return
				}
				if options.dataQueued != nil {
					options.dataQueued(data)
				}
			} else {
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
				finishProtocol()
				logger.LogDebug(c, "received [DONE], finishing upstream HTTP response")
			}
		}

		if err := scanner.Err(); err != nil {
			if err != io.EOF && !errors.Is(err, errStreamDrainLimit) && !errors.Is(err, errStreamHTTPFinishLimit) {
				scannerReadErr = err
			}
		} else {
			scannerEOF = true
		}
	})

	clientDone := c.Request.Context().Done()
	streamingTimeoutDone := ticker.C
	var protocolDone <-chan struct{} = terminalReady
	var terminalTimeoutDone <-chan time.Time
	var recoveryDone <-chan struct{}
waitForStream:
	for {
		if clientDone != nil {
			select {
			case <-clientDone:
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonClientGone, c.Request.Context().Err())
				if !info.TryDetachStream() {
					break waitForStream
				}
				clientDone = nil
				streamingTimeoutDone = nil
				recoveryDone = info.StreamRecoveryDone()
				close(detachReady)
				continue
			default:
			}
		}
		select {
		case <-protocolDone:
			protocolDone = nil
			streamingTimeoutDone = nil
			firstTokenTimeoutDone = nil
			terminalTimeoutDone = options.terminalTimeoutDone
			if terminalTimeoutDone == nil {
				terminalTimer = time.NewTimer(relaycommon.StreamHTTPFinishTimeout)
				terminalTimeoutDone = terminalTimer.C
			}
		case <-terminalTimeoutDone:
			httpFinishTimedOut = true
			break waitForStream
		case <-firstContentReady:
			if firstTokenTimer != nil {
				firstTokenTimer.Stop()
			}
			firstTokenTimeoutDone = nil
			firstContentReady = nil
		case <-firstTokenTimeoutDone:
			if firstContentReceived.Load() {
				firstTokenTimeoutDone = nil
				continue
			}
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonTimeout, nil)
			break waitForStream
		case <-streamingTimeoutDone:
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonTimeout, nil)
			break waitForStream
		case <-stopChan:
			break waitForStream
		case <-clientDone:
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonClientGone, c.Request.Context().Err())
			if !info.TryDetachStream() {
				break waitForStream
			}
			clientDone = nil
			streamingTimeoutDone = nil
			recoveryDone = info.StreamRecoveryDone()
			close(detachReady)
		case pingErr := <-pingErrors:
			if handleStreamPingError(c, info, pingErr) {
				logger.LogError(c, "ping data error: "+pingErr.Error())
				break waitForStream
			}
		case <-recoveryDone:
			break waitForStream
		}
	}

	cleanup()
	if terminalSeen.Load() {
		switch {
		case httpFinishTimedOut:
			info.StreamStatus.HTTPFinish = "timeout"
		case errors.Is(scanner.Err(), errStreamHTTPFinishLimit):
			info.StreamStatus.HTTPFinish = "size_limit"
		case scannerEOF:
			info.StreamStatus.HTTPFinish = "eof"
		default:
			info.StreamStatus.HTTPFinish = "closed_before_eof"
		}
	}
	snapshot := info.GetStreamRecoverySnapshot()
	terminalCompleted := snapshot.Enabled && snapshot.Detached && snapshot.UsageState == relaycommon.StreamUsageStateExact && snapshot.DrainResult == relaycommon.StreamDrainResultCompleted
	info.StreamStatus.FinalizeAfterWorkers(c.Request.Context().Err(), scannerReadErr, terminalCompleted)
	if info.StreamStatus.EndReason == relaycommon.StreamEndReasonScannerErr && scannerReadErr != nil {
		logger.LogError(c, "scanner error: "+scannerReadErr.Error())
	}
	if drainLimit.Load() {
		snapshot := info.GetStreamRecoverySnapshot()
		if snapshot.UsageState != relaycommon.StreamUsageStateExact || snapshot.DrainResult != relaycommon.StreamDrainResultCompleted {
			info.MarkStreamDrainIncomplete(relaycommon.StreamDrainResultSizeLimit)
		}
	}
	if info.IsStreamDetached() {
		snapshot := info.GetStreamRecoverySnapshot()
		if snapshot.UsageState != relaycommon.StreamUsageStateExact || snapshot.DrainResult != relaycommon.StreamDrainResultCompleted {
			info.MarkStreamDrainIncomplete(relaycommon.StreamDrainResultUpstreamError)
		}
	}
	if info.StreamStatus.IsNormalEnd() && !info.StreamStatus.HasErrors() {
		logger.LogInfo(c, fmt.Sprintf("stream ended: %s", info.StreamStatus.Summary()))
	} else {
		logger.LogError(c, fmt.Sprintf("stream ended: %s, received=%d", info.StreamStatus.Summary(), info.ReceivedResponseCount))
	}
}
