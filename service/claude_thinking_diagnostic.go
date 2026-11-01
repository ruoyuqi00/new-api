package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const claudeThinkingDiagnosticContextKey = "claude_thinking_diagnostic"

// These records contain digests and routing diagnostics, never model/user text,
// raw signatures, metadata.user_id, authentication headers or upstream URLs.
type ClaudeThinkingDiagnosticBlock struct {
	MessageIndex    int    `json:"message_index"`
	ContentIndex    int    `json:"content_index"`
	Type            string `json:"type"`
	ThinkingSHA256  string `json:"thinking_sha256"`
	SignatureSHA256 string `json:"signature_sha256"`
	ThinkingBytes   int    `json:"thinking_bytes"`
	SignatureBytes  int    `json:"signature_bytes"`
	Stopped         bool   `json:"block_stop"`
}

type ClaudeThinkingDiagnosticStage struct {
	Blocks      []ClaudeThinkingDiagnosticBlock `json:"blocks"`
	Capture     string                          `json:"capture"`
	MessageStop bool                            `json:"message_stop"`
	Dropped     int                             `json:"dropped_blocks"`
}

type ClaudeThinkingDiagnosticRecord struct {
	CreatedAt          int64                         `json:"created_at"`
	RequestID          string                        `json:"request_id"`
	UserID             int                           `json:"user_id"`
	TokenID            int                           `json:"token_id"`
	ChannelID          int                           `json:"channel_id"`
	Attempt            int                           `json:"attempt"`
	Group              string                        `json:"group"`
	Model              string                        `json:"model"`
	SessionSHA256      string                        `json:"session_sha256,omitempty"`
	UpstreamRequestID  string                        `json:"upstream_request_id,omitempty"`
	ResponseID         string                        `json:"response_id,omitempty"`
	ResponseModel      string                        `json:"response_model,omitempty"`
	WriterStatus       int                           `json:"writer_status"`
	ClientContextEnded bool                          `json:"client_context_ended"`
	StreamDetached     bool                          `json:"stream_detached"`
	StatusCode         int                           `json:"status_code"`
	ErrorKind          string                        `json:"error_kind,omitempty"`
	Incoming           ClaudeThinkingDiagnosticStage `json:"incoming"`
	Outgoing           ClaudeThinkingDiagnosticStage `json:"outgoing"`
	Upstream           ClaudeThinkingDiagnosticStage `json:"upstream"`
	Downstream         ClaudeThinkingDiagnosticStage `json:"downstream"`
}

type thinkingDiagnosticHasher struct {
	block     ClaudeThinkingDiagnosticBlock
	thinking  hash.Hash
	signature hash.Hash
}

type ClaudeThinkingDiagnostic struct {
	record   ClaudeThinkingDiagnosticRecord
	streams  map[string]map[int]*thinkingDiagnosticHasher
	c        *gin.Context
	finished bool
}

func BeginClaudeThinkingDiagnostic(c *gin.Context, info *relaycommon.RelayInfo) *ClaudeThinkingDiagnostic {
	if c == nil || info == nil || info.ChannelMeta == nil || info.RelayFormat != types.RelayFormatClaude || !common.RedisEnabled || common.RDB == nil {
		return nil
	}
	userID := common.GetEnvOrDefault("CLAUDE_THINKING_DIAGNOSTIC_USER_ID", 0)
	until, _ := strconv.ParseInt(common.GetEnvOrDefaultString("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", ""), 10, 64)
	if userID <= 0 || info.UserId != userID || until <= time.Now().Unix() {
		return nil
	}
	attempt := 1
	if previous := GetClaudeThinkingDiagnostic(c); previous != nil {
		attempt = previous.record.Attempt + 1
	}
	trace := &ClaudeThinkingDiagnostic{
		record: ClaudeThinkingDiagnosticRecord{CreatedAt: time.Now().Unix(), RequestID: info.RequestId,
			UserID: info.UserId, TokenID: info.TokenId, ChannelID: info.ChannelId, Attempt: attempt,
			Group: info.UsingGroup, Model: info.OriginModelName, StatusCode: 200},
		streams: make(map[string]map[int]*thinkingDiagnosticHasher), c: c,
	}
	c.Set(claudeThinkingDiagnosticContextKey, trace)
	return trace
}

