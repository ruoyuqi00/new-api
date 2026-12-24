package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resetChannelPoolRuntimeForTest(t *testing.T) {
	t.Helper()
	oldRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	channelPoolMemoryMu.Lock()
	channelPoolMemoryInflight = map[int]int{}
	channelPoolMemoryCooldown = map[string]time.Time{}
	channelPoolMemoryMu.Unlock()
	t.Cleanup(func() {
		common.RedisEnabled = oldRedisEnabled
		channelPoolMemoryMu.Lock()
		channelPoolMemoryInflight = map[int]int{}
		channelPoolMemoryCooldown = map[string]time.Time{}
		channelPoolMemoryMu.Unlock()
	})
}

func resetChannelPoolSelectionCacheForTest(t *testing.T) {
	t.Helper()
	oldMemoryCacheEnabled := common.MemoryCacheEnabled
	oldGroup2Model2Channels := group2model2channels
	oldChannelsIDM := channelsIDM
	oldChannel2AdvancedCustomConfig := channel2advancedCustomConfig
	common.MemoryCacheEnabled = true
	channelSyncLock.Lock()
	group2model2channels = map[string]map[string][]int{}
	channelsIDM = map[int]*Channel{}
	channel2advancedCustomConfig = map[int]*dto.AdvancedCustomConfig{}
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldMemoryCacheEnabled
		channelSyncLock.Lock()
		group2model2channels = oldGroup2Model2Channels
		channelsIDM = oldChannelsIDM
		channel2advancedCustomConfig = oldChannel2AdvancedCustomConfig
		channelSyncLock.Unlock()
	})
}

func TestGeminiCustomActionOnlySelectsAnExplicitRoute(t *testing.T) {
	db := setupGroupCatalogModelTestDB(t)
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)
	native := &Channel{Id: 101, Type: constant.ChannelTypeGemini, Group: "default", Models: "gemini-fixture",
		Status: common.ChannelStatusEnabled, Priority: common.GetPointer[int64](10)}
	custom := &Channel{Id: 102, Type: constant.ChannelTypeAdvancedCustom, Group: "default", Models: "gemini-fixture",
		Status:        common.ChannelStatusEnabled,
		OtherSettings: `{"advanced_custom":{"advanced_routes":[{"incoming_path":"/v1beta/models/{model}:customGenerate","upstream_path":"/v1beta/models/{model}:customGenerate"}]}}`}
	for _, ch := range []*Channel{native, custom} {
		require.NoError(t, db.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		channelsIDM[ch.Id] = ch
	}
	group2model2channels["default"] = map[string][]int{"gemini-fixture": {native.Id, custom.Id}}
	channel2advancedCustomConfig[custom.Id] = custom.GetOtherSettings().AdvancedCustom

	for _, memoryCache := range []bool{false, true} {
		common.MemoryCacheEnabled = memoryCache
		const basePath = "/v1beta/models/gemini-fixture:"
		ordinary, err := GetRandomSatisfiedChannel("default", "gemini-fixture", 0, basePath+"generateContent")
		require.NoError(t, err)
		require.NotNil(t, ordinary)
		assert.Equal(t, native.Id, ordinary.Id)

		routed, err := GetRandomSatisfiedChannel("default", "gemini-fixture", 0, basePath+"customGenerate")
		require.NoError(t, err)
		require.NotNil(t, routed)
		assert.Equal(t, custom.Id, routed.Id)

		unsupported, err := GetRandomSatisfiedChannel("default", "gemini-fixture", 0, basePath+"batchGenerateContent")
		require.NoError(t, err)
		assert.Nil(t, unsupported)
	}
}

func TestChannelPoolMemoryLeaseHonorsLimitAndRelease(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)

	channel := &Channel{
		Id:            7,
		OtherSettings: `{"channel_pool_concurrency_limit":1}`,
	}
	lease, acquired, err := AcquireChannelPoolLease(channel)
	if err != nil {
		t.Fatalf("AcquireChannelPoolLease returned error: %v", err)
	}
	if !acquired || lease == nil {
		t.Fatalf("first lease should be acquired")
	}

	secondLease, acquired, err := AcquireChannelPoolLease(channel)
	if err != nil {
		t.Fatalf("second AcquireChannelPoolLease returned error: %v", err)
	}
	if acquired || secondLease != nil {
		t.Fatalf("second lease should be rejected while first lease is active")
	}

	lease.Release()
	thirdLease, acquired, err := AcquireChannelPoolLease(channel)
	if err != nil {
		t.Fatalf("third AcquireChannelPoolLease returned error: %v", err)
	}
	if !acquired || thirdLease == nil {
		t.Fatalf("third lease should be acquired after release")
	}
	thirdLease.Release()
}

