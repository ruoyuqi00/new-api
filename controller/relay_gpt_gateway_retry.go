package controller

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type gptGatewayRetryAction uint8

const (
	gptGatewayRetryLegacy gptGatewayRetryAction = iota
	gptGatewayRetryStop
	gptGatewayRetryFallback
)

// Failed unpublished GPT attempts share one reservation and a bounded retry
// window. Try other channels in the selected group before repeating the origin.
type gptGatewayRetry struct {
	active             bool
	originID           int
	originRetryAllowed bool
	group              string
	attempts           int
	settings           operation_setting.GPTRetrySetting
	deadline           time.Time
}

func newGPTGatewayRetry() gptGatewayRetry {
	return gptGatewayRetry{settings: operation_setting.GetGPTRetrySetting()}
}

func (retry *gptGatewayRetry) canDispatch(now time.Time) bool {
	return !retry.active || retry.attempts <= retry.settings.MaxRetries && now.Before(retry.deadline)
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
			// A stateful or side-effecting Responses request must not escape
			// the replay guard through the legacy status-code retry path.
			return gptGatewayRetryStop
		}
	case "/v1/chat/completions", "/v1/completions":
		if info.GPTGatewayRetryDisabled {
			return ineligible
		}
	default:
		return ineligible
	}
	if !retry.active {
		// A later legacy fallback must not restart this request's budget.
		// Keep local/channel configuration failures in their existing path.
		if retry.attempts != 1 || types.IsChannelError(failure) || !shouldRetryUnpublishedRelayOutcome(c, info, failure, remainingRetries) {
			return gptGatewayRetryLegacy
		}
		retry.active, retry.originID = true, channelID
		retry.group = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
		if retry.group == "" {
			retry.group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		}
		retry.deadline = time.Now().Add(time.Duration(retry.settings.RetryWindowSeconds) * time.Second)
	}
	if !retry.canDispatch(time.Now()) || c.Writer.Written() && !info.ResponsesStreamHeartbeatOnly ||
		!shouldRetryUnpublishedRelayOutcome(c, info, failure, remainingRetries) {
		return gptGatewayRetryStop
	}
	if channelID == retry.originID {
		// Permanent origin failures can fail over, but should not be resent
		// to the same origin when all alternatives have been exhausted. A
		// pooled credential failure may still try a different, unfailed account.
		pooledCredentialFailure := common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId) > 0 &&
			(failure.StatusCode == http.StatusUnauthorized || failure.StatusCode == http.StatusForbidden)
		retry.originRetryAllowed = failure.StatusCode >= 500 && failure.StatusCode != http.StatusNotImplemented &&
			failure.StatusCode != http.StatusHTTPVersionNotSupported && failure.StatusCode != http.StatusNetworkAuthenticationRequired ||
			failure.StatusCode == http.StatusTooManyRequests || failure.StatusCode == http.StatusConflict ||
			failure.StatusCode == http.StatusTooEarly || pooledCredentialFailure
	}
	return gptGatewayRetryFallback
}

func (retry *gptGatewayRetry) waitForRetry(ctx context.Context) bool {
	// Keep transient gateway errors from becoming an immediate request loop.
	// The deadline only gates new attempts; it must not cancel an accepted stream.
	delay := 250 * time.Millisecond * time.Duration(1<<min(max(retry.attempts-1, 0), 4))
	if ctx.Err() != nil || !retry.canDispatch(time.Now()) || time.Until(retry.deadline) <= delay {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil && retry.canDispatch(time.Now())
	}
}
