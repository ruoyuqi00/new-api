package controller

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

type tokenRequest struct {
	model.Token
	// New keys default on; omitted updates preserve the existing permission.
	AllowUserQuotaQuery *bool `json:"allow_user_quota_query"`
}

func buildMaskedTokenResponse(token *model.Token) *model.Token {
	if token == nil {
		return nil
	}
	maskedToken := *token
	maskedToken.Key = token.GetMaskedKey()
	return &maskedToken
}

func buildMaskedTokenResponses(tokens []*model.Token) []*model.Token {
	maskedTokens := make([]*model.Token, 0, len(tokens))
	for _, token := range tokens {
		maskedTokens = append(maskedTokens, buildMaskedTokenResponse(token))
	}
	return maskedTokens
}

func GetAllTokens(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)
	tokens, err := model.GetAllUserTokens(userId, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	total, _ := model.CountUserTokens(userId)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildMaskedTokenResponses(tokens))
	common.ApiSuccess(c, pageInfo)
}

func SearchTokens(c *gin.Context) {
	userId := c.GetInt("id")
	keyword := c.Query("keyword")
	token := c.Query("token")

	pageInfo := common.GetPageQuery(c)

	tokens, total, err := model.SearchUserTokens(userId, keyword, token, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildMaskedTokenResponses(tokens))
	common.ApiSuccess(c, pageInfo)
}

func GetToken(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token, err := model.GetTokenByIds(id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, buildMaskedTokenResponse(token))
}

func GetTokenCountEndpoints(c *gin.Context) {
	getTokenProtocolCapabilities(c, false)
}

func GetTokenProtocolCapabilities(c *gin.Context) {
	getTokenProtocolCapabilities(c, true)
}

