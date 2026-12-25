package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type listModelsResponse struct {
	Success bool               `json:"success"`
	Data    []dto.OpenAIModels `json:"data"`
	Object  string             `json:"object"`
}

type userModelsResponse struct {
	Success bool     `json:"success"`
	Data    []string `json:"data"`
}

func TestGeminiCatalogListsAndRetrievesAuthorizedModelAliases(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	selfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = true
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = selfUse })
	for _, channel := range []model.Channel{
		{Type: constant.ChannelTypeGemini, Group: "default", Models: "gemini-example-c,gemini-unlisted,gemini-embedding-001", Status: common.ChannelStatusEnabled,
			OtherSettings: `{"native_token_count_enabled":true}`},
		{Type: constant.ChannelTypeGemini, Group: "private", Models: "gemini-private", Status: common.ChannelStatusEnabled},
		{Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gpt-5.4", Status: common.ChannelStatusEnabled},
		{Type: constant.ChannelTypeAdvancedCustom, Group: "default", Models: "custom-gemini-alias", Status: common.ChannelStatusEnabled,
			OtherSettings: `{"advanced_custom":{"advanced_routes":[{"incoming_path":"/v1beta/models/{model}:generateContent","upstream_path":"/v1beta/models/{model}:generateContent"}]}}`},
	} {
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenModelLimitEnabled, true)
		common.SetContextKey(c, constant.ContextKeyTokenModelLimit, map[string]bool{
			"gemini-example-c": true, "gemini-embedding-001": true, "gemini-private": true, "gpt-5.4": true,
			"custom-gemini-alias": true,
		})
	})
	router.GET("/v1beta/models", GeminiModels)
	router.GET("/v1beta/models/:model", GeminiModels)
	request := func(path string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		return response
	}
	list := request("/v1beta/models")
	require.Equal(t, http.StatusOK, list.Code)
	assert.JSONEq(t, `{"models":[
		{"name":"models/custom-gemini-alias","displayName":"custom-gemini-alias","supportedGenerationMethods":["generateContent","streamGenerateContent"]},
		{"name":"models/gemini-embedding-001","displayName":"gemini-embedding-001","supportedGenerationMethods":["batchEmbedContents","countTokens","embedContent"]},
		{"name":"models/gemini-example-c","displayName":"gemini-example-c","supportedGenerationMethods":["countTokens","generateContent","streamGenerateContent"]}
	]}`, list.Body.String())
	alias := request("/v1beta/models/gemini-example-c")
	require.Equal(t, http.StatusOK, alias.Code)
	assert.JSONEq(t, `{"name":"models/gemini-example-c","displayName":"gemini-example-c","supportedGenerationMethods":["countTokens","generateContent","streamGenerateContent"]}`, alias.Body.String())
	for _, name := range []string{"gemini-unlisted", "gemini-private", "gpt-5.4"} {
		denied := request("/v1beta/models/" + name)
		assert.Equal(t, http.StatusNotFound, denied.Code)
		assert.Contains(t, denied.Body.String(), `"status":"NOT_FOUND"`)
	}
}

func setupModelListControllerTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	initModelListColumnNames(t)

	gin.SetMode(gin.TestMode)
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	model.LOG_DB = db

	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.Model{}, &model.Vendor{}))

	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})

	return db
}

func initModelListColumnNames(t *testing.T) {
	t.Helper()

	originalIsMasterNode := common.IsMasterNode
	originalSQLitePath := common.SQLitePath
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")
	defer func() {
		common.IsMasterNode = originalIsMasterNode
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
	}()

	common.IsMasterNode = false
	common.SQLitePath = fmt.Sprintf("file:%s_init?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))

	require.NoError(t, model.InitDB())
	if model.DB != nil {
		sqlDB, err := model.DB.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	}
}

func withTieredBillingConfig(t *testing.T, modes map[string]string, exprs map[string]string) {
	t.Helper()

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		if strings.HasPrefix(key, "billing_setting.") {
			saved[key] = value
		}
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		model.InvalidatePricingCache()
	})

	modeBytes, err := common.Marshal(modes)
	require.NoError(t, err)
	exprBytes, err := common.Marshal(exprs)
	require.NoError(t, err)

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": string(modeBytes),
		"billing_setting.billing_expr": string(exprBytes),
	}))
	model.InvalidatePricingCache()
}

