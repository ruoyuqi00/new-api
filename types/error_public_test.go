package types

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAPIErrorPublicProjectionKeepsInternalErrorPrivate(t *testing.T) {
	privateMessage := "POST https://private-upstream.example/v1 IP 10.0.0.8 channel secret-channel Authorization Bearer sk-private raw-body"
	apiError := NewOpenAIError(
		errors.New(privateMessage),
		ErrorCodeBadResponseStatusCode,
		502,
		ErrOptionWithPublicError(OpenAIError{
			Message: "The upstream service is temporarily unavailable.",
			Type:    "upstream_error",
			Code:    ErrorCodeBadResponseStatusCode,
		}),
	)

	require.Equal(t, privateMessage, apiError.Error())
	publicOpenAI := apiError.ToPublicOpenAIError("req-public")
	assert.Equal(t, "upstream_error", publicOpenAI.Type)
	assert.Equal(t, ErrorCodeBadResponseStatusCode, publicOpenAI.Code)
	assert.Contains(t, publicOpenAI.Message, "req-public")
	assert.NotContains(t, publicOpenAI.Message, "private-upstream")
	assert.NotContains(t, publicOpenAI.Message, "10.0.0.8")
	assert.NotContains(t, publicOpenAI.Message, "secret-channel")
	assert.NotContains(t, publicOpenAI.Message, "sk-private")
	assert.NotContains(t, publicOpenAI.Message, "raw-body")

	publicClaude := apiError.ToPublicClaudeError("req-public")
	assert.Equal(t, "upstream_error", publicClaude.Type)
	assert.Equal(t, publicOpenAI.Message, publicClaude.Message)
}

func TestNewAPIErrorPublicProjectionPreservesLocalValidationMessage(t *testing.T) {
	apiError := NewErrorWithStatusCode(errors.New("model is required"), ErrorCodeInvalidRequest, 400)

	public := apiError.ToPublicOpenAIError("req-local")
	assert.Contains(t, public.Message, "model is required")
	assert.Contains(t, public.Message, "req-local")
}

func TestPublicRoutingErrorsHideInternalConfiguration(t *testing.T) {
	privateMessage := "分组 专享GPT-PRO兜底 下模型 gpt-test 无可用渠道 channel #2581 private-pool"
	for _, tc := range []struct {
		name   string
		code   ErrorCode
		status int
	}{
		{"initial selection", ErrorCodeModelNotFound, http.StatusServiceUnavailable},
		{"retry selection", ErrorCodeGetChannelFailed, http.StatusServiceUnavailable},
		{"pool full", ErrorCodeGetChannelFailed, http.StatusTooManyRequests},
		{"missing credentials", ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable},
		{"channel configuration", ErrorCodeChannelParamOverrideInvalid, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			apiError := NewErrorWithStatusCode(errors.New(privateMessage), tc.code, tc.status)
			public := apiError.ToPublicOpenAIError("req-routing")
			assert.Equal(t, tc.status, apiError.StatusCode)
			assert.Equal(t, tc.code, public.Code)
			assert.Equal(t, "new_api_error", public.Type)
			assert.Contains(t, public.Message, "req-routing")
			for _, detail := range []string{"专享GPT-PRO兜底", "2581", "private-pool"} {
				assert.NotContains(t, public.Message, detail)
			}
			claude := apiError.ToPublicClaudeError("req-routing")
			assert.Equal(t, public.Message, claude.Message)
			assert.Equal(t, public.Type, claude.Type)
			assert.Equal(t, privateMessage, apiError.Error(), "internal diagnostic must remain available")
			assert.Contains(t, apiError.ToOpenAIError().Message, "专享GPT-PRO兜底")
		})
	}
}
