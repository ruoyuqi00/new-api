package service

import (
	"encoding/hex"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const relayProviderResourceContextKey = "relay_provider_resource"

func BindRelayProviderResource(c *gin.Context, resource *model.RelayProviderResource) {
	c.Set(relayProviderResourceContextKey, resource)
}

func BoundRelayProviderResource(c *gin.Context) *model.RelayProviderResource {
	value, _ := c.Get(relayProviderResourceContextKey)
	resource, _ := value.(*model.RelayProviderResource)
	return resource
}

func RelayProviderCredentialFingerprint(c *gin.Context) string {
	identity, _ := common.Marshal([]any{
		common.GetContextKeyString(c, constant.ContextKeyChannelBaseUrl),
		common.GetContextKeyString(c, constant.ContextKeyChannelKey),
		common.GetContextKeyString(c, constant.ContextKeyChannelOrganization),
		c.GetString("api_version"),
		c.GetString("region"),
	})
	// Header overrides may include a credential different from the channel key.
	headers, _ := common.GetContextKey(c, constant.ContextKeyChannelHeaderOverride)
	rawHeaders, _ := common.Marshal(headers)
	return hex.EncodeToString(common.Sha256Raw(append(identity, rawHeaders...)))
}
