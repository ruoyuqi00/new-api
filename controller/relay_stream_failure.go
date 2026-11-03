package controller

import (
	"strings"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// Published failures cannot be replayed or put shared routes on cooldown.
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
	releaseAffinity := false
	switch diagnostic.FailureClass {
	case "rate_limit", "provider_quota", "overloaded", "timeout", "upstream_error", "unknown":
		releaseAffinity = true
	default:
		if diagnostic.Reason == "missing_terminal" && diagnostic.UpstreamEvent == "" && info.StreamStatus != nil {
			switch info.StreamStatus.EndReason {
			case relaycommon.StreamEndReasonEOF, relaycommon.StreamEndReasonDone, relaycommon.StreamEndReasonTimeout, relaycommon.StreamEndReasonScannerErr:
				releaseAffinity = true
			}
		}
	}
	if !releaseAffinity {
		return true
	}
	// Preserve provider response-chain and conversation bindings. Stateless
	// requests carry their own context and can choose a healthy route next time.
	if !info.ResponsesProviderStateful {
		service.ClearCurrentChannelAffinityCache(c)
	}
	return true
}
