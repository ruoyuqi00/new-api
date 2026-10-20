package service

import (
	"encoding/hex"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Existing client identity fields are claims, not authenticated individual
// identities. Absent or recognizable session-only IDs share the owner budget.
func promptRoutingCustomerIdentity(body []byte) (string, string) {
	for _, path := range []string{"safety_identifier", "user", "metadata.user_id"} {
		result := gjson.GetBytes(body, path)
		if result.Type != gjson.String {
			continue
		}
		value := strings.TrimSpace(result.String())
		source := path
		if path == "metadata.user_id" && strings.HasPrefix(value, "{") {
			if !gjson.Valid(value) {
				continue
			}
			account := gjson.Get(value, "account_uuid")
			if account.Type != gjson.String {
				continue
			}
			value = strings.TrimSpace(account.String())
			source = "metadata.account_id"
		}
		if path == "metadata.user_id" && strings.Contains(value, "_session_") {
			before, _, _ := strings.Cut(value, "_session_")
			_, account, found := strings.Cut(before, "_account_")
			if !found {
				continue
			}
			value = account
			source = "metadata.account_id"
		}
		if value == "" || len(value) > 512 || value == "00000000-0000-0000-0000-000000000000" ||
			strings.HasPrefix(value, "session_") || strings.HasPrefix(value, "sess_") || strings.HasPrefix(value, "thread_") || strings.HasPrefix(value, "conv_") || strings.HasPrefix(value, "resp_") {
			continue
		}
		return source, hex.EncodeToString(common.Sha256Raw([]byte(source + "\x00" + value)))
	}
	return "account", hex.EncodeToString(common.Sha256Raw([]byte("account")))
}

func reservePromptRoutingUsage(c *gin.Context, match *PromptRouteMatch) bool {
	if !match.Rule.LimitEnabled || match.usageReserved || match.SelectedChannelID > 0 {
		return true
	}
	if match.LimitBypassReason != "" {
		return false
	}
	ownerID := common.GetContextKeyInt(c, constant.ContextKeyUserId)
	if ownerID <= 0 {
		match.LimitBypassReason = "missing_owner"
		return false
	}
	storage, err := common.GetBodyStorage(c)
	var body []byte
	if err == nil {
		body, _ = storage.Bytes()
	}
	match.IdentitySource, match.subjectHash = promptRoutingCustomerIdentity(body)
	allowed, err := model.AcquirePromptRoutingUsage(ownerID, match.Rule.ID, match.subjectHash, match.Rule.MaxRequests)
	if err != nil {
		common.SysError("prompt routing quota unavailable; using normal routing: " + err.Error())
		match.LimitBypassReason = "storage_error"
		return false
	}
	if !allowed {
		match.LimitBypassReason = "limit_reached"
		return false
	}
	match.usageOwnerID, match.usageReserved = ownerID, true
	return true
}

// ReleaseUnusedPromptRoutingUsage returns a reservation if every preferred
// target failed setup. Requests that entered a target count once, even if the
// upstream later fails; internal retries do not consume another allowance.
func ReleaseUnusedPromptRoutingUsage(c *gin.Context) {
	match := GetPromptRoutingMatch(c)
	if match == nil || !match.usageReserved || match.SelectedChannelID > 0 {
		return
	}
	match.usageReserved = false
	if err := model.ReleasePromptRoutingUsage(match.usageOwnerID, match.Rule.ID, match.subjectHash); err != nil {
		common.SysError("prompt routing unused quota release failed: " + err.Error())
	}
}
