package openai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPTResponsesRetriesFailureBeforeOutputWithoutPublishingAttempt(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, terminal := range []string{
		"",
		`{"type":"response.failed","response":{"id":"resp_failed","error":{"code":"server_error","message":"private provider error"}}}`,
		`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`,
	} {
		t.Run(terminal, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			c.Request.Header.Set("User-Agent", "codex-cli")
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName = "gpt-test"
			info.IsStream = true
			info.RelayMode = relayconstant.RelayModeResponses
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
			body := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_failed\"}}\n\n" +
				"data: {\"type\":\"response.in_progress\"}\n\n"
			if terminal != "" {
				body += "data: " + terminal + "\n\n"
			}
			usage, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{
				StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
			})
			require.NotNil(t, relayErr, "unpublished failed attempt must reach the channel retry loop")
			assert.Equal(t, http.StatusBadGateway, relayErr.StatusCode)
			assert.Equal(t, "upstream_stream_retry", string(relayErr.GetErrorCode()))
			assert.Nil(t, usage)
			assert.Empty(t, recorder.Body.String(), "failed response IDs and terminal errors must remain unpublished")
			assert.False(t, info.StreamEstimatedTerminalSent)
		})
	}
}

type completionWriteFailure struct{ gin.ResponseWriter }

func (writer completionWriteFailure) Write(data []byte) (int, error) {
	if strings.Contains(string(data), "event: response.completed") {
		return 0, errors.New("downstream completion write failed")
	}
	return writer.ResponseWriter.Write(data)
}

func (writer completionWriteFailure) WriteString(data string) (int, error) {
	return writer.Write([]byte(data))
}

func TestGPTResponsesPreservesEstimatedUsageWhenCompletionWriteFails(t *testing.T) {
	service.InitTokenEncoders()
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	c, _ := clientResponseTestContext()
	c.Writer = completionWriteFailure{c.Writer}
	c.Request.URL.Path = "/v1/responses"
	info := mappedResponsesClientResponseInfo()
	info.OriginModelName = "gpt-test"
	info.IsStream = true
	info.RelayMode = relayconstant.RelayModeResponses
	info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"this is a complete response\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ok\",\"status\":\"completed\"}}\n\n"
	usage, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
		Body: io.NopCloser(strings.NewReader(body))})
	assert.Nil(t, relayErr, "a failed terminal write must retain normal estimate settlement")
	require.NotNil(t, usage)
	assert.Greater(t, usage.CompletionTokens, 1)
}

func TestGPTResponsesKeepalivePublishesTurnHeadersBeforeHTTPCommit(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	settings := operation_setting.GetGeneralSetting()
	oldPing, oldInterval := settings.PingIntervalEnabled, settings.PingIntervalSeconds
	settings.PingIntervalEnabled, settings.PingIntervalSeconds = true, 1
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
		settings.PingIntervalEnabled, settings.PingIntervalSeconds = oldPing, oldInterval
	})
	reader, writer := io.Pipe()
	allowCompletion := make(chan struct{})
	finished := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := gin.CreateTestContext(w)
		c.Request = r
		info := mappedResponsesClientResponseInfo()
		info.OriginModelName = "gpt-test"
		info.IsStream = true
		info.RelayMode = relayconstant.RelayModeResponses
		info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
		_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: reader,
			Header: http.Header{"X-Codex-Turn-State": {"actual-turn-state"}, "X-Reasoning-Included": {"true"}}})
		if relayErr != nil {
			finished <- relayErr
		} else {
			finished <- nil
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		select {
		case <-allowCompletion:
		default:
			close(allowCompletion)
		}
		_ = reader.Close()
		_ = writer.Close()
	})
	go func() {
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_keepalive\"}}\n\n")
		<-allowCompletion
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}}}\n\n")
		_ = writer.Close()
	}()
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Get(server.URL + "/v1/responses")
	require.NoError(t, err)
	defer response.Body.Close()
	assert.Equal(t, "actual-turn-state", response.Header.Get("X-Codex-Turn-State"))
	assert.Equal(t, "true", response.Header.Get("X-Reasoning-Included"))
	close(allowCompletion)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "event: response.completed")
	require.NoError(t, <-finished)
}

