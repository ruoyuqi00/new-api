package model

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

const (
	RelayInputFilePrefix     = "file-yu-"
	ClaudeInputFilePrefix    = "file_yu_"
	MaxRelayInputUploadBytes = 64 << 20
	relayInputFileChunkSize  = 1 << 20
	relayInputFileLifetime   = 24 * time.Hour
)

var ErrRelayInputFileLimit = errors.New("input file storage limit reached")

type RelayInputFile struct {
	ID         string `json:"id" gorm:"primaryKey;size:48"`
	UserID     int    `json:"-" gorm:"index:idx_relay_input_file_owner"`
	TokenID    int    `json:"-" gorm:"index:idx_relay_input_file_owner"`
	Scope      []byte `json:"-" gorm:"column:scope_group;size:256;index:idx_relay_input_file_owner"`
	Filename   string `json:"filename" gorm:"size:255"`
	Size       int    `json:"bytes"`
	CreatedAt  int64  `json:"created_at"`
	ExpiresAt  int64  `json:"expires_at" gorm:"index"`
	ChunkCount int    `json:"-"`
	Content    []byte `json:"-" gorm:"size:1048576"` // Content of files stored before chunked uploads.
}

type RelayInputFileChunk struct {
	FileID  string `gorm:"primaryKey;size:48"`
	Ordinal int    `gorm:"primaryKey;autoIncrement:false"`
	Content []byte `gorm:"size:1048576"`
}

type RelayInputFileUpload struct {
	Filename string
	Size     int
	Reader   io.Reader
}

type RelayInputFileOwner struct {
	UserID  int
	TokenID int
	Group   string
	Claude  bool
}

func IsRelayInputFileID(id string) bool {
	return validInputFileID(id, RelayInputFilePrefix)
}

func IsClaudeInputFileID(id string) bool {
	return validInputFileID(id, ClaudeInputFilePrefix)
}

