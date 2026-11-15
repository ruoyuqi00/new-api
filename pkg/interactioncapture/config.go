package interactioncapture

import (
	"errors"
	"filippo.io/age"
	"time"
)

type StoreConfig struct {
	RootDir      string
	SourceID     string
	Recipient    age.Recipient
	Timezone     *time.Location
	MaxPartBytes int64
}

var ErrCapacity = errors.New("interaction capture capacity exceeded")