func getTokenProtocolCapabilities(c *gin.Context, includeProtocols bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userID := c.GetInt("id")
	token, err := model.GetTokenByIds(id, userID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userGroup, err := model.GetUserGroup(userID, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	type endpoint struct {
		Model     string `json:"model"`
		Path      string `json:"path"`
		Tool      string `json:"tool,omitempty"`
		Method    string `json:"method,omitempty"`
		Transport string `json:"transport,omitempty"`
	}
	endpoints := make([]endpoint, 0)
	if token.Status != common.TokenStatusEnabled ||
		(token.ExpiredTime != -1 && token.ExpiredTime < common.GetTimestamp()) ||
		(!token.UnlimitedQuota && token.RemainQuota <= 0) {
		common.ApiSuccess(c, endpoints)
		return
	}
	group := userGroup
	if token.Group != "" {
		group = token.Group
		if !service.GroupInUserUsableGroups(userGroup, group) ||
			(group != "auto" && !ratio_setting.ContainsGroupRatio(group)) {
			common.ApiSuccess(c, endpoints)
			return
		}
	}
	groups := []string{group}
	if group == "auto" {
		groups = service.GetUserAutoGroup(userGroup)
	}
	abilities, err := model.GetActiveAbilitiesForGroups(groups)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	modelLimits := token.GetModelLimitsMap()
	seen := make(map[endpoint]struct{})
	advertiseTools := includeProtocols && service.ResponsesHostedToolRoutingEnabled(group)
	advertiseGPTFiles := includeProtocols && service.RelayInputFilesEnabledForGroup(group, false)
	advertiseClaudeFiles := includeProtocols && service.RelayInputFilesEnabledForGroup(group, true)
	settingsByChannel := make(map[int]dto.ChannelOtherSettings)
	requestSettingsByChannel := make(map[int]dto.ChannelSettings)
	for _, ability := range abilities {
		if ability.Model == "" || (token.ModelLimitsEnabled && !modelLimits[ratio_setting.FormatMatchingModelName(ability.Model)]) {
			continue
		}
		if path := ability.NativeTokenCountPath(); path != "" {
			if strings.Contains(path, "{model}") {
				if strings.ContainsAny(ability.Model, "/:") {
					continue
				}
				path = strings.Replace(path, "{model}", url.PathEscape(ability.Model), 1)
			}
			seen[endpoint{Model: ability.Model, Path: path}] = struct{}{}
		}
		if !includeProtocols {
			continue
		}
		if methods := geminiGenerationMethods(ability); len(methods) > 0 {
			path := "/v1beta/models/" + url.PathEscape(ability.Model)
			seen[endpoint{Model: ability.Model, Path: path, Method: http.MethodGet}] = struct{}{}
			for _, method := range methods {
				if method != "countTokens" {
					seen[endpoint{Model: ability.Model, Path: path + ":" + method, Method: http.MethodPost}] = struct{}{}
				}
			}
			route := model.Channel{Type: ability.ChannelType, OtherSettings: ability.ChannelSettings}
			if slices.Contains(methods, "generateContent") && route.SupportsGeminiInteractions() {
				seen[endpoint{Model: ability.Model, Path: geminiInteractionPath, Method: http.MethodPost}] = struct{}{}
			}
		}
		switch ability.ChannelType {
		case constant.ChannelTypeOpenAI, constant.ChannelTypeCodex, constant.ChannelTypeAnthropic:
			for _, endpointType := range common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model) {
				switch endpointType {
				case constant.EndpointTypeAnthropic, constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse, constant.EndpointTypeOpenAIResponseCompact:
					info, ok := common.GetDefaultEndpointInfo(endpointType)
					if !ok {
						continue
					}
					seen[endpoint{Model: ability.Model, Path: info.Path, Method: info.Method}] = struct{}{}
					if endpointType == constant.EndpointTypeOpenAIResponse && ability.ChannelType == constant.ChannelTypeOpenAI {
						settings, loaded := requestSettingsByChannel[ability.ChannelId]
						if !loaded {
							if common.UnmarshalJsonStr(ability.RequestSettings, &settings) != nil {
								settings = dto.ChannelSettings{}
							}
							requestSettingsByChannel[ability.ChannelId] = settings
						}
						if settings.AllowsResponsesWebSocket(ability.Model) {
							seen[endpoint{Model: ability.Model, Path: info.Path, Method: http.MethodGet, Transport: "websocket"}] = struct{}{}
						}
					}
				}
			}
			if (advertiseClaudeFiles && ability.ChannelType == constant.ChannelTypeAnthropic) || (advertiseGPTFiles && ability.ChannelType == constant.ChannelTypeOpenAI && common.IsGPTTextModel(ability.Model)) {
				seen[endpoint{Model: ability.Model, Path: "/v1/files", Method: http.MethodPost}] = struct{}{}
			}
		}
		if ability.ChannelType != constant.ChannelTypeOpenAI && ability.ChannelType != constant.ChannelTypeAnthropic && ability.ChannelType != constant.ChannelTypeGemini {
			continue
		}
		settings, loaded := settingsByChannel[ability.ChannelId]
		if !loaded {
			if ability.ChannelSettings != "" && common.UnmarshalJsonStr(ability.ChannelSettings, &settings) != nil {
				settings = dto.ChannelOtherSettings{}
			}
			settingsByChannel[ability.ChannelId] = settings
		}
		if ability.ChannelType == constant.ChannelTypeAnthropic {
			for _, tool := range []string{"web_search", "code_execution"} {
				if slices.Contains(settings.ClaudeHostedTools, tool) {
					seen[endpoint{Model: ability.Model, Path: "/v1/messages", Tool: tool}] = struct{}{}
				}
			}
			continue
		}
		if ability.ChannelType == constant.ChannelTypeGemini {
			if slices.Contains(geminiGenerationMethods(ability), "generateContent") {
				path := "/v1beta/models/" + url.PathEscape(ability.Model) + ":generateContent"
				if settings.GeminiGoogleSearch {
					seen[endpoint{Model: ability.Model, Path: path, Tool: "google_search"}] = struct{}{}
				}
				if settings.GeminiGoogleMaps {
					seen[endpoint{Model: ability.Model, Path: path, Tool: "google_maps"}] = struct{}{}
				}
				if len(settings.GeminiFileSearchStores) > 0 {
					seen[endpoint{Model: ability.Model, Path: path, Tool: "file_search"}] = struct{}{}
				}
			}
			continue
		}
		if !advertiseTools {
			continue
		}
		for _, tool := range []string{dto.BuildInToolWebSearch, dto.BuildInToolWebSearchPreview, dto.BuildInToolFileSearch, dto.BuildInToolCodeInterpreter, "image_generation", "shell"} {
			if tool == dto.BuildInToolCodeInterpreter && operation_setting.GetToolPriceForModel(tool, ability.Model) <= 0 {
				continue
			}
			if settings.SupportsResponsesHostedTool(ability.Model, tool) {
				seen[endpoint{Model: ability.Model, Path: "/v1/responses", Tool: tool}] = struct{}{}
			}
		}
	}
	for entry := range seen {
		endpoints = append(endpoints, entry)
	}
	slices.SortFunc(endpoints, func(a, b endpoint) int {
		if cmp := strings.Compare(a.Model, b.Model); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.Path, b.Path); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.Method, b.Method); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.Transport, b.Transport); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Tool, b.Tool)
	})
	common.ApiSuccess(c, endpoints)
}