func GetClaudeThinkingDiagnostic(c *gin.Context) *ClaudeThinkingDiagnostic {
	if c == nil {
		return nil
	}
	value, _ := c.Get(claudeThinkingDiagnosticContextKey)
	trace, _ := value.(*ClaudeThinkingDiagnostic)
	return trace
}

func thinkingDiagnosticDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func (d *ClaudeThinkingDiagnostic) stage(name string) *ClaudeThinkingDiagnosticStage {
	switch name {
	case "incoming":
		return &d.record.Incoming
	case "outgoing":
		return &d.record.Outgoing
	case "upstream":
		return &d.record.Upstream
	case "downstream":
		return &d.record.Downstream
	default:
		return nil
	}
}

func (d *ClaudeThinkingDiagnostic) ObserveRequest(name string, reader io.Reader) {
	stage := d.stage(name)
	if stage == nil {
		return
	}
	// Oversized/invalid diagnostic captures never reject or consume the real body.
	data, err := io.ReadAll(io.LimitReader(reader, (32<<20)+1))
	if err != nil || len(data) > 32<<20 {
		stage.Capture = "body_unavailable_or_over_limit"
		return
	}
	if !gjson.ValidBytes(data) {
		stage.Capture = "invalid_json"
		return
	}
	root := gjson.ParseBytes(data)
	if name == "incoming" {
		if session := root.Get("metadata.user_id").String(); session != "" {
			d.record.SessionSHA256 = thinkingDiagnosticDigest(session)
		}
	}
	for messageIndex, message := range root.Get("messages").Array() {
		d.observeBlocks(stage, messageIndex, message.Get("content"))
	}
	stage.Capture = "captured"
}

func (d *ClaudeThinkingDiagnostic) observeBlocks(stage *ClaudeThinkingDiagnosticStage, messageIndex int, content gjson.Result) {
	for contentIndex, block := range content.Array() {
		kind := block.Get("type").String()
		if kind != "thinking" && kind != "redacted_thinking" {
			continue
		}
		thinking := block.Get("thinking").String()
		if kind == "redacted_thinking" {
			thinking = block.Get("data").String()
		}
		signature := block.Get("signature").String()
		stage.Blocks = append(stage.Blocks, ClaudeThinkingDiagnosticBlock{MessageIndex: messageIndex, ContentIndex: contentIndex, Type: kind,
			ThinkingSHA256: thinkingDiagnosticDigest(thinking), SignatureSHA256: thinkingDiagnosticDigest(signature),
			ThinkingBytes: len(thinking), SignatureBytes: len(signature), Stopped: true})
		if len(stage.Blocks) > 512 {
			stage.Blocks = stage.Blocks[1:]
			stage.Dropped++
		}
	}
}

func (d *ClaudeThinkingDiagnostic) ObserveResponseHeaders(headers http.Header) {
	d.record.UpstreamRequestID = headers.Get(common.RequestIdKey)
}

func (d *ClaudeThinkingDiagnostic) ObserveStream(name string, data string) {
	stage := d.stage(name)
	if stage == nil || (name != "upstream" && name != "downstream") {
		return
	}
	event := gjson.Parse(data)
	index := int(event.Get("index").Int())
	if d.streams[name] == nil {
		d.streams[name] = make(map[int]*thinkingDiagnosticHasher)
	}
	blocks := d.streams[name]
	stage.Capture = "stream"
	switch event.Get("type").String() {
	case "message_start":
		if name == "upstream" {
			d.record.ResponseID = event.Get("message.id").String()
			d.record.ResponseModel = event.Get("message.model").String()
		}
	case "content_block_start":
		block := event.Get("content_block")
		kind := block.Get("type").String()
		if kind != "thinking" && kind != "redacted_thinking" {
			return
		}
		if len(blocks) >= 64 {
			stage.Dropped++
			return
		}
		h := &thinkingDiagnosticHasher{block: ClaudeThinkingDiagnosticBlock{ContentIndex: index, Type: kind}, thinking: sha256.New(), signature: sha256.New()}
		thinking := block.Get("thinking").String()
		if kind == "redacted_thinking" {
			thinking = block.Get("data").String()
		}
		signature := block.Get("signature").String()
		h.block.ThinkingBytes, _ = io.WriteString(h.thinking, thinking)
		h.block.SignatureBytes, _ = io.WriteString(h.signature, signature)
		blocks[index] = h
	case "content_block_delta":
		h := blocks[index]
		if h == nil {
			return
		}
		switch event.Get("delta.type").String() {
		case "thinking_delta":
			n, _ := io.WriteString(h.thinking, event.Get("delta.thinking").String())
			h.block.ThinkingBytes += n
		case "signature_delta":
			n, _ := io.WriteString(h.signature, event.Get("delta.signature").String())
			h.block.SignatureBytes += n
		}
	case "content_block_stop":
		if h := blocks[index]; h != nil {
			h.block.Stopped = true
		}
	case "message_stop":
		stage.MessageStop = true
	}
}

