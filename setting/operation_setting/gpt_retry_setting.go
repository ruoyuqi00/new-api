package operation_setting

import (
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

type GPTRetrySetting struct {
	MaxRetries         int `json:"max_retries"`
	RetryWindowSeconds int `json:"retry_window_seconds"`
}

var gptRetrySetting = GPTRetrySetting{MaxRetries: 5, RetryWindowSeconds: 120}

func init() {
	config.GlobalConfig.Register("gpt_retry_setting", &gptRetrySetting)
}

// GetGPTRetrySetting returns a snapshot so live configuration changes do not
// extend a request that is already using its retry budget.
func GetGPTRetrySetting() GPTRetrySetting {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return gptRetrySetting
}

func ValidateGPTRetryOption(key, value string) error {
	minimum, maximum := 0, 10
	if key == "gpt_retry_setting.retry_window_seconds" {
		minimum, maximum = 1, 600
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < minimum || number > maximum {
		return fmt.Errorf("%s must be an integer between %d and %d", key, minimum, maximum)
	}
	return nil
}