func GetTokenKey(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token, err := model.GetTokenByIds(id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"key": token.GetFullKey(),
	})
}

func GetTokenStatus(c *gin.Context) {
	tokenId := c.GetInt("token_id")
	userId := c.GetInt("id")
	token, err := model.GetTokenByIds(tokenId, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	expiredAt := token.ExpiredTime
	if expiredAt == -1 {
		expiredAt = 0
	}
	c.JSON(http.StatusOK, gin.H{
		"object":          "credit_summary",
		"total_granted":   token.RemainQuota,
		"total_used":      0, // not supported currently
		"total_available": token.RemainQuota,
		"expires_at":      expiredAt * 1000,
	})
}

func GetTokenUsage(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	if authHeader == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "No Authorization header",
		})
		return
	}

	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Invalid Bearer token",
		})
		return
	}
	tokenKey := parts[1]

	token, err := model.GetTokenByKey(strings.TrimPrefix(tokenKey, "sk-"), false)
	if err != nil {
		common.SysError("failed to get token by key: " + err.Error())
		common.ApiErrorI18n(c, i18n.MsgTokenGetInfoFailed)
		return
	}
	allowUserQuotaQuery, err := model.GetTokenUserQuotaQueryPermission(token.Id, token.UserId)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgTokenGetInfoFailed)
		return
	}

	expiredAt := token.ExpiredTime
	if expiredAt == -1 {
		expiredAt = 0
	}

	data := gin.H{
		"object":               "token_usage",
		"name":                 token.Name,
		"total_granted":        token.RemainQuota + token.UsedQuota,
		"total_used":           token.UsedQuota,
		"total_available":      token.RemainQuota,
		"unlimited_quota":      token.UnlimitedQuota,
		"model_limits":         token.GetModelLimitsMap(),
		"model_limits_enabled": token.ModelLimitsEnabled,
		"expires_at":           expiredAt,
	}
	if allowUserQuotaQuery {
		userQuota, err := model.GetUserQuota(token.UserId, false)
		if err != nil {
			common.ApiErrorI18n(c, i18n.MsgTokenGetInfoFailed)
			return
		}
		userUsedQuota, err := model.GetUserUsedQuota(token.UserId)
		if err != nil {
			common.ApiErrorI18n(c, i18n.MsgTokenGetInfoFailed)
			return
		}
		data["user_quota"] = gin.H{"total_available": userQuota, "total_used": userUsedQuota}
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    true,
		"message": "ok",
		"data":    data,
	})
}

