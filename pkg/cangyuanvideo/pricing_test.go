package cangyuanvideo

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewVideoModelsQuoteAndPricingMetadata(t *testing.T) {
	for _, tc := range []struct {
		model, request, unit, tier string
		amount, unitPrice          float64
	}{
		{"kling-4.5", `{"prompt":"A lake"}`, "per_successful_task", "480p", 4.68, 4.68},
		{"kling-4.5", `{"prompt":"A lake","duration":45}`, "per_successful_task", "480p", 4.68, 4.68},
		{"kling-4.5-s", `{"prompt":"A lake"}`, "per_second", "480p", 1.32, 0.264},
		{"kling-4.5-s", `{"prompt":"A lake","resolution":"1080p","duration":45}`, "per_second", "1080p", 35.1, 0.78},
		{"muse-video-2.0", `{"prompt":"A lake"}`, "per_second", "720p", 0.288, 0.072},
		{"muse-video-2.0", `{"prompt":"A lake","duration":30,"previous_video":"https://example.com/clip.mp4","aspect_ratio":"21:9","mute_voice":false}`, "per_second", "720p", 2.16, 0.072},
		{"muse-video-60s", `{"prompt":"A lake"}`, "per_successful_task", "720p", 2.88, 2.88},
		{"muse-video-60s", `{"prompt":"Continue the shot","duration":40,"reference_videos":["https://example.com/clip.mp4"]}`, "per_successful_task", "720p", 2.88, 2.88},
		{"MAGI-2-TE", `{"prompt":"A lake"}`, "per_successful_task", "1080p", 3.96, 3.96},
		{"MAGI-2-TE", `{"prompt":"A lake","duration":28,"reference_audios":["https://example.com/a.mp3"]}`, "per_successful_task", "1080p", 3.96, 3.96},
		{"happywan-TE", `{"prompt":"A lake","duration":5,"resolution":"480P"}`, "per_successful_task", "480p", 4.14, 4.14},
		{"happywan-TE", `{"prompt":"A lake","duration":45,"resolution":"720p"}`, "per_successful_task", "720p", 7.2, 7.2},
		{"happywan-TE", `{"prompt":"A lake","duration":3}`, "per_successful_task", "1080p", 12.78, 12.78},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","duration":4,"resolution":"480p"}`, "per_second", "480p", 0.7776, 0.1944},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","reference_audios":["https://example.com/a.mp3"]}`, "per_second", "720p", 1.404, 0.2808},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","duration":60,"resolution":"1080p"}`, "per_second", "1080p", 28.512, 0.4752},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","duration":5,"resolution":"2K","first_image_url":"https://example.com/a.jpg"}`, "per_second", "2k", 4.104, 0.8208},
		{"sd23-seedance-2.0", `{"prompt":"A lake","duration":4,"resolution":"480p","aspect_ratio":"16:9"}`, "per_successful_task", "480p", 2.7, 2.7},
		{"sd23-seedance-2.0", `{"prompt":"A lake","duration":15,"resolution":"720p","aspect_ratio":"9:16"}`, "per_successful_task", "720p", 5.4, 5.4},
		{"sd23-seedance-2.0-fast", `{"prompt":"A lake","duration":5,"aspect_ratio":"16:9"}`, "per_successful_task", "720p", 4.14, 4.14},
		{"seedance-2.5-TE", `{"prompt":"A lake","duration":5,"resolution":"480P"}`, "per_successful_task", "480p", 3.6, 3.6},
		{"seedance-2.5-TE", `{"prompt":"A lake","duration":30,"resolution":"4K","aspect_ratio":"16:9"}`, "per_successful_task", "4k", 23.76, 23.76},
	} {
		t.Run(tc.model+tc.request, func(t *testing.T) {
			quote, err := QuoteDetails(tc.model, []byte(tc.request))
			require.NoError(t, err)
			assert.InDelta(t, tc.amount, quote.Amount, 1e-10)
			assert.InDelta(t, tc.unitPrice, quote.UnitPrice, 1e-10)
			assert.Equal(t, tc.unit, quote.Rate.Unit)
			metadata, _, ok := PricingMetadata(tc.model)
			require.True(t, ok)
			assert.Equal(t, tc.unit, string(metadata.BillingUnit))
			assert.InDelta(t, tc.unitPrice, metadata.Prices[tc.tier].Standard, 1e-10)
		})
	}
}