func withVideoTierPricingConfig(t *testing.T, models map[string]map[string]operation_setting.VideoTierPricePoint) {
	t.Helper()
	videoSetting, ok := config.GlobalConfig.Get("video_pricing_setting").(*operation_setting.VideoTierPriceSetting)
	require.True(t, ok)
	original := operation_setting.VideoTierPriceSetting2JSONString()
	data, err := common.Marshal(models)
	require.NoError(t, err)
	require.NoError(t, operation_setting.ValidateVideoTierPriceJSONString(string(data)))
	require.NoError(t, config.UpdateConfigFromMap(videoSetting, map[string]string{"models": string(data)}))
	operation_setting.RebuildVideoTierPriceIndex()
	model.InvalidatePricingCache()
	t.Cleanup(func() {
		require.NoError(t, config.UpdateConfigFromMap(videoSetting, map[string]string{"models": original}))
		operation_setting.RebuildVideoTierPriceIndex()
		model.InvalidatePricingCache()
	})
}

func withSelfUseModeDisabled(t *testing.T) {
	t.Helper()

	original := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = false
	t.Cleanup(func() {
		operation_setting.SelfUseModeEnabled = original
	})
}

func decodeListModelsResponse(t *testing.T, recorder *httptest.ResponseRecorder) map[string]struct{} {
	t.Helper()

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload listModelsResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success)
	require.Equal(t, "list", payload.Object)

	ids := make(map[string]struct{}, len(payload.Data))
	for _, item := range payload.Data {
		ids[item.Id] = struct{}{}
	}
	return ids
}

func pricingByModelName(pricings []model.Pricing) map[string]model.Pricing {
	byName := make(map[string]model.Pricing, len(pricings))
	for _, pricing := range pricings {
		byName[pricing.ModelName] = pricing
	}
	return byName
}

func decodeUserModelsResponse(t *testing.T, recorder *httptest.ResponseRecorder) []string {
	t.Helper()

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload userModelsResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success)
	return payload.Data
}

func TestGetUserModelsFiltersByRequestedGroup(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.User{
		Id:       1002,
		Username: "playground-model-user",
		Password: "password",
		Group:    "default",
		Status:   common.UserStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "zz-default-only-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "zz-disabled-model", ChannelId: 1, Enabled: false},
	}).Error)

	defaultRecorder := httptest.NewRecorder()
	defaultContext, _ := gin.CreateTestContext(defaultRecorder)
	defaultContext.Request = httptest.NewRequest(http.MethodGet, "/api/user/models?group=default", nil)
	defaultContext.Set("id", 1002)

	GetUserModels(defaultContext)

	defaultModels := decodeUserModelsResponse(t, defaultRecorder)
	require.ElementsMatch(t, []string{"zz-default-only-model"}, defaultModels)

	vipRecorder := httptest.NewRecorder()
	vipContext, _ := gin.CreateTestContext(vipRecorder)
	vipContext.Request = httptest.NewRequest(http.MethodGet, "/api/user/models?group=vip", nil)
	vipContext.Set("id", 1002)

	GetUserModels(vipContext)

	require.Empty(t, decodeUserModelsResponse(t, vipRecorder))
}

