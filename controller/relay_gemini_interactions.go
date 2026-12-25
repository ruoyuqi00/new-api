package controller

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"gorm.io/gorm"
)

const (
	geminiInteractionKind = "gemini_interaction"
	geminiInteractionPath = "/v1beta/interactions"
	geminiInteractionTTL  = 55 * 24 * time.Hour
)

func PrepareGeminiInteraction(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var body []byte
	var parentID, requestedModel string
	if c.Request.Method == http.MethodPost {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			status := http.StatusBadRequest
			if common.IsRequestBodyTooLargeError(err) {
				status = http.StatusRequestEntityTooLarge
			}
			geminiInteractionError(c, status, "invalid interaction request body")
			return
		}
		body, err = storage.Bytes()
		if err != nil {
			geminiInteractionError(c, http.StatusBadRequest, "invalid interaction request body")
			return
		}
		requestedModel, parentID, _, err = validateGeminiInteraction(body)
		if err != nil {
			geminiInteractionError(c, http.StatusBadRequest, err.Error())
			return
		}
		required, err := relaycommon.GeminiToolRequirements(body, true)
		if err != nil {
			geminiInteractionError(c, http.StatusBadRequest, err.Error())
			return
		}
		if required.Restricted() {
			common.SetContextKey(c, constant.ContextKeyGeminiToolRequirements, required)
		}
		c.Request.Header.Set("Content-Type", "application/json")
	}

	id := c.Param("id")
	if parentID != "" {
		id = parentID
	}
	if id == "" {
		// Use ordinary model selection, including group permissions, provider
		// account routing, channel health and concurrency limits.
		middleware.Distribute()(c)
		return
	}
	userID := common.GetContextKeyInt(c, constant.ContextKeyUserId)
	tokenID := common.GetContextKeyInt(c, constant.ContextKeyTokenId)
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	resource, err := model.GetRelayProviderResource(c.Request.Context(), geminiInteractionKind, id, userID, tokenID, group)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		geminiInteractionError(c, http.StatusNotFound, "interaction not found")
		return
	}
	if err != nil {
		geminiInteractionError(c, http.StatusServiceUnavailable, "interaction storage is unavailable")
		return
	}
	if requestedModel != "" && requestedModel != resource.ModelName {
		geminiInteractionError(c, http.StatusBadRequest, "model must match the previous interaction")
		return
	}
	groups := []string{group}
	if group == "auto" {
		groups = service.GetUserAutoGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	modelLimits, _ := common.GetContextKeyType[map[string]bool](c, constant.ContextKeyTokenModelLimit)
	if !slices.Contains(groups, resource.RouteGroup) ||
		common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) && !modelLimits[ratio_setting.FormatMatchingModelName(resource.ModelName)] {
		geminiInteractionError(c, http.StatusNotFound, "interaction not found")
		return
	}
	selected, err := model.CacheGetChannel(resource.ChannelID)
	if err != nil || selected == nil || selected.Status != common.ChannelStatusEnabled ||
		!selected.SupportsGeminiInteractions() || !model.IsChannelEnabledForGroupModel(resource.RouteGroup, resource.ModelName, selected.Id) {
		geminiInteractionError(c, http.StatusServiceUnavailable, "the bound Gemini channel is unavailable")
		return
	}
	acquired, err := service.TryAcquireChannelPoolLease(c, selected)
	if err != nil || !acquired {
		geminiInteractionError(c, http.StatusTooManyRequests, "the bound Gemini channel is busy")
		return
	}
	defer service.ReleaseCurrentChannelPoolLease(c)
	service.BindRelayProviderResource(c, resource)
	if group == "auto" {
		common.SetContextKey(c, constant.ContextKeyAutoGroup, resource.RouteGroup)
	}
	common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
	if apiErr := middleware.SetupContextForSelectedChannel(c, selected, resource.ModelName); apiErr != nil {
		geminiInteractionError(c, apiErr.StatusCode, "the bound Gemini account is unavailable")
		return
	}
	c.Next()
}

