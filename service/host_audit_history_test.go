package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHostAuditHistoryKeepsIndividualEventsAndAppliesCleanup(t *testing.T) {
	history, cleanup := t.TempDir(), t.TempDir()
	const older, newer = "2026-10-20", "2026-10-21"
	for _, day := range []string{older, newer} {
		stamp, err := time.ParseInLocation(time.DateOnly, day, hostHistoryZone)
		require.NoError(t, err)
		var records strings.Builder
		for i := 59; i >= 0; i-- {
			fmt.Fprintf(&records, "{\"id\":\"%064x\",\"timestamp\":%d,\"kind\":\"ssh_failure\",\"ip\":\"192.0.2.10\",\"remote_port\":%d}\n", i, stamp.Unix()+int64(i), 40000+i)
		}
		fmt.Fprintf(&records, "{\"id\":\"%064x\",\"timestamp\":%d,\"kind\":\"ssh_success\",\"ip\":\"192.0.2.11\",\"authentication\":\"publickey\",\"local_port\":24233}\n", 60, stamp.Unix())
		require.NoError(t, os.WriteFile(filepath.Join(history, day+".jsonl"), []byte(records.String()), 0600))
	}
	first, err := ReadHostAuditHistory(history, cleanup, "", "ssh_failure", "192.0.2.10", 1)
	require.NoError(t, err)
	assert.Equal(t, []string{newer, older}, first.Days)
	assert.Equal(t, newer, first.Day)
	assert.Equal(t, 60, first.Total)
	require.Len(t, first.Events, 50)
	assert.Equal(t, 40059, first.Events[0].RemotePort)
	assert.Zero(t, first.Events[0].LocalPort)

	second, err := ReadHostAuditHistory(history, cleanup, newer, "ssh_failure", "192.0.2.10", 2)
	require.NoError(t, err)
	require.Len(t, second.Events, 10)
	assert.Equal(t, 40009, second.Events[0].RemotePort)

	require.NoError(t, RequestHostAuditCleanup(cleanup, newer))
	require.NoError(t, RequestHostAuditCleanup(cleanup, newer))
	hidden, err := ReadHostAuditHistory(history, cleanup, older, "", "", 1)
	require.NoError(t, err)
	assert.Equal(t, []string{newer}, hidden.Days)
	assert.Empty(t, hidden.Events)
	kept, err := ReadHostAuditHistory(history, cleanup, newer, "ssh_success", "", 1)
	require.NoError(t, err)
	require.Len(t, kept.Events, 1)
	assert.Equal(t, 24233, kept.Events[0].LocalPort)
	assert.Equal(t, "publickey", kept.Events[0].Authentication)

	require.Error(t, RequestHostAuditCleanup(cleanup, "2100-01-01"))
	require.Error(t, RequestHostAuditCleanup(cleanup, "../latest"))
}