func TestGetUserModelsExpandsAutoGroupsInConfiguredOrder(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	originalAutoGroups := setting.AutoGroups2JsonString()
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	specialGroups := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
	originalSpecialGroups := specialGroups.ReadAll()

	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["vip","default","unavailable"]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"auto":"Auto","default":"Default","unavailable":"Unavailable"}`))
	specialGroups.Clear()
	specialGroups.AddAll(map[string]map[string]string{
		"default": {
			"+:vip":         "VIP",
			"-:unavailable": "Unavailable",
		},
	})
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(originalAutoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		specialGroups.Clear()
		specialGroups.AddAll(originalSpecialGroups)
	})

	require.NoError(t, db.Create(&model.User{
		Id:       1003,
		Username: "auto-group-model-user",
		Password: "password",
		Group:    "default",
		Status:   common.UserStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "vip", Model: "zz-vip-model", ChannelId: 1, Enabled: true},
		{Group: "vip", Model: "zz-shared-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "zz-default-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "zz-shared-model", ChannelId: 1, Enabled: true},
		{Group: "unavailable", Model: "zz-unavailable-model", ChannelId: 1, Enabled: true},
	}).Error)

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/user/models?group=auto", nil)
	context.Set("id", 1003)

	GetUserModels(context)

	models := decodeUserModelsResponse(t, recorder)
	require.Len(t, models, 3)
	assert.ElementsMatch(t, []string{"zz-vip-model", "zz-shared-model"}, models[:2])
	assert.Equal(t, "zz-default-model", models[2])
	assert.NotContains(t, models, "zz-unavailable-model")
}

func TestListModelsIncludesTieredBillingModel(t *testing.T) {
	withSelfUseModeDisabled(t)
	withTieredBillingConfig(t, map[string]string{
		"zz-tiered-visible-model":      "tiered_expr",
		"zz-tiered-empty-expr-model":   "tiered_expr",
		"zz-tiered-missing-expr-model": "tiered_expr",
	}, map[string]string{
		"zz-tiered-visible-model":    `tier("base", p * 1 + c * 2)`,
		"zz-tiered-empty-expr-model": "   ",
	})

	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.User{
		Id:       1001,
		Username: "model-list-user",
		Password: "password",
		Group:    "default",
		Status:   common.UserStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "zz-tiered-visible-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "zz-tiered-empty-expr-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "zz-tiered-missing-expr-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "zz-unpriced-model", ChannelId: 1, Enabled: true},
	}).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	ctx.Set("id", 1001)

	ListModels(ctx, constant.ChannelTypeOpenAI)

	ids := decodeListModelsResponse(t, recorder)
	require.Contains(t, ids, "zz-tiered-visible-model")
	require.NotContains(t, ids, "zz-tiered-empty-expr-model")
	require.NotContains(t, ids, "zz-tiered-missing-expr-model")
	require.NotContains(t, ids, "zz-unpriced-model")

	pricingByName := pricingByModelName(model.GetPricing())
	visiblePricing, ok := pricingByName["zz-tiered-visible-model"]
	require.True(t, ok)
	require.Equal(t, "tiered_expr", visiblePricing.BillingMode)
	require.NotEmpty(t, visiblePricing.BillingExpr)

	emptyExprPricing, ok := pricingByName["zz-tiered-empty-expr-model"]
	require.True(t, ok)
	require.Empty(t, emptyExprPricing.BillingMode)
	require.Empty(t, emptyExprPricing.BillingExpr)

	missingExprPricing, ok := pricingByName["zz-tiered-missing-expr-model"]
	require.True(t, ok)
	require.Empty(t, missingExprPricing.BillingMode)
	require.Empty(t, missingExprPricing.BillingExpr)
}

func TestListModelsIncludesPerCallExpressionModel(t *testing.T) {
	withSelfUseModeDisabled(t)
	withTieredBillingConfig(t, map[string]string{
		"zz-domestic-call-model": "per_call_expr",
	}, map[string]string{
		"zz-domestic-call-model": `len <= 128000 ? tier("short", 0.05) : tier("long", 0.1)`,
	})

	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.User{
		Id:       1004,
		Username: "per-call-model-list-user",
		Password: "password",
		Group:    "国模按次",
		Status:   common.UserStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group: "国模按次", Model: "zz-domestic-call-model", ChannelId: 1, Enabled: true,
	}).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	ctx.Set("id", 1004)

	ListModels(ctx, constant.ChannelTypeOpenAI)

	ids := decodeListModelsResponse(t, recorder)
	require.Contains(t, ids, "zz-domestic-call-model")
	pricing, ok := pricingByModelName(model.GetPricing())["zz-domestic-call-model"]
	require.True(t, ok)
	require.Equal(t, 1, pricing.QuotaType)
	require.Equal(t, "per_call_expr", pricing.BillingMode)
	require.NotEmpty(t, pricing.BillingExpr)
}

func TestPricingCollapsesImageResolutionAliasesIntoCanonicalModel(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "gpt-image-2-1k", ChannelId: 1, Enabled: true},
		{Group: "vip", Model: "gpt-image-2-4k", ChannelId: 2, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()

	pricingByName := pricingByModelName(model.GetPricing())
	pricing, ok := pricingByName["gpt-image-2"]
	require.True(t, ok)
	assert.NotContains(t, pricingByName, "gpt-image-2-1k")
	assert.NotContains(t, pricingByName, "gpt-image-2-4k")
	assert.ElementsMatch(t, []string{"default", "vip"}, pricing.EnableGroup)
	require.NotNil(t, pricing.ImageResolutionPricing)
	assert.Equal(t, "gpt-image-2", pricing.ImageResolutionPricing.PricingModel)
	assert.Empty(t, pricing.ImageResolutionPricing.AliasMinimumTier)
	assert.Equal(t, operation_setting.ImageResolutionTier1K, pricing.ImageResolutionPricing.DefaultTier)
	assert.InDelta(t, 0.01, pricing.ImageResolutionPricing.Prices[operation_setting.ImageResolutionTier1K], 1e-12)
	assert.InDelta(t, 0.045, pricing.ImageResolutionPricing.Prices[operation_setting.ImageResolutionTier4K], 1e-12)
}

func TestPricingOnlyAdvertisesTokenCountFromVisibleEnabledChannels(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	model.InvalidatePricingCache()
	t.Cleanup(model.InvalidatePricingCache)
	const modelName = "gemini-example-c"
	for _, channel := range []model.Channel{
		{Name: "default-generation", Group: "default", Type: constant.ChannelTypeGemini, Status: common.ChannelStatusEnabled,
			OtherSettings: `{"native_token_count_enabled":false}`},
		{Name: "hidden-count", Group: "other", Type: constant.ChannelTypeGemini, Status: common.ChannelStatusEnabled,
			OtherSettings: `{"native_token_count_enabled":true}`},
		{Name: "disabled-count", Group: "default", Type: constant.ChannelTypeGemini, Status: common.ChannelStatusManuallyDisabled,
			OtherSettings: `{"native_token_count_enabled":true}`},
	} {
		channel.Models = modelName
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	requestPricing := func() model.Pricing {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
		GetPricing(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
		var payload struct {
			Data []model.Pricing `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
		result := pricingByModelName(payload.Data)
		require.Contains(t, result, modelName)
		return result[modelName]
	}
	assert.Empty(t, requestPricing().NativeTokenCountPaths)
	require.NoError(t, db.Model(&model.Channel{}).Where("name = ?", "default-generation").
		Update("settings", `{}`).Error)
	model.InvalidatePricingCache()
	assert.Equal(t, []string{"/v1beta/models/{model}:countTokens"}, requestPricing().NativeTokenCountPaths)
	assert.Empty(t, pricingByModelName(model.GetPricing())[modelName].NativeTokenCountPaths)
}