func GeminiInteractions(c *gin.Context) {
	resource := service.BoundRelayProviderResource(c)
	if c.Request.Method == http.MethodPost {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			geminiInteractionError(c, http.StatusBadRequest, "invalid interaction request body")
			return
		}
		body, err := storage.Bytes()
		if err != nil {
			geminiInteractionError(c, http.StatusBadRequest, "invalid interaction request body")
			return
		}
		createGeminiInteraction(c, body, resource)
		return
	}
	if resource == nil {
		geminiInteractionError(c, http.StatusNotFound, "interaction not found")
		return
	}
	info := relaycommon.GenRelayInfoGemini(c, nil)
	info.InitChannelMeta(c)
	info.RequestURLPath = geminiInteractionPath + "/" + url.PathEscape(resource.UpstreamID)
	info.ChannelSetting.ClaudeInputOutputTokenMultiplier = common.GetPointer(resource.InputOutputMultiplier)
	info.ChannelSetting.ClaudeCacheTokenMultiplier = common.GetPointer(resource.CacheMultiplier)
	if fingerprint, err := geminiInteractionHeaderFingerprint(c, info); err != nil || fingerprint != resource.HeaderFingerprint {
		geminiInteractionError(c, http.StatusServiceUnavailable, "the bound upstream request headers are unavailable")
		return
	}
	reply, status, err := doGeminiInteractionRequest(c, info, nil)
	if err != nil || status >= 400 {
		if status == http.StatusNotFound && c.Request.Method == http.MethodDelete {
			// The provider already removed or expired the interaction.
			reply, status = nil, http.StatusNoContent
		} else {
			geminiInteractionError(c, status, "could not access the upstream interaction")
			return
		}
	}
	if c.Request.Method == http.MethodDelete {
		if err := resource.Delete(c.Request.Context()); err != nil {
			geminiInteractionError(c, http.StatusServiceUnavailable, "could not update interaction storage")
			return
		}
		c.Status(http.StatusNoContent)
		return
	}
	if gjson.GetBytes(reply, "id").Str != resource.UpstreamID {
		geminiInteractionError(c, http.StatusBadGateway, "invalid upstream interaction")
		return
	}
	reply, err = publicGeminiInteraction(reply, resource.ID, resource.ModelName)
	if err != nil {
		geminiInteractionError(c, http.StatusBadGateway, "could not prepare the interaction")
		return
	}
	c.Data(http.StatusOK, "application/json", reply)
}

