package middleware

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// selectPromptRoutedChannel narrows the existing authorized group/model route;
// matching a prompt never grants access to a different group or model.
func selectPromptRoutedChannel(c *gin.Context, modelName, usingGroup string, imageRequirements *model.ImageSelectionRequirements) (*model.Channel, string) {
	groups := []string{usingGroup}
	if usingGroup == "auto" {
		groups = service.GetUserAutoGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	match := service.MatchPromptRouting(c, modelName, groups)
	if match == nil {
		return nil, ""
	}
	service.SetPromptRoutingMatch(c, match)
	param := &service.RetryParam{Ctx: c, ModelName: modelName, TokenGroup: usingGroup, RequestPath: c.Request.URL.Path, ImageRequirements: imageRequirements}
	for range match.Rule.ChannelIDs {
		channel, group := service.NextPromptRoutingChannel(param)
		if channel == nil {
			break
		}
		param.SkipChannelID(channel.Id)
		acquired, err := service.TryAcquireChannelPoolLease(c, channel)
		if err != nil || !acquired {
			continue
		}
		if setupErr := SetupContextForSelectedChannel(c, channel, modelName); setupErr != nil {
			service.ReleaseCurrentChannelPoolLease(c)
			service.ReleaseCurrentProviderAccountLease(c)
			continue
		}
		if usingGroup == "auto" {
			common.SetContextKey(c, constant.ContextKeyAutoGroup, group)
		}
		service.MarkPromptRoutingChannelSelected(c, channel.Id)
		return channel, group
	}
	return nil, ""
}