func TestChannelPoolCandidateStatusReportsReasons(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)

	nilStatus := ChannelPoolCandidateStatusFor(nil, "gpt-plus", "gpt-5")
	if nilStatus.Available {
		t.Fatalf("nil channel should not be available")
	}
	if nilStatus.Reason != ChannelPoolCandidateReasonNoChannel {
		t.Fatalf("nil channel reason mismatch: %s", nilStatus.Reason)
	}

	unlimited := &Channel{Id: 10}
	unlimitedStatus := ChannelPoolCandidateStatusFor(unlimited, "gpt-plus", "gpt-5")
	if !unlimitedStatus.Available || unlimitedStatus.Reason != ChannelPoolCandidateReasonAvailable {
		t.Fatalf("unlimited channel should be available, got %+v", unlimitedStatus)
	}
	if unlimitedStatus.HasHardLimit || unlimitedStatus.Limit != 0 || unlimitedStatus.Inflight != 0 {
		t.Fatalf("unlimited channel should not report hard limit state, got %+v", unlimitedStatus)
	}

	limited := &Channel{
		Id:            11,
		OtherSettings: `{"channel_pool_concurrency_limit":1}`,
	}
	initialStatus := ChannelPoolCandidateStatusFor(limited, "gpt-plus", "gpt-5")
	if !initialStatus.Available || initialStatus.Reason != ChannelPoolCandidateReasonAvailable {
		t.Fatalf("limited channel should start available, got %+v", initialStatus)
	}
	if !initialStatus.HasHardLimit || initialStatus.Limit != 1 || initialStatus.Inflight != 0 {
		t.Fatalf("limited channel should report empty hard limit state, got %+v", initialStatus)
	}

	lease, acquired, err := AcquireChannelPoolLease(limited)
	if err != nil {
		t.Fatalf("AcquireChannelPoolLease returned error: %v", err)
	}
	if !acquired || lease == nil {
		t.Fatalf("limited channel lease should be acquired")
	}
	fullStatus := ChannelPoolCandidateStatusFor(limited, "gpt-plus", "gpt-5")
	if fullStatus.Available || fullStatus.Reason != ChannelPoolCandidateReasonFull {
		t.Fatalf("limited channel should report full, got %+v", fullStatus)
	}
	if fullStatus.Limit != 1 || fullStatus.Inflight != 1 || !fullStatus.HasHardLimit {
		t.Fatalf("limited channel full status mismatch: %+v", fullStatus)
	}
	lease.Release()
}

func TestChannelPoolSelectionSnapshotCountsCandidateReasons(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	skipped := &Channel{
		Id:            21,
		OtherSettings: `{"channel_pool_concurrency_limit":1}`,
	}
	full := &Channel{
		Id:            22,
		OtherSettings: `{"channel_pool_concurrency_limit":1}`,
	}
	cooling := &Channel{
		Id:            23,
		OtherSettings: `{"channel_pool_concurrency_limit":1}`,
	}
	available := &Channel{
		Id:            25,
		OtherSettings: `{"channel_pool_concurrency_limit":1}`,
	}

	lease, acquired, err := AcquireChannelPoolLease(full)
	if err != nil {
		t.Fatalf("AcquireChannelPoolLease returned error: %v", err)
	}
	if !acquired || lease == nil {
		t.Fatalf("full channel lease should be acquired")
	}
	t.Cleanup(lease.Release)
	CooldownChannelPool(cooling.Id, "gpt-plus", "gpt-5", 30, "test")

	channelSyncLock.Lock()
	group2model2channels["gpt-plus"] = map[string][]int{
		"gpt-5": {skipped.Id, full.Id, cooling.Id, 24, available.Id},
	}
	channelsIDM[skipped.Id] = skipped
	channelsIDM[full.Id] = full
	channelsIDM[cooling.Id] = cooling
	channelsIDM[available.Id] = available
	channelSyncLock.Unlock()

	snapshot := ChannelPoolSelectionSnapshotFor("gpt-plus", "gpt-5", "", ChannelSelectionOptions{
		SkipChannelIDs: map[int]struct{}{skipped.Id: {}},
	})

	if !snapshot.CacheEnabled {
		t.Fatalf("snapshot should report memory cache enabled")
	}
	if snapshot.CandidateCount != 3 {
		t.Fatalf("candidate count mismatch: %+v", snapshot)
	}
	if snapshot.AvailableCount != 1 || snapshot.FullCount != 1 || snapshot.CooldownCount != 1 {
		t.Fatalf("reason counts mismatch: %+v", snapshot)
	}
	if snapshot.MissingChannelCount != 1 || snapshot.SelectionSkippedCount != 1 || snapshot.PathSkippedCount != 0 {
		t.Fatalf("filter counts mismatch: %+v", snapshot)
	}
}