func TestPricingIncludesEffectiveVideoTierMetadata(t *testing.T) {
	reference480 := 7.5
	reference720 := 8.0
	withVideoTierPricingConfig(t, map[string]map[string]operation_setting.VideoTierPricePoint{
		"minimax-h3": {
			"480p": {Standard: 0.11}, "768p": {Standard: 0.17}, "1080p": {Standard: 0.21},
			"2k": {Standard: 0.31}, "4k": {Standard: 0.47},
		},
		"seedance-2-0-mini-official": {
			"480p": {Standard: 12.5, WithReferenceVideo: &reference480},
			"720p": {Standard: 13.5, WithReferenceVideo: &reference720},
		},
	})
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "minimax-h3", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "seedance-2-0-mini-official", ChannelId: 2, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()

	pricingByName := pricingByModelName(model.GetPricing())
	h3, ok := pricingByName["minimax-h3"]
	require.True(t, ok)
	require.NotNil(t, h3.VideoTierPricing)
	assert.Equal(t, operation_setting.VideoBillingUnitPerSecond, h3.VideoTierPricing.BillingUnit)
	assert.False(t, h3.VideoTierPricing.Inherited)
	assert.InDelta(t, 0.21, h3.VideoTierPricing.Prices["1080p"].Standard, 1e-12)

	seedance, ok := pricingByName["seedance-2-0-mini-official"]
	require.True(t, ok)
	require.NotNil(t, seedance.VideoTierPricing)
	assert.Equal(t, operation_setting.VideoBillingUnitPerMillionTokens, seedance.VideoTierPricing.BillingUnit)
	require.NotNil(t, seedance.VideoTierPricing.Prices["720p"].WithReferenceVideo)
	assert.InDelta(t, 8.0, *seedance.VideoTierPricing.Prices["720p"].WithReferenceVideo, 1e-12)
}

