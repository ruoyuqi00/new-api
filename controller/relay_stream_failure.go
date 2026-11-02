package controller

import (
	"errors"
	"net/http"
	"strings"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// Published failures cannot be replayed, but must still affect later selection.
// The return value distinguishes diagnosed GPT streams from ordinary failures.
func handleResponsesStreamFailure(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if c == nil || c.Request == nil || info == nil || !info.IsStream || info.ResponsesDiagnostics == nil {
		return false
	}
	modelName := strings.ToLower(strings.TrimSpace(info.OriginModelName))
	if !strings.HasPrefix(modelName, "gpt-") || strings.Contains(modelName, "image") || strings.Contains(modelName, "audio") {
		return false
	}
	if c.Request.Context().Err() != nil || info.StreamStatus != nil && info.StreamStatus.EndReason == relaycommon.StreamEndReasonClientGone {
		return true
	}
	diagnostic := info.ResponsesDiagnostics
	status := 0
	switch diagnostic.FailureClass {
	case "rate_limit", "provider_quota":
		status = http.StatusTooManyRequests
	case "overloaded":
		status = http.StatusServiceUnavailable
	case "timeout":
		status = http.StatusGatewayTimeout
	case "upstream_error", "unknown":
		status = http.StatusBadGateway
	default:
		if diagnostic.Reason == "missing_terminal" && diagnostic.UpstreamEvent == "" && info.StreamStatus != nil {
			switch info.StreamStatus.EndReason {
			case relaycommon.StreamEndReasonEOF, relaycommon.StreamEndReasonDone, relaycommon.StreamEndReasonTimeout, relaycommon.StreamEndReasonScannerErr:
				status = http.StatusBadGateway
			}
		}
	}
	if status == 0 {
		return true
	}
	failure := types.NewErrorWithStatusCode(errors.New("upstream response stream did not complete"), types.ErrorCodeBadResponse, status)
	service.MaybeCooldownSelectedChannelPoolWithLimit(c, failure, 500*time.Millisecond)
	service.MaybeCooldownSelectedProviderAccountWithLimit(c, failure, 500*time.Millisecond)
	// Preserve provider response-chain and conversation bindings. Stateless
	// requests carry their own context and can choose a healthy route next time.
	if !info.ResponsesProviderStateful {
		service.ClearCurrentChannelAffinityCache(c)
	}
	return true
}