func TestChannelPoolCooldownMakesCandidateUnavailable(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)

	channel := &Channel{Id: 8}
	if !ChannelPoolCandidateAvailable(channel, "gpt-plus", "gpt-5") {
		t.Fatalf("candidate should be available before cooldown")
	}
	CooldownChannelPool(channel.Id, "gpt-plus", "gpt-5", 30, "test")
	if ChannelPoolCandidateAvailable(channel, "gpt-plus", "gpt-5") {
		t.Fatalf("candidate should be unavailable during cooldown")
	}
	status := ChannelPoolCandidateStatusFor(channel, "gpt-plus", "gpt-5")
	if status.Available || status.Reason != ChannelPoolCandidateReasonCooldown || !status.CoolingDown {
		t.Fatalf("candidate should report cooldown, got %+v", status)
	}
	if !ChannelPoolCandidateAvailable(channel, "gpt-team", "gpt-5") {
		t.Fatalf("cooldown should be scoped by group and model")
	}
}

func TestChannelPoolMalformedSettingsDoNotMutateChannel(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)

	channel := &Channel{
		Id:            9,
		OtherSettings: `{"channel_pool_concurrency_limit":`,
	}
	if got := ChannelPoolConcurrencyLimit(channel); got != 0 {
		t.Fatalf("malformed settings should fall back to disabled limit, got %d", got)
	}
	if channel.OtherSettings != `{"channel_pool_concurrency_limit":` {
		t.Fatalf("malformed settings should not be rewritten")
	}
}

func TestGetChannelWithOptionsSelectsHighestPriorityAfterExcludingFailedChannel(t *testing.T) {
	oldMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = oldMemoryCacheEnabled })
	require.NoError(t, DB.AutoMigrate(&Channel{}, &Ability{}))

	priorities := []int64{100, 50, 0}
	channels := make([]Channel, len(priorities))
	group := "retry-exclusion-group"
	modelName := "retry-exclusion-model"
	for index, priority := range priorities {
		channels[index] = Channel{
			Name: "retry-channel", Key: "key", Status: common.ChannelStatusEnabled,
			Group: group, Models: modelName, Priority: &priority,
		}
		require.NoError(t, DB.Create(&channels[index]).Error)
		require.NoError(t, DB.Create(&Ability{
			Group: group, Model: modelName, ChannelId: channels[index].Id,
			Enabled: true, Priority: &priority, Weight: 100,
		}).Error)
	}
	t.Cleanup(func() {
		for _, channel := range channels {
			_ = DB.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
			_ = DB.Delete(&Channel{}, "id = ?", channel.Id).Error
		}
	})

	selected, err := GetChannelWithOptions(group, modelName, 0, "", ChannelSelectionOptions{
		SkipChannelIDs: map[int]struct{}{channels[0].Id: {}},
	})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, channels[1].Id, selected.Id)
}

func TestGetRandomSatisfiedChannelPrefersNativeTextProtocolBeforePriority(t *testing.T) {
	tests := []struct {
		name              string
		requestPath       string
		openAIPriority    int64
		anthropicPriority int64
		wantType          int
	}{
		{
			name:              "OpenAI chat prefers OpenAI channel",
			requestPath:       "/v1/chat/completions",
			openAIPriority:    10,
			anthropicPriority: 100,
			wantType:          constant.ChannelTypeOpenAI,
		},
		{
			name:              "OpenAI responses compact prefers OpenAI channel",
			requestPath:       "/v1/responses/compact",
			openAIPriority:    10,
			anthropicPriority: 100,
			wantType:          constant.ChannelTypeOpenAI,
		},
		{
			name:              "Claude messages prefers Anthropic channel",
			requestPath:       "/v1/messages",
			openAIPriority:    100,
			anthropicPriority: 10,
			wantType:          constant.ChannelTypeAnthropic,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetChannelPoolRuntimeForTest(t)
			resetChannelPoolSelectionCacheForTest(t)

			openAIChannel := &Channel{Id: 801, Type: constant.ChannelTypeOpenAI, Priority: &tt.openAIPriority}
			anthropicChannel := &Channel{Id: 802, Type: constant.ChannelTypeAnthropic, Priority: &tt.anthropicPriority}
			channelSyncLock.Lock()
			group2model2channels["domestic"] = map[string][]int{"domestic-model": {openAIChannel.Id, anthropicChannel.Id}}
			channelsIDM[openAIChannel.Id] = openAIChannel
			channelsIDM[anthropicChannel.Id] = anthropicChannel
			channelSyncLock.Unlock()

			selected, err := GetRandomSatisfiedChannel("domestic", "domestic-model", 0, tt.requestPath)
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, tt.wantType, selected.Type)
		})
	}
}