func validInputFileID(id, prefix string) bool {
	if len(id) != len(prefix)+32 || !strings.HasPrefix(id, prefix) {
		return false
	}
	return !strings.ContainsFunc(id[len(prefix):], func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

func (owner RelayInputFileOwner) fileIDPrefix() string {
	if owner.Claude {
		return ClaudeInputFilePrefix
	}
	return RelayInputFilePrefix
}

func CreateRelayInputFiles(ctx context.Context, owner RelayInputFileOwner, uploads []RelayInputFileUpload) ([]RelayInputFile, error) {
	total := 0
	for _, upload := range uploads {
		if upload.Reader == nil || upload.Size <= 0 || upload.Size > MaxRelayInputUploadBytes-total {
			return nil, ErrRelayInputFileLimit
		}
		total += upload.Size
	}
	now := time.Now()
	files := make([]RelayInputFile, 0, len(uploads))
	// Suppress SQL argument logging for writes that contain private document contents.
	db := DB.WithContext(ctx).Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	err := db.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, owner.UserID).Error; err != nil {
			return err
		}
		var activeBytes int64
		if err := tx.Model(&RelayInputFile{}).Select("COALESCE(SUM(size), 0)").
			Where("user_id = ? AND expires_at > ?", owner.UserID, now.Unix()).Scan(&activeBytes).Error; err != nil {
			return err
		}
		if activeBytes+int64(total) > MaxRelayInputUploadBytes {
			return ErrRelayInputFileLimit
		}
		buffer := make([]byte, min(relayInputFileChunkSize, total))
		for _, upload := range uploads {
			suffix, err := common.GenerateRandomCharsKey(32)
			if err != nil {
				return err
			}
			file := RelayInputFile{
				ID: owner.fileIDPrefix() + strings.ToLower(suffix), UserID: owner.UserID, TokenID: owner.TokenID, Scope: []byte(owner.Group),
				Filename: upload.Filename, Size: upload.Size, CreatedAt: now.Unix(), ExpiresAt: now.Add(relayInputFileLifetime).Unix(),
				ChunkCount: (upload.Size + relayInputFileChunkSize - 1) / relayInputFileChunkSize,
			}
			if err := tx.Create(&file).Error; err != nil {
				return err
			}
			remaining := file.Size
			for ordinal := 0; ordinal < file.ChunkCount; ordinal++ {
				chunk := buffer[:min(len(buffer), remaining)]
				if _, err := io.ReadFull(upload.Reader, chunk); err != nil {
					return err
				}
				if err := tx.Create(&RelayInputFileChunk{FileID: file.ID, Ordinal: ordinal, Content: chunk}).Error; err != nil {
					return err
				}
				remaining -= len(chunk)
			}
			files = append(files, file)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func (owner RelayInputFileOwner) activeFiles(ctx context.Context) *gorm.DB {
	return owner.scopeFiles(DB.WithContext(ctx))
}

func (owner RelayInputFileOwner) scopeFiles(db *gorm.DB) *gorm.DB {
	return db.Model(&RelayInputFile{}).
		Where("user_id = ? AND token_id = ? AND scope_group = ? AND expires_at > ?", owner.UserID, owner.TokenID, []byte(owner.Group), common.GetTimestamp()).
		Where("SUBSTR(id, 1, ?) = ?", len(owner.fileIDPrefix()), owner.fileIDPrefix())
}

func (owner RelayInputFileOwner) List(ctx context.Context, order string, limit int, after string) ([]RelayInputFile, error) {
	query := owner.activeFiles(ctx).Omit("content")
	cursorComparison := "(created_at < ? OR (created_at = ? AND id < ?))"
	orderBy := "created_at DESC, id DESC"
	if order == "asc" {
		cursorComparison = "(created_at > ? OR (created_at = ? AND id > ?))"
		orderBy = "created_at ASC, id ASC"
	}
	if after != "" {
		cursor, err := owner.Get(ctx, after)
		if err != nil {
			return nil, err
		}
		query = query.Where(cursorComparison, cursor.CreatedAt, cursor.CreatedAt, cursor.ID)
	}
	var files []RelayInputFile
	err := query.Order(orderBy).Limit(limit + 1).Find(&files).Error
	return files, err
}

func (owner RelayInputFileOwner) Get(ctx context.Context, id string) (*RelayInputFile, error) {
	var file RelayInputFile
	if err := owner.activeFiles(ctx).Where("id = ?", id).Omit("content").Take(&file).Error; err != nil {
		return nil, err
	}
	return &file, nil
}

func (owner RelayInputFileOwner) GetFilesByIDs(ctx context.Context, ids []string) ([]RelayInputFile, error) {
	files := make([]RelayInputFile, 0)
	err := owner.activeFiles(ctx).Where("id IN ?", ids).Omit("content").Order("created_at DESC, id DESC").Find(&files).Error
	return files, err
}

// CopyContent holds a consistent snapshot while a download or relay reads its chunks.
func (owner RelayInputFileOwner) CopyContent(ctx context.Context, id string, destination func(*RelayInputFile) (io.Writer, error)) error {
	options := &sql.TxOptions{ReadOnly: true}
	if !common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		options.Isolation = sql.LevelRepeatableRead
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var file RelayInputFile
		if err := owner.scopeFiles(tx).Where("id = ?", id).Omit("content").Take(&file).Error; err != nil {
			return err
		}
		writer, err := destination(&file)
		if err != nil {
			return err
		}
		if file.ChunkCount == 0 {
			var legacy RelayInputFile
			if err := tx.Select("content").Where("id = ?", id).Take(&legacy).Error; err != nil {
				return err
			}
			if len(legacy.Content) != file.Size {
				return io.ErrUnexpectedEOF
			}
			_, err = writer.Write(legacy.Content)
			return err
		}
		remaining := file.Size
		for ordinal := 0; ordinal < file.ChunkCount; ordinal++ {
			var chunk RelayInputFileChunk
			if err := tx.Where("file_id = ? AND ordinal = ?", id, ordinal).Take(&chunk).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return io.ErrUnexpectedEOF
				}
				return err
			}
			if len(chunk.Content) != min(remaining, relayInputFileChunkSize) {
				return io.ErrUnexpectedEOF
			}
			if _, err := writer.Write(chunk.Content); err != nil {
				return err
			}
			remaining -= len(chunk.Content)
		}
		if remaining != 0 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}, options)
}

func (owner RelayInputFileOwner) Delete(ctx context.Context, id string) (bool, error) {
	var deleted bool
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := owner.scopeFiles(tx).Where("id = ?", id).Delete(&RelayInputFile{})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		deleted = true
		return tx.Where("file_id = ?", id).Delete(&RelayInputFileChunk{}).Error
	})
	return deleted && err == nil, err
}

func DeleteExpiredRelayInputFiles() error {
	for {
		var expired []string
		if err := DB.Model(&RelayInputFile{}).Where("expires_at <= ?", common.GetTimestamp()).Limit(64).Pluck("id", &expired).Error; err != nil || len(expired) == 0 {
			return err
		}
		if err := DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("id IN ?", expired).Delete(&RelayInputFile{}).Error; err != nil {
				return err
			}
			return tx.Where("file_id IN ?", expired).Delete(&RelayInputFileChunk{}).Error
		}); err != nil {
			return err
		}
	}
}
