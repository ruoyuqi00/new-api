package common

import (
	"strings"

	"github.com/tidwall/gjson"
)

// ResponsesStreamDiagnostics describes protocol completion independently of
// transport EOF and billing. It contains only fixed protocol identifiers.
type ResponsesStreamDiagnostics struct {
	UpstreamEvent       string `json:"upstream_event,omitempty"`
	PublicEvent         string `json:"public_event,omitempty"`
	Reason              string `json:"reason,omitempty"`
	ErrorCode           string `json:"error_code,omitempty"`
	FailureClass        string `json:"failure_class,omitempty"`
	GatewayFallback     bool   `json:"gateway_fallback"`
	UsageConfirmed      bool   `json:"usage_confirmed"`
	StartupRetryEnabled bool   `json:"startup_retry_enabled"`
	AttemptPublished    bool   `json:"attempt_published"`
}

func (info *RelayInfo) ObserveResponsesTerminal(event, reason string) {
	if info == nil || info.ResponsesDiagnostics == nil {
		return
	}
	switch event {
	case "response.completed", "response.done":
		info.ResponsesDiagnostics.UpstreamEvent = event
		info.ResponsesDiagnostics.Reason = ""
		info.ResponsesDiagnostics.ErrorCode = ""
		info.ResponsesDiagnostics.FailureClass = ""
	case "response.incomplete", "response.failed", "response.error", "error":
		info.ResponsesDiagnostics.UpstreamEvent = event
		switch reason {
		case "", "unknown":
			reason = "unknown"
		case "max_output_tokens", "content_filter":
		default:
			reason = "other"
		}
		info.ResponsesDiagnostics.Reason = reason
		info.ResponsesDiagnostics.ErrorCode = ""
		info.ResponsesDiagnostics.FailureClass = "unknown"
		switch reason {
		case "max_output_tokens":
			info.ResponsesDiagnostics.FailureClass = "output_limit"
		case "content_filter":
			info.ResponsesDiagnostics.FailureClass = "content_filter"
		}
	}
}

// ObserveResponsesFailure keeps only fixed error identifiers. Provider messages,
// URLs and unrecognized codes must not enter persisted diagnostics.
func (info *RelayInfo) ObserveResponsesFailure(data string) {
	if info == nil || info.ResponsesDiagnostics == nil {
		return
	}
	diagnostic := info.ResponsesDiagnostics
	switch diagnostic.UpstreamEvent {
	case "response.failed", "response.error", "response.incomplete", "error":
	default:
		return
	}
	if diagnostic.FailureClass == "output_limit" || diagnostic.FailureClass == "content_filter" {
		return
	}
	code := gjson.Get(data, "response.error.code").String()
	if code == "" {
		code = gjson.Get(data, "error.code").String()
	}
	if code == "" {
		code = gjson.Get(data, "code").String()
	}
	code = strings.ToLower(strings.TrimSpace(code))
	category := ""
	switch code {
	case "server_error", "internal_error", "api_error", "upstream_response_failed", "upstream_stream_incomplete", "bad_gateway":
		category = "upstream_error"
	case "rate_limit_exceeded", "rate_limit_error", "too_many_requests", "throttled":
		category = "rate_limit"
	case "overloaded_error", "overloaded", "server_overloaded":
		category = "overloaded"
	case "timeout", "request_timeout", "upstream_timeout":
		category = "timeout"
	case "invalid_request", "invalid_request_error", "invalid_value", "context_length_exceeded", "invalid_encrypted_content",
		"previous_response_not_found", "conversation_not_found", "unsupported_parameter", "model_not_found", "invalid_argument", "missing_required_parameter":
		category = "invalid_request"
	case "authentication_error", "invalid_api_key", "permission_denied", "permission_error":
		category = "authentication"
	case "insufficient_quota", "billing_hard_limit_reached", "insufficient_balance", "credit_balance_too_low":
		category = "provider_quota"
	case "content_filter", "content_policy_violation", "safety_violation":
		category = "content_filter"
	case "max_output_tokens", "max_tokens":
		category = "output_limit"
	}
	if category != "" {
		diagnostic.ErrorCode = code
		diagnostic.FailureClass = category
		return
	}
	if code != "" {
		diagnostic.ErrorCode = "other"
	}
	errorType := gjson.Get(data, "response.error.type").String()
	if errorType == "" {
		errorType = gjson.Get(data, "error.type").String()
	}
	switch strings.ToLower(strings.TrimSpace(errorType)) {
	case "server_error", "internal_error", "api_error":
		diagnostic.FailureClass = "upstream_error"
	case "rate_limit_error":
		diagnostic.FailureClass = "rate_limit"
	case "overloaded_error":
		diagnostic.FailureClass = "overloaded"
	case "timeout_error":
		diagnostic.FailureClass = "timeout"
	case "invalid_request_error", "not_found_error":
		diagnostic.FailureClass = "invalid_request"
	case "authentication_error", "permission_error":
		diagnostic.FailureClass = "authentication"
	}
}
