package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
)

func TestMigrationExemptionExpiresWithRelease(t *testing.T) {
	before, version := common.IsMasterNode, common.Version
	t.Cleanup(func() { common.IsMasterNode, common.Version = before, version })
	common.IsMasterNode, common.Version = true, "gateway-release"
	t.Setenv("MIGRATED_SCHEMA_FOR_VERSION", "gateway-release")
	assert.False(t, runStartupMigrations())
	common.Version = "next-release"
	assert.True(t, runStartupMigrations())
	t.Setenv("MIGRATED_SCHEMA_FOR_VERSION", "")
	assert.True(t, runStartupMigrations())
	common.IsMasterNode = false
	assert.False(t, runStartupMigrations())
}
