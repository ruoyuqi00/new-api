package middleware

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type ModelRequest struct {
	Model       string `json:"model"`
	Group       string `json:"group,omitempty"`
	Size        string `json:"size,omitempty"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		defer service.ReleaseUnusedPromptRoutingUsage(c)
		var channel *model.Channel
		tokenCountRequest := relayconstant.IsTokenCountPath(c.Request.URL.Path)
		channelId, ok := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
		specificChannelRequested := ok
		selectedByAffinity := false
		channelContextReady := false
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		requiredTools := common.GetContextKeyStringSlice(c, constant.ContextKeyResponsesHostedTools)
		fileSearchStores := common.GetContextKeyStringSlice(c, constant.ContextKeyResponsesFileSearchStores)
		claudeTools := common.GetContextKeyStringSlice(c, constant.ContextKeyClaudeHostedTools)
		geminiTools, _ := common.GetContextKeyType[dto.GeminiToolRequirements](c, constant.ContextKeyGeminiToolRequirements)
		imageRequirements, imageRequirementsErr := imageSelectionRequirementsForRequest(c.Request.URL.Path, modelRequest)
		if imageRequirementsErr != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, imageRequirementsErr.Error(), types.ErrorCodeInvalidRequest)
			return
		}
		if imageRequirements != nil {
			common.SetContextKey(c, constant.ContextKeyImageSelectionRequirements, imageRequirements)
		}
		if ok {
			id, err := strconv.Atoi(channelId.(string))
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			channel, err = model.GetChannelById(id, true)
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			if channel.Status != common.ChannelStatusEnabled {
				abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorChannelDisabled))
				return
			}
			if tokenCountRequest && !channel.SupportsNativeTokenCount(c.Request.URL.Path) {
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "token counting is not enabled for this channel", types.ErrorCodeModelNotFound)
				return
			}
			if relayconstant.IsCustomGeminiModelAction(c.Request.URL.Path) && !channelSupportsRequestPath(channel, c.Request.URL.Path) {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "the selected channel does not support this Gemini model action", types.ErrorCodeInvalidRequest)
				return
			}
			if !channel.SupportsClaudeHostedTools(claudeTools) {
				abortWithOpenAiMessage(c, http.StatusForbidden, "Claude hosted tool is not enabled on the selected channel", types.ErrorCodeInvalidRequest)
				return
			}
			if !channel.SupportsGeminiTools(geminiTools) {
				abortWithOpenAiMessage(c, http.StatusForbidden, "Gemini tool or file search store is not enabled on the selected channel", types.ErrorCodeInvalidRequest)
				return
			}
			if !channel.SupportsResponsesHostedTools(modelRequest.Model, requiredTools, fileSearchStores) {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "the selected channel does not support the requested Responses tools", types.ErrorCodeInvalidRequest)
				return
			}
			if imageRequirements != nil && !model.ChannelSupportsImageRequest(channel, modelRequest.Model, *imageRequirements) {
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "no channel supports the requested image dimensions", types.ErrorCodeModelNotFound)
				return
			}
		} else {
			// Select a channel for the user
			// check token model mapping
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			if modelLimitEnable {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				matchName := ratio_setting.FormatMatchingModelName(modelRequest.Model) // match gpts & thinking-*
				if _, ok := tokenModelLimit[matchName]; !ok {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": modelRequest.Model}))
					return
				}
			}

			if shouldSelectChannel {
				if modelRequest.Model == "" {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
					return
				}
				var selectGroup string
				usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
				// check path is /pg/chat/completions
				if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") {
					playgroundRequest := &dto.PlayGroundRequest{}
					err = common.UnmarshalBodyReusable(c, playgroundRequest)
					if err != nil {
						abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidPlayground, map[string]any{"Error": err.Error()}))
						return
					}
					if playgroundRequest.Group != "" {
						if !service.GroupInUserUsableGroups(usingGroup, playgroundRequest.Group) && playgroundRequest.Group != usingGroup {
							abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
							return
						}
						usingGroup = playgroundRequest.Group
						common.SetContextKey(c, constant.ContextKeyUsingGroup, usingGroup)
					}
				}

				var preferredChannelID int
				var affinityFound bool
				if !tokenCountRequest {
					preferredChannelID, affinityFound = service.GetPreferredChannelByAffinity(c, modelRequest.Model, usingGroup)
				}
				socketSession := relaycommon.ResponsesWebSocketSessionFromContext(c.Request.Context())
				pinnedSocket := socketSession != nil && socketSession.PinnedChannelID() > 0
				if pinnedSocket {
					channel, selectGroup, err = responsesSocketPinnedChannel(c, socketSession.PinnedChannelID(), usingGroup, modelRequest.Model)
					if err != nil {
						abortWithOpenAiMessage(c, http.StatusForbidden, err.Error(), types.ErrorCodeInvalidRequest)
						return
					}
					selectedByAffinity = true
				} else if !tokenCountRequest && socketSession == nil {
					channel, selectGroup = selectPromptRoutedChannel(c, modelRequest.Model, usingGroup, imageRequirements)
					channelContextReady = channel != nil
				}
				if channel == nil && affinityFound {
					affinityUsable := false
					affinityTemporarilyUnavailable := false
					affinityRequestIncompatible := false
					preferred, err := model.CacheGetChannel(preferredChannelID)
					if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled &&
						channelSupportsRequestPath(preferred, c.Request.URL.Path) {
						if (socketSession != nil && !preferred.SupportsResponsesSocket(modelRequest.Model)) ||
							!preferred.SupportsClaudeHostedTools(claudeTools) || !preferred.SupportsGeminiTools(geminiTools) ||
							!preferred.SupportsResponsesHostedTools(modelRequest.Model, requiredTools, fileSearchStores) ||
							(imageRequirements != nil && !model.ChannelSupportsImageRequest(preferred, modelRequest.Model, *imageRequirements)) {
							affinityRequestIncompatible = true
						} else {
							if usingGroup == "auto" {
								userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
								autoGroups := service.GetUserAutoGroup(userGroup)
								for _, g := range autoGroups {
									if model.IsChannelEnabledForGroupModel(g, modelRequest.Model, preferred.Id) {
										if !model.ChannelProtocolAffinityAllowed(preferred, g, modelRequest.Model, c.Request.URL.Path) {
											affinityRequestIncompatible = true
											break
										}
										if service.IsChannelPoolTemporarilyUnavailableWithContext(c, preferred, g, modelRequest.Model) {
											affinityTemporarilyUnavailable = true
											continue
										}
										selectGroup = g
										common.SetContextKey(c, constant.ContextKeyAutoGroup, g)
										channel = preferred
										affinityUsable = true
										selectedByAffinity = true
										service.MarkChannelAffinityUsed(c, g, preferred.Id)
										break
									}
								}
							} else if model.IsChannelEnabledForGroupModel(usingGroup, modelRequest.Model, preferred.Id) {
								if !model.ChannelProtocolAffinityAllowed(preferred, usingGroup, modelRequest.Model, c.Request.URL.Path) {
									affinityRequestIncompatible = true
								} else if service.IsChannelPoolTemporarilyUnavailableWithContext(c, preferred, usingGroup, modelRequest.Model) {
									affinityTemporarilyUnavailable = true
								} else {
									channel = preferred
									selectGroup = usingGroup
									affinityUsable = true
									selectedByAffinity = true
									service.MarkChannelAffinityUsed(c, usingGroup, preferred.Id)
								}
							}
						}
					}
					if !affinityUsable && !affinityTemporarilyUnavailable && !affinityRequestIncompatible && !service.ShouldKeepChannelAffinityOnChannelDisabled() {
						service.ClearCurrentChannelAffinityCache(c)
					}
				}

				if channel != nil && selectedByAffinity {
					acquired, acquireErr := service.TryAcquireChannelPoolLease(c, channel)
					if acquireErr != nil {
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, acquireErr.Error(), types.ErrorCodeGetChannelFailed)
						return
					}
					if !acquired {
						channel = nil
						selectedByAffinity = false
					} else if setupErr := SetupContextForSelectedChannel(c, channel, modelRequest.Model); setupErr != nil {
						service.ReleaseCurrentChannelPoolLease(c)
						channel = nil
						selectedByAffinity = false
					} else {
						channelContextReady = true
					}
				}

				if channel == nil {
					if pinnedSocket {
						abortWithOpenAiMessage(c, http.StatusTooManyRequests, "Responses WebSocket channel is unavailable; reconnect", types.ErrorCodeGetChannelFailed)
						return
					}
					retryParam := &service.RetryParam{
						Ctx:               c,
						ModelName:         modelRequest.Model,
						TokenGroup:        usingGroup,
						RequestPath:       c.Request.URL.Path,
						Retry:             common.GetPointer(0),
						ImageRequirements: imageRequirements,
					}
					poolFullSeen := false
					setupRejectedSeen := false
					for attempts := 0; attempts < 32; attempts++ {
						channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(retryParam)
						if err != nil {
							showGroup := usingGroup
							if usingGroup == "auto" {
								showGroup = fmt.Sprintf("auto(%s)", selectGroup)
							}
							message := i18n.T(c, i18n.MsgDistributorGetChannelFailed, map[string]any{"Group": showGroup, "Model": modelRequest.Model, "Error": err.Error()})
							// 如果错误，但是渠道不为空，说明是数据库一致性问题
							//if channel != nil {
							//	common.SysError(fmt.Sprintf("渠道不存在：%d", channel.Id))
							//	message = "数据库一致性已被破坏，请联系管理员"
							//}
							abortWithOpenAiMessage(c, http.StatusServiceUnavailable, message, types.ErrorCodeModelNotFound)
							return
						}
						if channel == nil {
							if len(claudeTools) > 0 && !poolFullSeen && !setupRejectedSeen {
								abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "no channel in this group allows the requested Claude hosted tools", types.ErrorCodeModelNotFound)
								return
							}
							if geminiTools.Restricted() && !poolFullSeen && !setupRejectedSeen {
								abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "no available channel in this group allows the requested Gemini tools or file search stores", types.ErrorCodeModelNotFound)
								return
							}
							if len(requiredTools) > 0 && !poolFullSeen && !setupRejectedSeen {
								abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "no channel in the current group can serve the requested Responses tools for this model", types.ErrorCodeResponsesToolsUnavailable)
								return
							}
							if tokenCountRequest && !poolFullSeen && !setupRejectedSeen {
								abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "no native token counting channel is enabled for this model in the current group", types.ErrorCodeModelNotFound)
								return
							}
							abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": usingGroup, "Model": modelRequest.Model}), types.ErrorCodeModelNotFound)
							return
						}
						acquired, acquireErr := service.TryAcquireChannelPoolLease(c, channel)
						if acquireErr != nil {
							abortWithOpenAiMessage(c, http.StatusServiceUnavailable, acquireErr.Error(), types.ErrorCodeGetChannelFailed)
							return
						}
						if acquired {
							if setupErr := SetupContextForSelectedChannel(c, channel, modelRequest.Model); setupErr != nil {
								setupRejectedSeen = true
								service.ReleaseCurrentChannelPoolLease(c)
								retryParam.SkipChannelID(channel.Id)
								channel = nil
								continue
							}
							channelContextReady = true
							break
						}
						poolFullSeen = true
						retryParam.SkipChannelID(channel.Id)
						channel = nil
					}
					if channel == nil {
						if setupRejectedSeen {
							abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "no candidate channel passed setup checks", types.ErrorCodeGetChannelFailed)
							return
						}
						if poolFullSeen {
							abortWithOpenAiMessage(c, http.StatusTooManyRequests, "all candidate channels are at their configured concurrency limit", types.ErrorCodeGetChannelFailed)
							return
						}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": usingGroup, "Model": modelRequest.Model}), types.ErrorCodeModelNotFound)
						return
					}
				}
			}
		}
		if channel != nil && specificChannelRequested {
			acquired, acquireErr := service.TryAcquireChannelPoolLease(c, channel)
			if acquireErr != nil {
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, acquireErr.Error(), types.ErrorCodeGetChannelFailed)
				return
			}
			if !acquired {
				abortWithOpenAiMessage(c, http.StatusTooManyRequests, service.NewChannelPoolFullError(channel).Error(), types.ErrorCodeGetChannelFailed)
				return
			}
		}
		if relaycommon.ResponsesWebSocketSessionFromContext(c.Request.Context()) != nil && channel != nil &&
			!channel.SupportsResponsesSocket(modelRequest.Model) {
			service.ReleaseCurrentChannelPoolLease(c)
			abortWithOpenAiMessage(c, http.StatusBadRequest, "Responses WebSocket is not enabled for this channel", types.ErrorCodeInvalidRequest)
			return
		}
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
		if channel != nil && !channelContextReady {
			if setupErr := SetupContextForSelectedChannel(c, channel, modelRequest.Model); setupErr != nil {
				service.ReleaseCurrentChannelPoolLease(c)
				abortWithOpenAiError(c, setupErr)
				return
			}
			channelContextReady = true
		}
		if channelContextReady {
			service.MarkPromptRoutingChannelSelected(c, channel.Id)
			defer service.ReleaseCurrentChannelPoolLease(c)
		}
		c.Next()
		if !tokenCountRequest && channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest {
			service.RecordChannelAffinity(c, channel.Id)
		}
	}
}

func responsesSocketPinnedChannel(c *gin.Context, channelID int, group, modelName string) (*model.Channel, string, error) {
	channel, err := model.CacheGetChannel(channelID)
	if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled || !channel.SupportsResponsesSocket(modelName) {
		return nil, "", errors.New("Responses WebSocket channel is unavailable; reconnect")
	}
	requiredTools := common.GetContextKeyStringSlice(c, constant.ContextKeyResponsesHostedTools)
	fileSearchStores := common.GetContextKeyStringSlice(c, constant.ContextKeyResponsesFileSearchStores)
	if !channel.SupportsResponsesHostedTools(modelName, requiredTools, fileSearchStores) {
		return nil, "", errors.New("the pinned Responses WebSocket channel cannot serve the requested tools")
	}
	groups := []string{group}
	if group == "auto" {
		groups = service.GetUserAutoGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	for _, candidate := range groups {
		if !model.IsChannelEnabledForGroupModel(candidate, modelName, channelID) ||
			!model.ChannelProtocolAffinityAllowed(channel, candidate, modelName, c.Request.URL.Path) {
			continue
		}
		if group == "auto" {
			common.SetContextKey(c, constant.ContextKeyAutoGroup, candidate)
		}
		return channel, candidate, nil
	}
	return nil, "", errors.New("Responses WebSocket channel cannot serve this model in the current group; reconnect")
}

// channelSupportsRequestPath reports whether a channel can serve the request path.
// Custom Gemini actions require an explicitly configured Advanced Custom route.
func channelSupportsRequestPath(channel *model.Channel, requestPath string) bool {
	if channel == nil {
		return false
	}
	if relayconstant.IsGeminiInteractionsPath(requestPath) {
		return channel.SupportsGeminiInteractions()
	}
	if channel.Type != constant.ChannelTypeAdvancedCustom {
		return !relayconstant.IsCustomGeminiModelAction(requestPath)
	}
	config := channel.GetOtherSettings().AdvancedCustom
	return config != nil && config.SupportsPath(requestPath)
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	contentType := c.ContentType()
	path := c.Request.URL.Path
	if contentType == "application/json" || (path == "/v1/responses" || path == "/v1/messages" || path == "/v1/chat/completions") && (contentType != "application/x-www-form-urlencoded" && contentType != "multipart/form-data") {
		modelRequest, err := getModelFromJSONBody(c)
		if err != nil {
			return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
		}
		return modelRequest, nil
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	requestBody, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	if !gjson.ValidBytes(requestBody) {
		return nil, errors.New("invalid JSON request body")
	}
	if err := inspectHostedTools(c, requestBody); err != nil {
		return nil, err
	}

	values := gjson.GetManyBytes(requestBody, "model", "group", "size", "aspect_ratio")
	model, err := getJSONStringValue(values[0], "model")
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.ToLower(model), "gemini") && (c.Request.URL.Path == "/v1/chat/completions" || c.Request.URL.Path == "/v1/responses") {
		google := gjson.GetBytes(requestBody, "extra_body.google")
		var required dto.GeminiToolRequirements
		if google.Exists() && c.Request.URL.Path == "/v1/chat/completions" {
			required, err = relaycommon.GeminiToolRequirements([]byte(google.Raw), false)
			if err != nil {
				return nil, err
			}
		}
		for _, tool := range gjson.GetBytes(requestBody, "tools").Array() {
			fn := tool.Get("function")
			if c.Request.URL.Path == "/v1/responses" && tool.Get("type").Str == "function" {
				fn = tool
			}
			if fn.Get("name").Str == "googleSearch" && !fn.Get("parameters").Exists() && fn.Get("description").Str == "" {
				required.GoogleSearch = true
			}
		}
		if required.Restricted() {
			common.SetContextKey(c, constant.ContextKeyGeminiToolRequirements, required)
		}
	}
	group, err := getJSONStringValue(values[1], "group")
	if err != nil {
		return nil, err
	}
	size, err := getJSONStringValue(values[2], "size")
	if err != nil {
		return nil, err
	}
	aspectRatio, err := getJSONStringValue(values[3], "aspect_ratio")
	if err != nil {
		return nil, err
	}

	if _, seekErr := storage.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	c.Request.Body = io.NopCloser(storage)

	return &ModelRequest{
		Model:       model,
		Group:       group,
		Size:        size,
		AspectRatio: aspectRatio,
	}, nil
}

func imageSelectionRequirementsForRequest(path string, request *ModelRequest) (*model.ImageSelectionRequirements, error) {
	if request == nil || (!strings.HasPrefix(path, "/v1/images/generations") && !strings.HasPrefix(path, "/v1/images/edits")) {
		return nil, nil
	}
	var aspectRatio *string
	if request.AspectRatio != "" {
		aspectRatio = &request.AspectRatio
	}
	return model.BuildImageSelectionRequirements(&dto.ImageRequest{Model: request.Model, Size: request.Size, AspectRatio: aspectRatio})
}

func getJSONStringValue(result gjson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == gjson.Null {
		return "", nil
	}
	if result.Type != gjson.String {
		return "", fmt.Errorf("field %s must be a string", field)
	}
	return result.String(), nil
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := dto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorInvalidMidjourney, map[string]any{"Error": err.Error()}))
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/suno/") {
		relayMode := relayconstant.Path2RelaySuno(c.Request.Method, c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeSunoFetch ||
			relayMode == relayconstant.RelayModeSunoFetchByID {
			shouldSelectChannel = false
		} else {
			modelName := service.CoverTaskActionToModelName(constant.TaskPlatformSuno, c.Param("action"))
			modelRequest.Model = modelName
		}
		c.Set("platform", string(constant.TaskPlatformSuno))
		c.Set("relay_mode", relayMode)
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/music/") && (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
		shouldSelectChannel = false
		modelRequest.Model = getTaskOriginModelName(c)
	} else if c.Request.URL.Path == "/v1/music" || c.Request.URL.Path == "/v1/music/quote" || (c.Request.Method == http.MethodPost && c.Request.URL.Path == "/v1/audio/voices") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest = *req
		c.Set("platform", string(constant.TaskPlatformMusic))
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest = *req
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest = *req
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		action := relayconstant.GeminiModelAction(c.Request.URL.Path)
		if action == "generateContent" || action == "streamGenerateContent" {
			storage, err := common.GetBodyStorage(c)
			if err != nil {
				return nil, false, err
			}
			body, err := storage.Bytes()
			if err != nil {
				return nil, false, err
			}
			required, err := relaycommon.GeminiToolRequirements(body, false)
			if err != nil {
				return nil, false, err
			}
			if required.Restricted() {
				common.SetContextKey(c, constant.ContextKeyGeminiToolRequirements, required)
			}
			c.Request.Body = io.NopCloser(storage)
		}
		if modelName != "" {
			modelRequest.Model = modelName
		}
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest = *req
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		modelRequest.Model = c.Query("model")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if err == nil && req != nil {
				modelRequest = *req
			}
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/audio") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/speech") {

			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/translations") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") {
		// playground chat completions
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest = *req
		common.SetContextKey(c, constant.ContextKeyTokenGroup, modelRequest.Group)
	}

	if strings.HasPrefix(c.Request.URL.Path, "/v1/responses/compact") && modelRequest.Model != "" {
		modelRequest.Model = ratio_setting.WithCompactModelSuffix(modelRequest.Model)
	}
	return &modelRequest, shouldSelectChannel, nil
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	if !common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) {
		return ""
	}

	taskId := c.Param("task_id")
	if taskId == "" {
		// jimeng adapter
		taskId = c.GetString("task_id")
	}
	if taskId == "" {
		return ""
	}

	userId := c.GetInt("id")
	if task, exist, err := model.GetByTaskId(userId, taskId); err == nil && exist && task != nil {
		return task.Properties.OriginModelName
	}
	return ""
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	c.Set("original_model", modelName) // for retry
	common.SetContextKey(c, constant.ContextKeyAccountPoolId, 0)
	common.SetContextKey(c, constant.ContextKeyProviderAccountId, 0)
	common.SetContextKey(c, constant.ContextKeyProviderAccountName, "")
	common.SetContextKey(c, constant.ContextKeyProviderAccountCooldown, 0)
	if channel == nil {
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if service.RequiresNativeClaudeFiles(c) && channel.Type != constant.ChannelTypeAnthropic {
		return types.NewErrorWithStatusCode(errors.New("Claude Files requires a native Claude channel"), types.ErrorCodeInvalidRequest, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	if relayconstant.IsGeminiInteractionsPath(c.Request.URL.Path) && !channel.SupportsGeminiInteractions() {
		return types.NewErrorWithStatusCode(errors.New("Gemini Interactions is not enabled for the selected channel"), types.ErrorCodeInvalidRequest, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, channel.GetOtherSettings())
	paramOverride := channel.GetParamOverride()
	headerOverride := channel.GetHeaderOverride()
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	if nil != channel.OpenAIOrganization && *channel.OpenAIOrganization != "" {
		common.SetContextKey(c, constant.ContextKeyChannelOrganization, *channel.OpenAIOrganization)
	}
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	accountRoute, accountPoolBound, accountError := service.ResolveChannelProviderAccount(c, channel)
	if accountError != nil {
		return accountError
	}
	key := ""
	if accountPoolBound {
		key = accountRoute.Credential
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	} else if resource := service.BoundRelayProviderResource(c); resource != nil && channel.ChannelInfo.IsMultiKey {
		index := resource.ChannelKeyIndex
		keys := channel.GetKeys()
		status := channel.ChannelInfo.MultiKeyStatusList[index]
		if index < 0 || index >= len(keys) || (status != 0 && status != common.ChannelStatusEnabled) {
			return types.NewErrorWithStatusCode(errors.New("the bound channel key is disabled"), types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
		key = keys[index]
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		var index int
		var newAPIError *types.NewAPIError
		key, index, newAPIError = channel.GetNextEnabledKey()
		if newAPIError != nil {
			return newAPIError
		}
		if channel.ChannelInfo.IsMultiKey {
			common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
			common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
		} else {
			// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
			common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
		}
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	baseURL := channel.GetBaseURL()
	modelMapping := channel.GetModelMapping()
	if accountPoolBound {
		if accountRoute.BaseURL != "" {
			baseURL = accountRoute.BaseURL
		}
		if accountRoute.ModelMapping != "" {
			modelMapping = accountRoute.ModelMapping
		}
	}
	if channel.Type == constant.ChannelTypeXai && strings.HasPrefix(strings.TrimSpace(key), "{") &&
		(baseURL == "" || strings.EqualFold(strings.TrimRight(baseURL, "/"), "https://api.x.ai") || strings.EqualFold(strings.TrimRight(baseURL, "/"), "https://api.x.ai/v1")) {
		baseURL = constant.GrokOAuthBaseURL
	}
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, baseURL)
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, modelMapping)

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	if resource := service.BoundRelayProviderResource(c); resource != nil &&
		(common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId) != resource.ProviderAccountID ||
			service.RelayProviderCredentialFingerprint(c) != resource.CredentialFingerprint) {
		return types.NewErrorWithStatusCode(errors.New("the bound upstream credential is unavailable"), types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// 查找 ":" 的位置，模型名在 ":" 之前
	colonIndex := strings.Index(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}
