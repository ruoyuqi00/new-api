package common

// ResponsesStreamDiagnostics describes protocol completion independently of
// transport EOF and billing. It contains only fixed protocol identifiers.
type ResponsesStreamDiagnostics struct {
	UpstreamEvent       string `json:"upstream_event,omitempty"`
	PublicEvent         string `json:"public_event,omitempty"`
	Reason              string `json:"reason,omitempty"`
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
	}
}