func TestNewVideoModelsRejectUnsupportedParameters(t *testing.T) {
	for _, tc := range []struct{ model, request string }{
		{"kling-4.5", `{"prompt":"A lake","resolution":"1080p"}`},
		{"kling-4.5", `{"prompt":"A lake","reference_videos":["https://example.com/ref.mp4"]}`},
		{"kling-4.5-s", `{"prompt":"A lake","resolution":"720p"}`},
		{"kling-4.5-s", `{"prompt":"A lake","duration":46}`},
		{"kling-4.5-s", `{"prompt":"A lake","first_image_url":"https://example.com/first.jpg","last_image_url":"https://example.com/last.jpg","reference_image_urls":["https://example.com/ref.jpg"]}`},
		{"muse-video-2.0", `{"prompt":"A lake","duration":31}`},
		{"muse-video-2.0", `{"prompt":"A lake","previous_video":"file:///clip.mp4"}`},
		{"muse-video-2.0", `{"prompt":"A lake","resolution":"1080p"}`},
		{"muse-video-60s", `{"prompt":"A lake","duration":61}`},
		{"muse-video-60s", `{"prompt":"A lake","reference_videos":["https://example.com/a.mp4","https://example.com/b.mp4"]}`},
		{"MAGI-2-TE", `{"prompt":"A lake","duration":29}`},
		{"MAGI-2-TE", `{"prompt":"A lake","first_image_url":"https://example.com/a.jpg"}`},
		{"MAGI-2-TE", `{"prompt":"A lake","reference_image_urls":["http://example.com/a.jpg"]}`},
		{"happywan-TE", `{"prompt":"A lake"}`},
		{"happywan-TE", `{"prompt":"A lake","duration":5,"last_image_url":"https://example.com/a.jpg"}`},
		{"happywan-TE", `{"prompt":"A lake","duration":2}`},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","duration":61}`},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","resolution":"4K"}`},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","first_image_url":"http://example.com/a.jpg"}`},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","first_image_url":"https://example.com/a.jpg","last_image_url":"https://example.com/b.jpg"}`},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","first_image_url":"https://example.com/a.jpg","reference_audios":["https://example.com/a.mp3"]}`},
		{"pixverse-v7-TE-s", `{"prompt":"A lake","reference_videos":["https://example.com/a.mp4"]}`},
		{"sd23-seedance-2.0", `{"prompt":"A lake","duration":5}`},
		{"sd23-seedance-2.0", `{"prompt":"A lake","duration":3,"aspect_ratio":"16:9"}`},
		{"sd23-seedance-2.0-fast", `{"prompt":"A lake","duration":5,"aspect_ratio":"16:9","resolution":"1080p"}`},
		{"seedance-2.5-TE", `{"prompt":"A lake","duration":5,"resolution":"4K","aspect_ratio":"21:9"}`},
		{"seedance-2.5-TE", `{"prompt":"A lake","duration":5,"resolution":"720p","aspect_ratio":"2:1"}`},
	} {
		t.Run(tc.model+tc.request, func(t *testing.T) {
			_, err := QuoteDetails(tc.model, []byte(tc.request))
			require.Error(t, err)
		})
	}
}

func TestRetiredVideoModelsRejectNewQuotes(t *testing.T) {
	for _, name := range []string{
		"MAGI-2-s", "sd17-seedance-2.0-s", "sd16-seedance-2.5-s", "seedance-2.5-flash", "wan8-wan3.0",
		"mu1-muse-director", "mu1-muse-podcast", "mu1-muse-video",
		"mu1-muse-video-20s", "mu1-muse-video-30s", "mu1-muse-video-40s",
		"mu1-muse-video-50s", "mu1-muse-video-60s",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := QuoteDetails(name, []byte(`{"prompt":"A lake"}`))
			require.ErrorContains(t, err, "currently unavailable")
			_, _, ok := PricingMetadata(name)
			assert.False(t, ok)
		})
	}
}

func TestQuoteWithRateUsesTheSameTierAsTheTaskPrice(t *testing.T) {
	total, rate, err := QuoteWithRate("grok-imagine-video", []byte(`{
		"duration":6,
		"resolution":"720p"
	}`))

	require.NoError(t, err)
	assert.InDelta(t, 0.792, total, 1e-12)
	assert.Equal(t, "per_second", rate.Unit)
	assert.InDelta(t, 6, rate.Seconds, 1e-12)

	_, fixedRate, err := QuoteWithRate("kl4-kling-4.0", []byte(`{}`))

	require.NoError(t, err)
	assert.Equal(t, "per_successful_task", fixedRate.Unit)
}

