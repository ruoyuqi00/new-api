package model

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type repeatInputFileByte struct{}

func (repeatInputFileByte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestRelayInputFileBatchAndAccountTotal(t *testing.T) {
	mainType, logType := common.MainDatabaseType(), common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() { common.SetDatabaseTypes(mainType, logType) })
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	original := DB
	DB = db
	t.Cleanup(func() { DB = original })
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&User{}, &RelayInputFile{}, &RelayInputFileChunk{}))
	require.NoError(t, db.Create(&User{Id: 6301, Username: "input-total-test"}).Error)
	owner := RelayInputFileOwner{UserID: 6301, TokenID: 7361, Group: "files"}
	anotherKey := RelayInputFileOwner{UserID: 6301, TokenID: 7362, Group: "files"}
	ctx := context.Background()
	file := func(name string, size int) RelayInputFileUpload {
		return RelayInputFileUpload{Filename: name, Size: size, Reader: io.LimitReader(repeatInputFileByte{}, int64(size))}
	}

	_, err = CreateRelayInputFiles(ctx, owner, []RelayInputFileUpload{
		file("large.txt", MaxRelayInputUploadBytes), file("extra.txt", 1),
	})
	require.ErrorIs(t, err, ErrRelayInputFileLimit)
	meta, err := owner.List(ctx, "desc", 10, "")
	require.NoError(t, err)
	assert.Empty(t, meta)

	const secondSize = (1 << 20) + 29
	files, err := CreateRelayInputFiles(ctx, owner, []RelayInputFileUpload{
		file("large.txt", MaxRelayInputUploadBytes-secondSize), file("two-chunks.txt", secondSize),
	})
	require.NoError(t, err)
	require.Len(t, files, 2)
	assert.Equal(t, MaxRelayInputUploadBytes, files[0].Size+files[1].Size)
	assert.Empty(t, files[0].Content)
	_, err = CreateRelayInputFiles(ctx, anotherKey, []RelayInputFileUpload{file("extra.txt", 1)})
	require.ErrorIs(t, err, ErrRelayInputFileLimit)

	var downloaded bytes.Buffer
	err = owner.CopyContent(ctx, files[1].ID, func(info *RelayInputFile) (io.Writer, error) {
		assert.Equal(t, secondSize, info.Size)
		return &downloaded, nil
	})
	require.NoError(t, err)
	assert.Equal(t, bytes.Repeat([]byte("a"), secondSize), downloaded.Bytes())
	deleted, err := owner.Delete(ctx, files[1].ID)
	require.NoError(t, err)
	assert.True(t, deleted)
	var chunks int64
	require.NoError(t, db.Model(&RelayInputFileChunk{}).Where("file_id = ?", files[1].ID).Count(&chunks).Error)
	assert.Zero(t, chunks)
	_, err = CreateRelayInputFiles(ctx, anotherKey, []RelayInputFileUpload{file("extra.txt", 1)})
	require.NoError(t, err)
}
