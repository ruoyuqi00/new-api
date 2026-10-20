package controller

import (
	"context"
	"net/http"
	"strings"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type gptGatewayRetryAction uint8

const (
	gptGatewayRetryLegacy gptGatewayRetryAction = iota
	gptGatewayRetryStop
	gptGatewayRetryOrigin
	gptGatewayRetryFallback
)

// One external request may repeat its failed GPT channel three times, then
// try one other channel. Failed unpublished attempts share its reservation.
type gptGatewayRetry struct {
	active        bool
	originID      int
	originRetries int
	fallback      bool
	attempts      int
}

func (retry *gptGatewayRetry) next(c *gin.Context, info *relaycommon.RelayInfo, failure *types.NewAPIError, channelID, remainingRetries int) gptGatewayRetryAction {
	// Recheck the final outgoing request on every attempt: channel overrides
	// may change whether it can safely participate in this policy.
	ineligible := gptGatewayRetryLegacy
	if retry.active {
		ineligible = gptGatewayRetryStop
	}
	if info == nil || failure == nil || c == nil || c.Request == nil || c.Request.URL == nil {
		return ineligible
	}
	model := strings.ToLower(strings.TrimSpace(info.OriginModelName))
	if !strings.HasPrefix(model, "gpt-") || strings.Contains(model, "image") || strings.Contains(model, "audio") {
		return ineligible
	}
	switch c.Request.URL.Path {
	case "/v1/responses":
		if info.ResponsesStreamRetryDisabled {
			return ineligible
		}
	case "/v1/chat/completions", "/v1/completions":
		if info.GPTGatewayRetryDisabled {
			return ineligible
		}
	default:
		return ineligible
	}
	if !retry.active {
		// A later legacy fallback is not the original channel and must not
		// restart this request's retry budget.
		if retry.attempts != 1 || failure.StatusCode != http.StatusBadGateway && failure.StatusCode != http.StatusServiceUnavailable {
			return gptGatewayRetryLegacy
		}
		retry.active, retry.originID = true, channelID
	}
	if retry.attempts >= 5 || retry.fallback || channelID != retry.originID || c.Writer.Written() ||
		!shouldRetryUnpublishedRelayOutcome(c, info, failure, remainingRetries) {
		return gptGatewayRetryStop
	}
	if (failure.StatusCode == http.StatusBadGateway || failure.StatusCode == http.StatusServiceUnavailable) && retry.originRetries < 3 {
		retry.originRetries++
		return gptGatewayRetryOrigin
	}
	retry.fallback = true
	return gptGatewayRetryFallback
}

func (retry *gptGatewayRetry) waitForOriginRetry(ctx context.Context) bool {
	// Keep transient gateway errors from becoming an immediate request loop.
	delay := 250 * time.Millisecond * time.Duration(1<<(retry.originRetries-1))
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}
