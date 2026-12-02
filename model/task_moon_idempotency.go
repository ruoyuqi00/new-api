package model

import (
	"errors"

	"gorm.io/gorm/clause"
)

const (
	MoonVideoIdempotencyClaimed       = "claimed"
	MoonVideoIdempotencyReady         = "ready"
	MoonVideoIdempotencyWritePossible = "write_possible"
	MoonVideoIdempotencyAccepted      = "accepted"
	MoonVideoIdempotencyPending       = "pending"
	MoonVideoIdempotencyFailed        = "failed"
)

var ErrMoonVideoIdempotencyConflict = errors.New("idempotency key was already used with different parameters")

// MoonVideoIdempotency keeps the client identity separate from task submission
// ownership. Claims have no expiry: an interrupted owner must be reconciled,
// never replaced by another paid generation.
type MoonVideoIdempotency struct {
	ID             int64  `gorm:"primaryKey"`
	UserID         int    `gorm:"uniqueIndex:idx_moon_video_user_key,priority:1"`
	KeyHash        string `gorm:"type:varchar(64);uniqueIndex:idx_moon_video_user_key,priority:2"`
	RequestDigest  string `gorm:"type:varchar(64)"`
	PublicTaskID   string `gorm:"type:varchar(191);uniqueIndex:idx_moon_video_public_task"`
	UpstreamKey    string `gorm:"type:varchar(64)"`
	OwnerToken     string `gorm:"type:varchar(64)"`
	State          string `gorm:"type:varchar(20)"`
	ResponseStatus int
	ErrorCode      string `gorm:"type:varchar(191)"`
	ErrorMessage   string `gorm:"type:text"`
	CreatedAt      int64
	UpdatedAt      int64
}

func ClaimMoonVideoIdempotency(candidate *MoonVideoIdempotency) (*MoonVideoIdempotency, bool, error) {
	if err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "key_hash"}},
		DoNothing: true,
	}).Create(candidate).Error; err != nil {
		return nil, false, err
	}
	var record MoonVideoIdempotency
	if err := DB.Where("user_id = ? AND key_hash = ?", candidate.UserID, candidate.KeyHash).First(&record).Error; err != nil {
		return nil, false, err
	}
	if record.RequestDigest != candidate.RequestDigest {
		return nil, false, ErrMoonVideoIdempotencyConflict
	}
	// Compare the persisted random owner rather than RowsAffected. MySQL's
	// clientFoundRows setting can report a duplicate no-op as an affected row.
	if record.OwnerToken == candidate.OwnerToken {
		return &record, true, nil
	}
	if record.State != MoonVideoIdempotencyReady {
		return &record, false, nil
	}
	if err := DB.Model(&MoonVideoIdempotency{}).
		Where("id = ? AND state = ? AND owner_token = ?", record.ID, MoonVideoIdempotencyReady, record.OwnerToken).
		Updates(map[string]any{"state": MoonVideoIdempotencyClaimed, "owner_token": candidate.OwnerToken, "response_status": 0, "error_code": "", "error_message": ""}).Error; err != nil {
		return nil, false, err
	}
	if err := DB.First(&record, record.ID).Error; err != nil {
		return nil, false, err
	}
	return &record, record.OwnerToken == candidate.OwnerToken, nil
}

func UpdateMoonVideoIdempotency(record *MoonVideoIdempotency, state string, status int, code, message string) error {
	result := DB.Model(&MoonVideoIdempotency{}).
		Where("id = ? AND owner_token = ? AND state IN ?", record.ID, record.OwnerToken, []string{MoonVideoIdempotencyClaimed, MoonVideoIdempotencyWritePossible}).
		Updates(map[string]any{"state": state, "response_status": status, "error_code": code, "error_message": message})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	var persisted MoonVideoIdempotency
	if err := DB.First(&persisted, record.ID).Error; err != nil {
		return err
	}
	if persisted.OwnerToken == record.OwnerToken && persisted.State == state && persisted.ResponseStatus == status && persisted.ErrorCode == code && persisted.ErrorMessage == message {
		return nil
	}
	return errors.New("moon video idempotency claim is no longer owned")
}