func TestPreferredTextProtocolForRequestPath(t *testing.T) {
	tests := []struct {
		path string
		want TextProtocol
	}{
		{path: "/v1/chat/completions", want: TextProtocolOpenAI},
		{path: "/pg/chat/completions", want: TextProtocolOpenAI},
		{path: "/v1/responses", want: TextProtocolOpenAI},
		{path: "/v1/responses/compact", want: TextProtocolOpenAI},
		{path: "/v1/messages", want: TextProtocolClaude},
		{path: "/v1/images/generations", want: TextProtocolUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			assert.Equal(t, tt.want, PreferredTextProtocolForRequestPath(tt.path))
		})
	}
}

func TestGetRandomSatisfiedChannelFallsBackAcrossTextProtocols(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	priority := int64(100)
	channel := &Channel{Id: 803, Type: constant.ChannelTypeAnthropic, Priority: &priority}
	channelSyncLock.Lock()
	group2model2channels["domestic"] = map[string][]int{"domestic-model": {channel.Id}}
	channelsIDM[channel.Id] = channel
	channelSyncLock.Unlock()

	selected, err := GetRandomSatisfiedChannel("domestic", "domestic-model", 0, "/v1/chat/completions")
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, channel.Id, selected.Id)
}

func TestProtocolPreferenceLeavesUnclassifiedChannelsInCompetition(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	openAIPriority := int64(10)
	neutralPriority := int64(100)
	openAIChannel := &Channel{Id: 806, Type: constant.ChannelTypeOpenAI, Priority: &openAIPriority}
	moonshotChannel := &Channel{Id: 807, Type: constant.ChannelTypeMoonshot, Priority: &neutralPriority}
	channelSyncLock.Lock()
	group2model2channels["domestic"] = map[string][]int{"domestic-model": {openAIChannel.Id, moonshotChannel.Id}}
	channelsIDM[openAIChannel.Id] = openAIChannel
	channelsIDM[moonshotChannel.Id] = moonshotChannel
	channelSyncLock.Unlock()

	selected, err := GetRandomSatisfiedChannel("domestic", "domestic-model", 0, "/v1/chat/completions")
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, moonshotChannel.Id, selected.Id)
	assert.Equal(t, TextProtocolUnknown, ChannelNativeTextProtocol(moonshotChannel))
}

func TestProtocolPreferenceDoesNotMakeAdvancedCustomPreferred(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	advancedPriority := int64(10)
	anthropicPriority := int64(100)
	advancedChannel := &Channel{Id: 808, Type: constant.ChannelTypeAdvancedCustom, Priority: &advancedPriority}
	anthropicChannel := &Channel{Id: 809, Type: constant.ChannelTypeAnthropic, Priority: &anthropicPriority}
	channelSyncLock.Lock()
	group2model2channels["domestic"] = map[string][]int{"domestic-model": {advancedChannel.Id, anthropicChannel.Id}}
	channelsIDM[advancedChannel.Id] = advancedChannel
	channelsIDM[anthropicChannel.Id] = anthropicChannel
	channelSyncLock.Unlock()

	selected, err := GetRandomSatisfiedChannel("domestic", "domestic-model", 0, "/v1/chat/completions")
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, anthropicChannel.Id, selected.Id)
}