func TestListModelsCollapsesImageResolutionAliasesIntoCanonicalModel(t *testing.T) {
	originalSelfUseMode := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = true
	t.Cleanup(func() {
		operation_setting.SelfUseModeEnabled = originalSelfUseMode
	})
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.User{
		Id:       1005,
		Username: "image-model-list-user",
		Password: "password",
		Group:    "default",
		Status:   common.UserStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "gpt-image-2", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-image-2-1k", ChannelId: 2, Enabled: true},
		{Group: "default", Model: "gpt-image-2-2k", ChannelId: 3, Enabled: true},
		{Group: "default", Model: "gpt-image-2-4k", ChannelId: 4, Enabled: true},
	}).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	ctx.Set("id", 1005)

	ListModels(ctx, constant.ChannelTypeOpenAI)

	ids := decodeListModelsResponse(t, recorder)
	assert.Contains(t, ids, "gpt-image-2")
	assert.NotContains(t, ids, "gpt-image-2-1k")
	assert.NotContains(t, ids, "gpt-image-2-2k")
	assert.NotContains(t, ids, "gpt-image-2-4k")
}

func TestGPTResponsesCapabilitiesReachPricingAndExternalModelDiscovery(t *testing.T) {
	originalSelfUseMode := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = true
	t.Cleanup(func() {
		operation_setting.SelfUseModeEnabled = originalSelfUseMode
		model.InvalidatePricingCache()
	})
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.User{Id: 1006, Username: "responses-model-user", Group: "default", Status: common.UserStatusEnabled}).Error)
	require.NoError(t, db.Create(&[]model.Channel{
		{Id: 1, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled},
		{Id: 2, Type: constant.ChannelTypeOpenRouter, Status: common.ChannelStatusEnabled},
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "gpt-6-astra", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-6.3-astra", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-5.6-sol", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-5.4-mini", ChannelId: 2, Enabled: true},
		{Group: "default", Model: "gpt-5.5", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-5.5-openai-compact", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-image-2", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "sora-2", ChannelId: 1, Enabled: true},
	}).Error)
	// An explicit operator override still replaces the inferred capability list.
	require.NoError(t, db.Create(&model.Model{ModelName: "gpt-5.5", Endpoints: `{"openai":"/v1/chat/completions"}`}).Error)
	model.InvalidatePricingCache()
	pricing := pricingByModelName(model.GetPricing())
	expected := map[string][]constant.EndpointType{
		"gpt-6-astra":            {constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse},
		"gpt-6.3-astra":          {constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse},
		"gpt-5.6-sol":            {constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse},
		"gpt-5.4-mini":           {constant.EndpointTypeOpenAI},
		"gpt-5.5":                {constant.EndpointTypeOpenAI},
		"gpt-5.5-openai-compact": {constant.EndpointTypeOpenAIResponseCompact},
		"gpt-image-2":            {constant.EndpointTypeImageGeneration, constant.EndpointTypeOpenAI},
		"sora-2":                 {constant.EndpointTypeOpenAIVideo},
	}
	for name, endpoints := range expected {
		require.Contains(t, pricing, name)
		assert.Equal(t, endpoints, pricing[name].SupportedEndpointTypes, "pricing capabilities for %s", name)
	}
	astra := pricing["gpt-6.3-astra"]
	assert.Equal(t, 1050000, astra.ContextLength)
	assert.Equal(t, 922000, astra.MaxInputTokens)
	assert.Equal(t, 128000, astra.MaxOutputTokens)
	assert.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, astra.ReasoningEfforts)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	ctx.Set("id", 1006)
	ListModels(ctx, constant.ChannelTypeOpenAI)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response listModelsResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	require.Len(t, response.Data, len(expected))
	for _, item := range response.Data {
		require.Contains(t, expected, item.Id)
		assert.Equal(t, expected[item.Id], item.SupportedEndpointTypes, "external capabilities for %s", item.Id)
	}
}