func createGeminiInteraction(c *gin.Context, body []byte, parent *model.RelayProviderResource) {
	info := relaycommon.GenRelayInfoGemini(c, nil)
	info.InitChannelMeta(c)
	info.RequestURLPath = geminiInteractionPath
	if info.ChannelType != constant.ChannelTypeGemini || !info.ChannelOtherSettings.AllowsGeminiInteractions() {
		geminiInteractionError(c, http.StatusServiceUnavailable, "Gemini Interactions is not enabled for the selected channel")
		return
	}
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		geminiInteractionError(c, http.StatusBadGateway, "invalid upstream model mapping")
		return
	}
	if parent != nil && parent.UpstreamModelName != info.UpstreamModelName {
		geminiInteractionError(c, http.StatusServiceUnavailable, "the original Gemini model mapping has changed")
		return
	}
	if len(info.ParamOverride) > 0 {
		var err error
		body, err = relaycommon.ApplyParamOverrideWithRelayInfo(body, info)
		if err != nil {
			geminiInteractionError(c, http.StatusBadRequest, "invalid channel parameters")
			return
		}
	}
	modelName, parentID, meta, err := validateGeminiInteraction(body)
	if err != nil || modelName != info.OriginModelName || (parent == nil && parentID != "") || (parent != nil && parentID != parent.ID) {
		geminiInteractionError(c, http.StatusBadRequest, "invalid interaction parameters after channel overrides")
		return
	}
	required, err := relaycommon.GeminiToolRequirements(body, true)
	if err != nil || !info.ChannelOtherSettings.AllowsGeminiTools(required) {
		geminiInteractionError(c, http.StatusForbidden, "the selected Gemini channel does not allow these tools or file search stores")
		return
	}
	body, err = sjson.SetBytes(body, "model", info.UpstreamModelName)
	if err == nil && parent != nil {
		body, err = sjson.SetBytes(body, "previous_interaction_id", parent.UpstreamID)
	}
	if err != nil {
		geminiInteractionError(c, http.StatusBadRequest, "could not prepare the interaction")
		return
	}
	headerFingerprint, err := geminiInteractionHeaderFingerprint(c, info)
	if err != nil || parent != nil && headerFingerprint != parent.HeaderFingerprint {
		geminiInteractionError(c, http.StatusServiceUnavailable, "the bound upstream request headers are unavailable")
		return
	}

	var sensitiveWords []string
	sensitive := false
	if setting.ShouldCheckPromptSensitiveForGroup(helper.ResolveEffectiveGroup(c, info)) {
		sensitive, sensitiveWords = service.CheckSensitiveText(meta.CombineText)
	}
	tokens, err := service.EstimateRequestToken(c, meta, info)
	if err == nil && sensitive && !constant.CountToken {
		tokens, err = service.EstimateRequestTokenForBilling(c, meta, info)
	}
	if err != nil {
		geminiInteractionError(c, http.StatusBadRequest, "could not estimate interaction tokens")
		return
	}
	info.SetEstimatePromptTokens(tokens)
	price, err := helper.ModelPriceHelper(c, info, tokens, meta)
	if err != nil {
		geminiInteractionError(c, http.StatusBadRequest, "interaction model pricing is unavailable")
		return
	}
	info.PriceData = price
	if sensitive {
		apiErr := types.NewErrorWithStatusCode(errors.New("sensitive words detected"), types.ErrorCodeSensitiveWordsDetected, http.StatusBadRequest)
		inputQuota, err := service.CalculateLocalSensitiveInputQuota(info, tokens)
		if err != nil {
			logger.LogError(c, "could not calculate sensitive input quota for Gemini Interactions")
		}
		result := service.ChargeLocalViolationFee(c, info, apiErr, inputQuota, tokens, meta.CombineText, sensitiveWords)
		geminiInteractionError(c, http.StatusBadRequest, result.PublicMessage())
		return
	}
	if inputModerationEnabled() && strings.TrimSpace(meta.CombineText) != "" {
		result, err := checkInputModeration(c.Request.Context(), meta.CombineText)
		if err != nil {
			logger.LogWarn(c, "input moderation unavailable for Gemini Interactions")
		} else if result.Flagged {
			apiErr := types.NewErrorWithStatusCode(errors.New("input blocked by content policy"), types.ErrorCodeViolationFeeInputModeration, http.StatusBadRequest)
			service.ChargeInputModerationViolation(c, info, apiErr, price.QuotaToPreConsume, result)
			geminiInteractionError(c, http.StatusBadRequest, "input blocked by content policy")
			return
		}
	}
	if !price.FreeModel {
		apiErr := service.PreConsumeBilling(c, price.QuotaToPreConsume, info)
		if apiErr != nil {
			geminiInteractionError(c, apiErr.StatusCode, apiErr.ToPublicOpenAIError(c.GetString(common.RequestIdKey)).Message)
			return
		}
	}
	defer func() {
		if info.Billing != nil {
			info.Billing.Refund(c)
		}
	}()
	if gjson.GetBytes(body, "stream").Type == gjson.True {
		streamGeminiInteraction(c, info, body, headerFingerprint)
		return
	}
	reply, status, err := doGeminiInteractionRequest(c, info, bytes.NewReader(body))
	if err != nil || status != http.StatusOK {
		geminiInteractionError(c, status, "Gemini rejected the interaction or is unavailable")
		return
	}
	upstreamID := gjson.GetBytes(reply, "id").Str
	resultStatus := gjson.GetBytes(reply, "status").Str
	usage, err := geminiInteractionUsage(reply)
	store := gjson.GetBytes(body, "store").Type != gjson.False
	if err != nil || (store && !validGeminiInteractionID(upstreamID)) ||
		(resultStatus != "completed" && resultStatus != "requires_action" && resultStatus != "failed" && resultStatus != "cancelled") {
		geminiInteractionError(c, http.StatusBadGateway, "Gemini returned an unconfirmed interaction result")
		return
	}
	info.SetFirstResponseTime()
	service.PostTextConsumeQuota(c, info, usage, nil)

	publicID, err := newGeminiInteractionID()
	if err == nil && store {
		err = saveGeminiInteraction(c, info, publicID, upstreamID, headerFingerprint)
	}
	if err != nil {
		logger.LogError(c, "could not persist Gemini interaction binding")
		geminiInteractionError(c, http.StatusServiceUnavailable, "could not save the interaction")
		return
	}
	reply, err = publicGeminiInteraction(reply, publicID, info.OriginModelName)
	if err != nil {
		geminiInteractionError(c, http.StatusBadGateway, "could not prepare the interaction")
		return
	}
	c.Data(http.StatusOK, "application/json", reply)
}

