package middleware

import (
	"github.com/tidwall/gjson"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func inspectHostedTools(c *gin.Context, body []byte) error {
	if c.Request.Method != http.MethodPost {
		return nil
	}
	switch c.Request.URL.Path {
	case "/v1/messages":
		required, err := relaycommon.ClaudeHostedToolRequirements(body)
		if err != nil {
			return err
		}
		if len(required) > 0 {
			common.SetContextKey(c, constant.ContextKeyClaudeHostedTools, required)
		}
		return nil
	case "/v1/chat/completions", "/pg/chat/completions":
		if !gjson.GetBytes(body, "web_search_options").IsObject() {
			return nil
		}
		name := strings.ToLower(gjson.GetBytes(body, "model").Str)
		if strings.Contains(name, "claude") {
			common.SetContextKey(c, constant.ContextKeyClaudeHostedTools, []string{"web_search"})
		} else if common.IsGPTTextModel(name) && service.ResponsesHostedToolRoutingEnabled(common.GetContextKeyString(c, constant.ContextKeyUsingGroup)) {
			common.SetContextKey(c, constant.ContextKeyResponsesHostedTools, []string{"web_search"})
		}
		return nil
	case "/v1/responses":
		name := strings.ToLower(gjson.GetBytes(body, "model").Str)
		if strings.Contains(name, "gemini") || strings.Contains(name, "claude") || strings.Contains(name, "grok") || strings.Contains(name, "deepseek") {
			return nil
		}
	default:
		return nil
	}
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if !service.ResponsesHostedToolRoutingEnabled(group) {
		return nil
	}
	required, fileSearchStores, err := relaycommon.ResponsesHostedToolRequirements(body)
	if err != nil {
		return err
	}
	common.SetContextKey(c, constant.ContextKeyResponsesHostedToolRouting, true)
	if len(required) > 0 {
		common.SetContextKey(c, constant.ContextKeyResponsesHostedTools, required)
	}
	if len(fileSearchStores) > 0 {
		common.SetContextKey(c, constant.ContextKeyResponsesFileSearchStores, fileSearchStores)
	}
	return nil
}