func TestListModelsTokenLimitIncludesTieredBillingModel(t *testing.T) {
	withSelfUseModeDisabled(t)
	withTieredBillingConfig(t, map[string]string{
		"zz-token-tiered-visible-model":      "tiered_expr",
		"zz-token-tiered-empty-expr-model":   "tiered_expr",
		"zz-token-tiered-missing-expr-model": "tiered_expr",
	}, map[string]string{
		"zz-token-tiered-visible-model":    `tier("base", p * 1 + c * 2)`,
		"zz-token-tiered-empty-expr-model": "",
	})
	setupModelListControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyTokenModelLimitEnabled, true)
	common.SetContextKey(ctx, constant.ContextKeyTokenModelLimit, map[string]bool{
		"zz-token-tiered-visible-model":      true,
		"zz-token-tiered-empty-expr-model":   true,
		"zz-token-tiered-missing-expr-model": true,
		"zz-token-unpriced-model":            true,
	})

	ListModels(ctx, constant.ChannelTypeOpenAI)

	ids := decodeListModelsResponse(t, recorder)
	require.Contains(t, ids, "zz-token-tiered-visible-model")
	require.NotContains(t, ids, "zz-token-tiered-empty-expr-model")
	require.NotContains(t, ids, "zz-token-tiered-missing-expr-model")
	require.NotContains(t, ids, "zz-token-unpriced-model")
}

func TestCheckUpdatePasswordRequiresCurrentPassword(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	hashedPassword, err := common.Password2Hash("CurrentPassword123")
	require.NoError(t, err)
	user := &model.User{
		Username: "password-user",
		Password: hashedPassword,
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, db.Create(user).Error)

	updatePassword, err := checkUpdatePassword("", "", user.Id)
	require.NoError(t, err)
	assert.False(t, updatePassword)

	updatePassword, err = checkUpdatePassword("", "NewPassword123", user.Id)
	require.Error(t, err)
	assert.False(t, updatePassword)
	assert.ErrorIs(t, err, errOriginalPasswordFail)

	updatePassword, err = checkUpdatePassword("CurrentPassword123", "NewPassword123", user.Id)
	require.NoError(t, err)
	assert.True(t, updatePassword)
}

func TestCheckUpdatePasswordRejectsHistoricalEmptyPassword(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	user := &model.User{
		Username: "legacy-passwordless-user",
		Password: "",
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, db.Create(user).Error)

	updatePassword, err := checkUpdatePassword("", "NewPassword123", user.Id)
	require.Error(t, err)
	assert.False(t, updatePassword)
	assert.ErrorIs(t, err, errUserPasswordUnset)
}
