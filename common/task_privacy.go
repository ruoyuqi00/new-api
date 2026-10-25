package common

import "strings"

// SanitizeTaskFailureReason projects stored failures without exposing channel
// identifiers. Apply it when reading history so administrator records stay intact.
func SanitizeTaskFailureReason(reason string) string {
	lower := strings.ToLower(reason)
	for _, marker := range []string{"channel id", "channel_id", "channelid", "channel #", "channel=", "渠道"} {
		if strings.Contains(lower, marker) {
			return "The task service is temporarily unavailable. Please try again later."
		}
	}
	return reason
}
