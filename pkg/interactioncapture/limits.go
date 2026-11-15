package interactioncapture

import (
	"errors"
	"os"
	"time"
)

func LoadWindow() (Window, error) {
	start, err := time.Parse(time.RFC3339, os.Getenv("INTERACTION_CAPTURE_START_AT"))
	if err != nil {
		return Window{}, errors.New("invalid capture start")
	}
	end, err := time.Parse(time.RFC3339, os.Getenv("INTERACTION_CAPTURE_END_AT"))
	if err != nil {
		return Window{}, errors.New("invalid capture end")
	}
	if !end.After(start) || end.Sub(start) > 24*time.Hour {
		return Window{}, errors.New("capture window must be positive and at most 24 hours")
	}
	return Window{Start: start, End: end}, nil
}