func AddToken(c *gin.Context) {
	request := tokenRequest{}
	err := c.ShouldBindJSON(&request)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token := request.Token
	if len(token.Name) > 50 {
		common.ApiErrorI18n(c, i18n.MsgTokenNameTooLong)
		return
	}
	// 非无限额度时，检查额度值是否超出有效范围
	if !token.UnlimitedQuota {
		if token.RemainQuota < 0 {
			common.ApiErrorI18n(c, i18n.MsgTokenQuotaNegative)
			return
		}
		maxQuotaValue := int((1000000000 * common.QuotaPerUnit))
		if token.RemainQuota > maxQuotaValue {
			common.ApiErrorI18n(c, i18n.MsgTokenQuotaExceedMax, map[string]any{"Max": maxQuotaValue})
			return
		}
	}
	// 检查用户令牌数量是否已达上限
	maxTokens := operation_setting.GetMaxUserTokens()
	count, err := model.CountUserTokens(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if int(count) >= maxTokens {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("已达到最大令牌数量限制 (%d)", maxTokens),
		})
		return
	}
	key, err := common.GenerateKey()
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgTokenGenerateFailed)
		common.SysLog("failed to generate token key: " + err.Error())
		return
	}
	cleanToken := model.Token{
		UserId:              c.GetInt("id"),
		Name:                token.Name,
		Key:                 key,
		CreatedTime:         common.GetTimestamp(),
		AccessedTime:        common.GetTimestamp(),
		ExpiredTime:         token.ExpiredTime,
		RemainQuota:         token.RemainQuota,
		UnlimitedQuota:      token.UnlimitedQuota,
		ModelLimitsEnabled:  token.ModelLimitsEnabled,
		ModelLimits:         token.ModelLimits,
		AllowIps:            token.AllowIps,
		Group:               token.Group,
		CrossGroupRetry:     token.CrossGroupRetry,
		AllowUserQuotaQuery: request.AllowUserQuotaQuery == nil || *request.AllowUserQuotaQuery,
	}
	err = cleanToken.Insert()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func DeleteToken(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	err := model.DeleteTokenById(id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func UpdateToken(c *gin.Context) {
	userId := c.GetInt("id")
	statusOnly := c.Query("status_only")
	request := tokenRequest{}
	err := c.ShouldBindJSON(&request)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token := request.Token
	if len(token.Name) > 50 {
		common.ApiErrorI18n(c, i18n.MsgTokenNameTooLong)
		return
	}
	if !token.UnlimitedQuota {
		if token.RemainQuota < 0 {
			common.ApiErrorI18n(c, i18n.MsgTokenQuotaNegative)
			return
		}
		maxQuotaValue := int((1000000000 * common.QuotaPerUnit))
		if token.RemainQuota > maxQuotaValue {
			common.ApiErrorI18n(c, i18n.MsgTokenQuotaExceedMax, map[string]any{"Max": maxQuotaValue})
			return
		}
	}
	cleanToken, err := model.GetTokenByIds(token.Id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if token.Status == common.TokenStatusEnabled {
		if cleanToken.Status == common.TokenStatusExpired && cleanToken.ExpiredTime <= common.GetTimestamp() && cleanToken.ExpiredTime != -1 {
			common.ApiErrorI18n(c, i18n.MsgTokenExpiredCannotEnable)
			return
		}
		if cleanToken.Status == common.TokenStatusExhausted && cleanToken.RemainQuota <= 0 && !cleanToken.UnlimitedQuota {
			common.ApiErrorI18n(c, i18n.MsgTokenExhaustedCannotEable)
			return
		}
	}
	if statusOnly != "" {
		cleanToken.Status = token.Status
	} else {
		// If you add more fields, please also update token.Update()
		cleanToken.Name = token.Name
		cleanToken.ExpiredTime = token.ExpiredTime
		cleanToken.RemainQuota = token.RemainQuota
		cleanToken.UnlimitedQuota = token.UnlimitedQuota
		cleanToken.ModelLimitsEnabled = token.ModelLimitsEnabled
		cleanToken.ModelLimits = token.ModelLimits
		cleanToken.AllowIps = token.AllowIps
		if request.AllowUserQuotaQuery != nil {
			cleanToken.AllowUserQuotaQuery = *request.AllowUserQuotaQuery
		}
		cleanToken.Group = token.Group
		cleanToken.CrossGroupRetry = token.CrossGroupRetry
	}
	err = cleanToken.Update()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    buildMaskedTokenResponse(cleanToken),
	})
}

type TokenBatch struct {
	Ids []int `json:"ids"`
}

func DeleteTokenBatch(c *gin.Context) {
	tokenBatch := TokenBatch{}
	if err := c.ShouldBindJSON(&tokenBatch); err != nil || len(tokenBatch.Ids) == 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	userId := c.GetInt("id")
	count, err := model.BatchDeleteTokens(tokenBatch.Ids, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    count,
	})
}

func GetTokenKeysBatch(c *gin.Context) {
	tokenBatch := TokenBatch{}
	if err := c.ShouldBindJSON(&tokenBatch); err != nil || len(tokenBatch.Ids) == 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if len(tokenBatch.Ids) > 100 {
		common.ApiErrorI18n(c, i18n.MsgBatchTooMany, map[string]any{"Max": 100})
		return
	}
	userId := c.GetInt("id")
	tokens, err := model.GetTokenKeysByIds(tokenBatch.Ids, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	keysMap := make(map[int]string)
	for _, t := range tokens {
		keysMap[t.Id] = t.GetFullKey()
	}
	common.ApiSuccess(c, gin.H{"keys": keysMap})
}