func TestAffinityProtocolAllowedOnlyWhenNoNativeCandidateExists(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	priority := int64(100)
	openAIChannel := &Channel{Id: 810, Type: constant.ChannelTypeOpenAI, Priority: &priority}
	anthropicChannel := &Channel{Id: 811, Type: constant.ChannelTypeAnthropic, Priority: &priority}
	channelSyncLock.Lock()
	group2model2channels["domestic"] = map[string][]int{"domestic-model": {openAIChannel.Id, anthropicChannel.Id}}
	channelsIDM[openAIChannel.Id] = openAIChannel
	channelsIDM[anthropicChannel.Id] = anthropicChannel
	channelSyncLock.Unlock()

	assert.False(t, ChannelProtocolAffinityAllowed(anthropicChannel, "domestic", "domestic-model", "/v1/chat/completions"))

	channelSyncLock.Lock()
	group2model2channels["domestic"]["domestic-model"] = []int{anthropicChannel.Id}
	channelSyncLock.Unlock()
	assert.True(t, ChannelProtocolAffinityAllowed(anthropicChannel, "domestic", "domestic-model", "/v1/chat/completions"))
}

func TestGetRandomSatisfiedChannelFallsBackAfterNativeChannelIsSkipped(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	openAIPriority := int64(10)
	anthropicPriority := int64(100)
	openAIChannel := &Channel{Id: 804, Type: constant.ChannelTypeOpenAI, Priority: &openAIPriority}
	anthropicChannel := &Channel{Id: 805, Type: constant.ChannelTypeAnthropic, Priority: &anthropicPriority}
	channelSyncLock.Lock()
	group2model2channels["domestic"] = map[string][]int{"domestic-model": {openAIChannel.Id, anthropicChannel.Id}}
	channelsIDM[openAIChannel.Id] = openAIChannel
	channelsIDM[anthropicChannel.Id] = anthropicChannel
	channelSyncLock.Unlock()

	selected, err := GetRandomSatisfiedChannelWithOptions("domestic", "domestic-model", 0, "/v1/chat/completions", ChannelSelectionOptions{
		SkipChannelIDs: map[int]struct{}{openAIChannel.Id: {}},
	})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, anthropicChannel.Id, selected.Id)
}

func TestGetChannelWithOptionsPrefersNativeTextProtocolWithoutMemoryCache(t *testing.T) {
	oldMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = oldMemoryCacheEnabled })
	require.NoError(t, DB.AutoMigrate(&Channel{}, &Ability{}))

	group := "native-protocol-db-group"
	modelName := "native-protocol-db-model"
	openAIPriority := int64(10)
	anthropicPriority := int64(100)
	openAIChannel := Channel{
		Name: "openai-native", Type: constant.ChannelTypeOpenAI, Key: "key", Status: common.ChannelStatusEnabled,
		Group: group, Models: modelName, Priority: &openAIPriority,
	}
	anthropicChannel := Channel{
		Name: "claude-native", Type: constant.ChannelTypeAnthropic, Key: "key", Status: common.ChannelStatusEnabled,
		Group: group, Models: modelName, Priority: &anthropicPriority,
	}
	require.NoError(t, DB.Create(&openAIChannel).Error)
	require.NoError(t, DB.Create(&anthropicChannel).Error)
	require.NoError(t, DB.Create(&Ability{Group: group, Model: modelName, ChannelId: openAIChannel.Id, Enabled: true, Priority: &openAIPriority}).Error)
	require.NoError(t, DB.Create(&Ability{Group: group, Model: modelName, ChannelId: anthropicChannel.Id, Enabled: true, Priority: &anthropicPriority}).Error)
	t.Cleanup(func() {
		_ = DB.Where("channel_id IN ?", []int{openAIChannel.Id, anthropicChannel.Id}).Delete(&Ability{}).Error
		_ = DB.Delete(&Channel{}, "id IN ?", []int{openAIChannel.Id, anthropicChannel.Id}).Error
	})

	selected, err := GetChannelWithOptions(group, modelName, 0, "/v1/chat/completions", ChannelSelectionOptions{})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, openAIChannel.Id, selected.Id)
}

func TestGetRandomSatisfiedChannelWithOptionsFindsLegacyImageAliasForCanonicalModel(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)
	channel := &Channel{Id: 701, OtherSettings: `{"image_dimension_support":"any"}`}
	channelSyncLock.Lock()
	group2model2channels["image-group"] = map[string][]int{"gpt-image-2-2k": {channel.Id}}
	channelsIDM[channel.Id] = channel
	channelSyncLock.Unlock()

	selected, err := GetRandomSatisfiedChannelWithOptions("image-group", "gpt-image-2", 0, "", ChannelSelectionOptions{
		ImageModelName: "gpt-image-2",
		ImageRequirements: &ImageSelectionRequirements{
			CanonicalModel: "gpt-image-2",
			Size:           "2k",
			Tier:           "2k",
		},
	})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, channel.Id, selected.Id)
}