func TestNewVideoModelQuotesEnforcePublishedParameters(t *testing.T) {
	for _, tc := range []struct {
		model, request string
		price          float64
	}{
		{"MAGI-2", `{"prompt":"A lake","duration":5,"resolution":"1080p"}`, 4.68},
		{"mm5-minimax-h3", `{"prompt":"A lake"}`, 2.28},
		{"mm5-minimax-h3", `{"prompt":"A lake","duration":15,"resolution":"2K","first_image_url":"https://example.com/image.jpg"}`, 3.48},
		{"sd11-seedance-2.0", `{"prompt":"A lake","duration":4,"resolution":"1080p"}`, 22.68},
		{"sd11-seedance-2.0-fast", `{"prompt":"A lake","duration":4,"resolution":"480p"}`, 5.88},
		{"sd11-seedance-2.0-mini", `{"prompt":"A lake","duration":4,"resolution":"720p"}`, 6.84},
		{"sd11-seedance-2.5", `{"prompt":"A lake","duration":30,"resolution":"1080p"}`, 46.56},
		{"sd14-seedance-2.0-mini", `{"prompt":"A lake","duration":4,"resolution":"480p"}`, 1.71},
	} {
		t.Run(tc.model+tc.request, func(t *testing.T) {
			quote, err := QuoteDetails(tc.model, []byte(tc.request))
			require.NoError(t, err)
			assert.InDelta(t, tc.price, quote.Amount, 1e-10)
			assert.Equal(t, "per_successful_task", quote.Rate.Unit)
			metadata, _, ok := PricingMetadata(tc.model)
			require.True(t, ok)
			assert.InDelta(t, tc.price, metadata.Prices[strings.ToLower(quote.Resolution)].Standard, 1e-10)
		})
	}
	for _, tc := range []struct{ model, request string }{
		{"MAGI-2", `{"prompt":"A lake"}`},
		{"MAGI-2", `{"prompt":"A lake","duration":4}`},
		{"MAGI-2", `{"prompt":"A lake","duration":10,"resolution":"720p"}`},
		{"mm5-minimax-h3", `{"prompt":"A lake","last_image_url":"https://example.com/a.png"}`},
		{"mm5-minimax-h3", `{"prompt":"A lake","aspect_ratio":"16:9","first_image_url":"https://example.com/a.png"}`},
		{"sd14-seedance-2.0-mini", `{"prompt":"A lake","duration":5,"first_image_url":"https://example.com/a.png","reference_image_urls":["https://example.com/b.png"]}`},
	} {
		_, err := QuoteDetails(tc.model, []byte(tc.request))
		require.Error(t, err, tc.model+tc.request)
	}
}

func TestReferenceVideoQuoteReportsOutputReservationAndMeasuredRate(t *testing.T) {
	quote, err := QuoteDetails("happywan-TE-s", []byte(`{"resolution":"720P","duration":10,"reference_videos":["https://example.com/clip.mp4"]}`))
	require.NoError(t, err)
	assert.InDelta(t, 3.96, quote.Amount, 1e-10)
	assert.InDelta(t, 0.396, quote.UnitPrice, 1e-10)
	assert.Equal(t, "per_second", quote.Rate.Unit)
	assert.Equal(t, float64(10), quote.Rate.Seconds)
	assert.True(t, quote.Estimate)
	metadata, _, ok := PricingMetadata("happywan-TE-s")
	require.True(t, ok)
	assert.True(t, metadata.IncludesReferenceVideoSeconds)
	assert.InDelta(t, quote.UnitPrice, metadata.Prices["720p"].Standard, 1e-10)
}

func TestReferenceTierQuoteAddsThePublishedReferenceVideoSurcharge(t *testing.T) {
	quote, err := QuoteDetails("sd23-seedance-2.0-fast", []byte(`{
		"prompt":"A lake",
		"duration":10,
		"aspect_ratio":"16:9",
		"reference_videos":["https://example.com/ref.mp4"]
	}`))
	require.NoError(t, err)
	assert.InDelta(t, 7.74, quote.Amount, 1e-10)
	assert.InDelta(t, 7.74, quote.UnitPrice, 1e-10)
	metadata, _, ok := PricingMetadata("sd23-seedance-2.0-fast")
	require.True(t, ok)
	assert.InDelta(t, 4.14, metadata.Prices["720p"].Standard, 1e-10)
	require.NotNil(t, metadata.Prices["720p"].WithReferenceVideo)
	assert.InDelta(t, 4.5, *metadata.Prices["720p"].WithReferenceVideo, 1e-10)
}