func validGeminiInteractionID(id string) bool {
	return id != "" && len(id) <= 255 && id != "." && id != ".." && !strings.ContainsAny(id, "/\\?#")
}

func newGeminiInteractionID() (string, error) {
	suffix, err := common.GenerateRandomCharsKey(32)
	return "interaction_yu_" + strings.ToLower(suffix), err
}

func saveGeminiInteraction(c *gin.Context, info *relaycommon.RelayInfo, publicID, upstreamID, headerFingerprint string) error {
	resource := model.RelayProviderResource{
		ID: publicID, Kind: geminiInteractionKind, UserID: info.UserId, TokenID: info.TokenId,
		Group: common.GetContextKeyString(c, constant.ContextKeyUsingGroup), RouteGroup: info.UsingGroup,
		ChannelID: info.ChannelId, ModelName: info.OriginModelName, UpstreamModelName: info.UpstreamModelName, UpstreamID: upstreamID,
		ProviderAccountID:     common.GetContextKeyInt(c, constant.ContextKeyProviderAccountId),
		ChannelKeyIndex:       common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex),
		CredentialFingerprint: service.RelayProviderCredentialFingerprint(c),
		HeaderFingerprint:     headerFingerprint,
		InputOutputMultiplier: info.ChannelSetting.GetClaudeInputOutputTokenMultiplier(),
		CacheMultiplier:       info.ChannelSetting.GetClaudeCacheTokenMultiplier(),
		ExpiresAt:             time.Now().Add(geminiInteractionTTL).Unix(),
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
	defer cancel()
	return resource.Create(ctx)
}

func geminiInteractionHeaderFingerprint(c *gin.Context, info *relaycommon.RelayInfo) (string, error) {
	headers, err := channel.ResolveHeaderOverride(info, c)
	if err != nil {
		return "", err
	}
	data, err := common.Marshal(headers)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(common.Sha256Raw(data)), nil
}

func doGeminiInteractionRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) ([]byte, int, error) {
	a := &gemini.Adaptor{}
	resp, err := channel.DoApiRequest(a, c, info, body)
	if err != nil {
		return nil, http.StatusBadGateway, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		status := resp.StatusCode
		if status == http.StatusUnauthorized || status == http.StatusForbidden || status < 400 {
			status = http.StatusBadGateway
		}
		return nil, status, errors.New("upstream interaction request failed")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, relayconstant.MaxGeminiInteractionResponseBytes+1))
	if err != nil || len(data) > relayconstant.MaxGeminiInteractionResponseBytes {
		return nil, http.StatusBadGateway, errors.New("invalid upstream interaction response")
	}
	return data, resp.StatusCode, nil
}

func publicGeminiInteraction(body []byte, id, modelName string) ([]byte, error) {
	body, err := sjson.SetBytes(body, "id", id)
	if err != nil {
		return nil, err
	}
	body, err = sjson.SetBytes(body, "model", modelName)
	if err != nil {
		return nil, err
	}
	return sjson.DeleteBytes(body, "previous_interaction_id")
}

func geminiInteractionError(c *gin.Context, code int, message string) {
	if !c.Writer.Written() && c.Writer.Header().Get("Content-Type") == "text/event-stream" {
		c.Writer.Header().Del("Content-Type")
		c.Writer.Header().Del("Transfer-Encoding")
		c.Header("Cache-Control", "no-store")
	}
	if code < 400 || code > 599 {
		code = http.StatusBadGateway
	}
	status := "INTERNAL"
	switch code {
	case http.StatusBadRequest:
		status = "INVALID_ARGUMENT"
	case http.StatusUnauthorized:
		status = "UNAUTHENTICATED"
	case http.StatusForbidden, http.StatusPaymentRequired:
		status = "PERMISSION_DENIED"
	case http.StatusNotFound:
		status = "NOT_FOUND"
	case http.StatusTooManyRequests, http.StatusRequestEntityTooLarge:
		status = "RESOURCE_EXHAUSTED"
	case http.StatusServiceUnavailable, http.StatusBadGateway:
		status = "UNAVAILABLE"
	}
	c.AbortWithStatusJSON(code, gin.H{"error": gin.H{"code": code, "status": status, "message": message}})
}