func TestGetRandomSatisfiedChannelWithOptionsUsesOnlyCompatibleImageAliasTier(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	square := &Channel{Id: 702, Priority: int64Ptr(120)}
	oneK := &Channel{
		Id:            703,
		Models:        "gpt-image-2-1k",
		Priority:      int64Ptr(100),
		OtherSettings: `{"image_dimension_support":"any"}`,
	}
	channelSyncLock.Lock()
	group2model2channels["image-group"] = map[string][]int{
		"gpt-image-2":    {square.Id},
		"gpt-image-2-1k": {oneK.Id},
	}
	channelsIDM[square.Id] = square
	channelsIDM[oneK.Id] = oneK
	channelSyncLock.Unlock()

	selected, err := GetRandomSatisfiedChannelWithOptions("image-group", "gpt-image-2", 0, "", ChannelSelectionOptions{
		ImageModelName: "gpt-image-2",
		ImageRequirements: &ImageSelectionRequirements{
			CanonicalModel:  "gpt-image-2",
			Size:            "650x1024",
			Tier:            "1k",
			Width:           650,
			Height:          1024,
			ExactDimensions: true,
		},
	})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, oneK.Id, selected.Id)

	selected, err = GetRandomSatisfiedChannelWithOptions("image-group", "gpt-image-2", 0, "", ChannelSelectionOptions{
		ImageModelName: "gpt-image-2",
		ImageRequirements: &ImageSelectionRequirements{
			CanonicalModel:  "gpt-image-2",
			Size:            "1536x1024",
			Tier:            "2k",
			Width:           1536,
			Height:          1024,
			ExactDimensions: true,
		},
	})
	require.NoError(t, err)
	assert.Nil(t, selected)
}

func TestGetRandomSatisfiedChannelWithOptionsRoutesCanonicalImageByResolutionTier(t *testing.T) {
	resetChannelPoolRuntimeForTest(t)
	resetChannelPoolSelectionCacheForTest(t)

	oneK := &Channel{
		Id:       704,
		Models:   "gpt-image-2",
		Priority: int64Ptr(120),
		OtherSettings: `{"image_dimension_support":"any","image_model_capabilities":` +
			`{"gpt-image-2":{"max_tier":"1k","shape":"exact"}}}`,
	}
	twoAndFourK := &Channel{
		Id:            705,
		Models:        "gpt-image-2,gpt-image-2-2k,gpt-image-2-4k",
		Priority:      int64Ptr(100),
		OtherSettings: `{"image_dimension_support":"any"}`,
	}
	channelSyncLock.Lock()
	group2model2channels["gpt-image-2"] = map[string][]int{
		"gpt-image-2":    {oneK.Id, twoAndFourK.Id},
		"gpt-image-2-2k": {twoAndFourK.Id},
		"gpt-image-2-4k": {twoAndFourK.Id},
	}
	channelsIDM[oneK.Id] = oneK
	channelsIDM[twoAndFourK.Id] = twoAndFourK
	channelSyncLock.Unlock()

	tests := []struct {
		name   string
		size   string
		tier   operation_setting.ImageResolutionTier
		width  int
		height int
		wantID int
	}{
		{name: "one k portrait", size: "650x1024", tier: operation_setting.ImageResolutionTier1K, width: 650, height: 1024, wantID: oneK.Id},
		{name: "two k landscape", size: "1536x1024", tier: operation_setting.ImageResolutionTier2K, width: 1536, height: 1024, wantID: twoAndFourK.Id},
		{name: "four k portrait", size: "2160x3840", tier: operation_setting.ImageResolutionTier4K, width: 2160, height: 3840, wantID: twoAndFourK.Id},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selected, err := GetRandomSatisfiedChannelWithOptions("gpt-image-2", "gpt-image-2", 0, "/v1/images/generations", ChannelSelectionOptions{
				ImageModelName: "gpt-image-2",
				ImageRequirements: &ImageSelectionRequirements{
					CanonicalModel:  "gpt-image-2",
					Size:            tt.size,
					Tier:            tt.tier,
					Width:           tt.width,
					Height:          tt.height,
					ExactDimensions: true,
				},
			})
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, tt.wantID, selected.Id)
		})
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}
