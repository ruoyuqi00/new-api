package perfmetrics

import (
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/groupavailability"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayPerformanceSampleExcludesEarlierAttempts(t *testing.T) {
	requestStart := time.Date(2026, 10, 14, 1, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                       string
		attempt, first             time.Time
		stream, hasTtft            bool
		wantLatency, wantFirstByte int64
		wantGeneration             int64
	}{
		{name: "successful retry stream", attempt: requestStart.Add(20 * time.Second), first: requestStart.Add(22 * time.Second), stream: true, hasTtft: true, wantLatency: 5000, wantFirstByte: 2000, wantGeneration: 3000},
		{name: "successful retry non-stream", attempt: requestStart.Add(20 * time.Second), first: requestStart.Add(22 * time.Second), wantLatency: 5000, wantGeneration: 5000},
		{name: "initial stream unchanged", first: requestStart.Add(22 * time.Second), stream: true, hasTtft: true, wantLatency: 25000, wantFirstByte: 22000, wantGeneration: 3000},
		{name: "retry previous attempt event only", attempt: requestStart.Add(20 * time.Second), first: requestStart.Add(5 * time.Second), stream: true, wantLatency: 5000, wantGeneration: 5000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{StartTime: requestStart, AttemptStartTime: tc.attempt, FirstResponseTime: tc.first, IsStream: tc.stream, OriginModelName: "gpt-test", UsingGroup: "sample"}
			sample := relayPerformanceSample(info, true, 60, requestStart.Add(25*time.Second))
			assert.Equal(t, tc.wantLatency, sample.LatencyMs)
			assert.Equal(t, tc.wantFirstByte, sample.TtftMs)
			assert.Equal(t, tc.wantGeneration, sample.GenerationMs)
			assert.Equal(t, tc.hasTtft, sample.HasTtft)
			assert.EqualValues(t, 60, sample.OutputTokens)
			assert.True(t, sample.Success)
		})
	}
}

func TestRecordRelaySampleRecordsClaudeWhenRequestPathWasRewritten(t *testing.T) {
	server := miniredis.RunT(t)
	originalRedisEnabled, originalRedis := common.RedisEnabled, common.RDB
	originalMonitoring := ratio_setting.AvailabilityMonitoring2JSONString()
	common.RedisEnabled = true
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	require.NoError(t, ratio_setting.UpdateAvailabilityMonitoringByJSONString(`{"专享Claude":true}`))
	hotBuckets = sync.Map{}
	t.Cleanup(func() {
		hotBuckets = sync.Map{}
		common.RedisEnabled = originalRedisEnabled
		common.RDB = originalRedis
		require.NoError(t, ratio_setting.UpdateAvailabilityMonitoringByJSONString(originalMonitoring))
	})

	RecordRelaySample(&relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatClaude,
		RequestURLPath:  "",
		UsingGroup:      "专享Claude",
		OriginModelName: "claude-sonnet-4-6",
		StartTime:       time.Now().Add(-time.Second),
	}, true, 1)

	summary, err := groupavailability.Query("专享Claude")
	require.NoError(t, err)
	require.Equal(t, int64(1), summary.RequestCount)
	require.Equal(t, int64(1), summary.SuccessCount)
}

func TestRecordRelaySampleRecordsTextGroupWhenMonitoringToggleIsUnavailable(t *testing.T) {
	server := miniredis.RunT(t)
	originalRedisEnabled, originalRedis := common.RedisEnabled, common.RDB
	originalMonitoring := ratio_setting.AvailabilityMonitoring2JSONString()
	common.RedisEnabled = true
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	require.NoError(t, ratio_setting.UpdateAvailabilityMonitoringByJSONString(`{}`))
	hotBuckets = sync.Map{}
	t.Cleanup(func() {
		hotBuckets = sync.Map{}
		common.RedisEnabled = originalRedisEnabled
		common.RDB = originalRedis
		require.NoError(t, ratio_setting.UpdateAvailabilityMonitoringByJSONString(originalMonitoring))
	})

	RecordRelaySample(&relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatClaude,
		RequestURLPath:  "/v1/messages",
		UsingGroup:      "专享Claude",
		OriginModelName: "claude-sonnet-4-6",
		StartTime:       time.Now().Add(-time.Second),
	}, true, 1)

	summary, err := groupavailability.Query("专享Claude")
	require.NoError(t, err)
	require.Equal(t, int64(1), summary.RequestCount)
	require.Equal(t, int64(1), summary.SuccessCount)
}

func TestIsTextRelayForAvailabilityExcludesMediaFormats(t *testing.T) {
	require.True(t, isTextRelayForAvailability(&relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
	}))
	require.False(t, isTextRelayForAvailability(&relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatOpenAIImage,
	}))
	require.False(t, isTextRelayForAvailability(&relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatTask,
	}))
}
