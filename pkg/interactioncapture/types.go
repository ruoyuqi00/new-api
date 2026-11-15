package interactioncapture

import "time"

const DrainGrace = 30 * time.Minute

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type Event struct {
	EventID       string    `json:"event_id"`
	Timestamp     time.Time `json:"timestamp"`
	Model         string    `json:"model"`
	UpstreamModel string    `json:"upstream_model,omitempty"`
	Endpoint      string    `json:"endpoint"`
	RequestText   string    `json:"request_text"`
	ResponseText  string    `json:"response_text"`
	Status        string    `json:"status"`
	InputBytes    int64     `json:"input_bytes"`
	OutputBytes   int64     `json:"output_bytes"`
	Usage
}

type ModelSummary struct {
	Requests         int64 `json:"requests"`
	InputBytes       int64 `json:"input_bytes"`
	OutputBytes      int64 `json:"output_bytes"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
}

type Summary struct {
	UnsealedParts        int                     `json:"unsealed_parts"`
	Date                 string                  `json:"date"`
	Timezone             string                  `json:"timezone"`
	WindowStart          time.Time               `json:"window_start"`
	WindowEnd            time.Time               `json:"window_end"`
	RawTextPersisted     bool                    `json:"raw_text_persisted"`
	TotalRequests        int64                   `json:"total_requests"`
	InputBytes           int64                   `json:"input_bytes"`
	OutputBytes          int64                   `json:"output_bytes"`
	JSONLBytes           int64                   `json:"jsonl_bytes"`
	CompressedBytes      int64                   `json:"compressed_bytes"`
	EncryptedBytes       int64                   `json:"encrypted_bytes"`
	Models               map[string]ModelSummary `json:"models"`
	Dropped              map[string]int64        `json:"collector_rejections"`
	GatewayStatsRequired bool                    `json:"gateway_stats_required"`
}

type Window struct{ Start, End time.Time }

func (w Window) Contains(t time.Time) bool { return !t.Before(w.Start) && t.Before(w.End) }
