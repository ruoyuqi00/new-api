package middleware

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func inspectResponsesHostedTools(c *gin.Context, body []byte) error {
	if c.Request.Method != http.MethodPost || c.Request.URL.Path != "/v1/responses" {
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