func TestGPTResponsesClientCancellationDoesNotRetryUnpublishedStream(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	c, recorder := clientResponseTestContext()
	requestContext, cancel := context.WithCancel(c.Request.Context())
	cancel()
	c.Request = c.Request.WithContext(requestContext)
	c.Request.URL.Path = "/v1/responses"
	info := mappedResponsesClientResponseInfo()
	info.OriginModelName = "gpt-test"
	info.IsStream = true
	info.RelayMode = relayconstant.RelayModeResponses
	info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
	_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
		Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.created\"}\n\n"))})
	assert.Nil(t, relayErr)
	assert.Empty(t, recorder.Body.String())
}

func TestGPTResponsesCompletedWithoutUsageKeepsSuccessfulOutput(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	service.InitTokenEncoders()
	c, recorder := clientResponseTestContext()
	c.Request.URL.Path = "/v1/responses"
	info := mappedResponsesClientResponseInfo()
	info.OriginModelName = "gpt-test"
	info.IsStream = true
	info.RelayMode = relayconstant.RelayModeResponses
	info.SetEstimatePromptTokens(20)
	info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ok\",\"model\":\"gpt-test\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"id\":\"msg_ok\",\"content\":[{\"type\":\"output_text\",\"text\":\"OK\"}]}]}}\n\n"
	usage, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
		Body: io.NopCloser(strings.NewReader(body))})
	require.Nil(t, relayErr)
	require.NotNil(t, usage)
	assert.Equal(t, "estimated", usage.UsageSource)
	assert.True(t, info.StreamTerminalSuccess)
	assert.Contains(t, recorder.Body.String(), "event: response.completed")
	assert.Contains(t, recorder.Body.String(), `"id":"msg_ok"`)
	assert.NotContains(t, recorder.Body.String(), "event: response.incomplete")
	assert.NotContains(t, recorder.Body.String(), "max_output_tokens")
	assert.Contains(t, recorder.Body.String(), `"cached_tokens":20`)
}

func TestGPTResponsesDoesNotReplayPublishedContentOrStatefulRequests(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	service.InitTokenEncoders()
	for _, test := range []struct {
		name, prefix, previous, tools string
		remoteCompaction              bool
	}{
		{name: "published text", prefix: `{"type":"response.output_text.delta","delta":"partial"}`},
		{name: "published tool", prefix: `{"type":"response.output_item.added","item":{"id":"call_1","type":"function_call","name":"execute","arguments":"{}"}}`},
		{name: "published custom tool", prefix: `{"type":"response.output_item.added","item":{"id":"call_custom","type":"custom_tool_call","name":"apply_patch","input":"patch"}}`, tools: `[{"type":"custom","name":"apply_patch"}]`},
		{name: "response chain", previous: "resp_previous"},
		{name: "response chain with remote compaction feature", previous: "resp_previous", remoteCompaction: true},
		{name: "provider tools", tools: `[{"type":"web_search"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName = "gpt-test"
			info.IsStream = true
			info.CodexRemoteCompaction = test.remoteCompaction
			info.RelayMode = relayconstant.RelayModeResponses
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`), PreviousResponseID: test.previous, Tools: []byte(test.tools)}
			body := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_public\"}}\n\n"
			if test.prefix != "" {
				body += "data: " + test.prefix + "\n\n"
			}
			body += "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_error\"}}}\n\n"
			_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(body))})
			assert.Nil(t, relayErr, "accepted output must not be submitted again")
			assert.NotEmpty(t, recorder.Body.String())
			assert.NotContains(t, recorder.Body.String(), `"reason":"max_output_tokens"`, "a provider server error is not an output limit")
			if test.prefix != "" {
				var event map[string]any
				require.NoError(t, common.UnmarshalJsonStr(test.prefix, &event))
				assert.Contains(t, recorder.Body.String(), "event: "+event["type"].(string))
			}
		})
	}
}
