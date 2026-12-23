package model

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

const (
	RelayInputFilePrefix   = "file-yu-"
	MaxRelayInputFileBytes = 1 << 20
	maxRelayInputFiles     = 8
	relayInputFileLifetime = 24 * time.Hour
)

var ErrRelayInputFileLimit = errors.New("input file storage limit reached")

type RelayInputFile struct {
	ID        string `json:"id" gorm:"primaryKey;size:48"`
	UserID    int    `json:"-" gorm:"index:idx_relay_input_file_owner"`
	TokenID   int    `json:"-" gorm:"index:idx_relay_input_file_owner"`
	Scope     []byte `json:"-" gorm:"column:scope_group;size:256;index:idx_relay_input_file_owner"`
	Filename  string `json:"filename" gorm:"size:255"`
	Size      int    `json:"bytes"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at" gorm:"index"`
	Content   []byte `json:"-" gorm:"size:1048576"`
}

type RelayInputFileOwner struct {
	UserID  int
	TokenID int
	Group   string
}

func IsRelayInputFileID(id string) bool {
	if len(id) != len(RelayInputFilePrefix)+32 || !strings.HasPrefix(id, RelayInputFilePrefix) {
		return false
	}
	return !strings.ContainsFunc(id[len(RelayInputFilePrefix):], func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

func CreateRelayInputFile(ctx context.Context, owner RelayInputFileOwner, name string, content []byte) (*RelayInputFile, error) {
	suffix, err := common.GenerateRandomCharsKey(32)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	file := &RelayInputFile{
		ID: RelayInputFilePrefix + strings.ToLower(suffix), UserID: owner.UserID, TokenID: owner.TokenID, Scope: []byte(owner.Group),
		Filename: name, Size: len(content), Content: content, CreatedAt: now.Unix(), ExpiresAt: now.Add(relayInputFileLifetime).Unix(),
	}
	// Suppress SQL argument logging for writes that contain private document contents.
	db := DB.WithContext(ctx).Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	err = db.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, owner.UserID).Error; err != nil {
			return err
		}
		var count int64
		err := tx.Model(&RelayInputFile{}).Where("user_id = ? AND expires_at > ?", owner.UserID, now.Unix()).Count(&count).Error
		if err != nil {
			return err
		}
		if count >= maxRelayInputFiles {
			return ErrRelayInputFileLimit
		}
		return tx.Create(file).Error
	})
	if err != nil {
		return nil, err
	}
	return file, nil
}

func (owner RelayInputFileOwner) activeFiles(ctx context.Context) *gorm.DB {
	return DB.WithContext(ctx).Model(&RelayInputFile{}).
		Where("user_id = ? AND token_id = ? AND scope_group = ? AND expires_at > ?", owner.UserID, owner.TokenID, []byte(owner.Group), common.GetTimestamp())
}

func (owner RelayInputFileOwner) List(ctx context.Context) ([]RelayInputFile, error) {
	var files []RelayInputFile
	err := owner.activeFiles(ctx).Omit("content").Order("created_at DESC, id DESC").Find(&files).Error
	return files, err
}

func (owner RelayInputFileOwner) Get(ctx context.Context, id string, withContent bool) (*RelayInputFile, error) {
	query := owner.activeFiles(ctx).Where("id = ?", id)
	if !withContent {
		query = query.Omit("content")
	}
	var file RelayInputFile
	result := query.Limit(1).Find(&file)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &file, nil
}

func (owner RelayInputFileOwner) Delete(ctx context.Context, id string) (bool, error) {
	result := owner.activeFiles(ctx).Where("id = ?", id).Delete(&RelayInputFile{})
	return result.RowsAffected != 0, result.Error
}

func DeleteExpiredRelayInputFiles() error {
	return DB.Where("expires_at <= ?", common.GetTimestamp()).Delete(&RelayInputFile{}).Error
}