func (d *ClaudeThinkingDiagnostic) ObserveResponse(name string, data []byte) {
	stage := d.stage(name)
	if stage == nil {
		return
	}
	if len(data) > 32<<20 {
		stage.Capture = "body_over_limit"
		return
	}
	if !gjson.ValidBytes(data) {
		stage.Capture = "invalid_json"
		return
	}
	root := gjson.ParseBytes(data)
	if name == "upstream" {
		d.record.ResponseID = root.Get("id").String()
		d.record.ResponseModel = root.Get("model").String()
	}
	d.observeBlocks(stage, 0, root.Get("content"))
	stage.Capture = "captured"
	stage.MessageStop = root.Get("stop_reason").String() != ""
}

func (d *ClaudeThinkingDiagnostic) Finish(info *relaycommon.RelayInfo, requestError *types.NewAPIError) {
	if d.finished {
		return
	}
	d.finished = true
	d.record.WriterStatus = d.c.Writer.Status()
	d.record.ClientContextEnded = d.c.Request != nil && d.c.Request.Context().Err() != nil
	d.record.StreamDetached = info.IsStreamDetached()
	if requestError != nil {
		d.record.StatusCode = requestError.StatusCode
		d.record.ErrorKind = string(requestError.GetErrorCode())
		message := strings.ToLower(requestError.Error())
		if strings.Contains(message, "signature") && strings.Contains(message, "thinking") {
			d.record.ErrorKind = "thinking_signature_rejected"
		}
	}
	for _, name := range []string{"upstream", "downstream"} {
		stage := d.stage(name)
		indexes := make([]int, 0, len(d.streams[name]))
		for index := range d.streams[name] {
			indexes = append(indexes, index)
		}
		sort.Ints(indexes)
		for _, index := range indexes {
			if h := d.streams[name][index]; h != nil {
				h.block.ThinkingSHA256 = hex.EncodeToString(h.thinking.Sum(nil))
				h.block.SignatureSHA256 = hex.EncodeToString(h.signature.Sum(nil))
				stage.Blocks = append(stage.Blocks, h.block)
			}
		}
	}
	encoded, err := common.Marshal(d.record)
	if err != nil {
		return
	}
	indexKey := "new-api:claude-thinking-diagnostic:v1:" + strconv.Itoa(d.record.UserID)
	recordKey := indexKey + ":" + thinkingDiagnosticDigest(d.record.RequestID+":"+strconv.Itoa(d.record.Attempt))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	// Each record has its own TTL. Trimming also deletes evicted payload keys,
	// so neither traffic nor restarts can grow the evidence set past 200 records.
	_, err = common.RDB.Eval(ctx, `
local evicted = redis.call('LRANGE', KEYS[1], 199, -1)
redis.call('SET', KEYS[2], ARGV[1], 'EX', 604800)
redis.call('LPUSH', KEYS[1], KEYS[2])
redis.call('LTRIM', KEYS[1], 0, 199)
redis.call('EXPIRE', KEYS[1], 604800)
for _, key in ipairs(evicted) do
  if key ~= KEYS[2] then redis.call('DEL', key) end
end
return 1`, []string{indexKey, recordKey}, string(encoded)).Result()
	if err != nil {
		common.SysLog("Claude thinking diagnostic persistence failed")
	}
}
