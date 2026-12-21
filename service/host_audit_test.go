package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadHostAuditSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	require.NoError(t, os.WriteFile(path, []byte(`{
		"collected_at": 1700000100, "ssh": "ok", "fail2ban": "ok", "state": "untrusted",
		"events": [
			{"timestamp": 1700000020, "kind": "ssh_success", "ip": "::ffff:192.0.2.2", "username": "audit-test", "remote_port": 42000, "local_port": 2222, "jail": "ignored"},
			{"timestamp": 1700000040, "kind": "ban", "ip": "2001:db8::1", "jail": "sshd", "username": "ignored", "local_port": 22},
			{"timestamp": 1700000070, "kind": "raw", "ip": "192.0.2.4"},
			{"timestamp": 1700000030, "kind": "ssh_failure", "ip": "invalid-address", "username": "ignore"}
		]
	}`), 0600))

	snapshot, err := ReadHostAuditSnapshot(path)
	require.NoError(t, err)
	assert.Equal(t, "ready", snapshot.State)
	assert.Equal(t, []HostAuditEvent{
		{Timestamp: 1700000040, Kind: "ban", IP: "2001:db8::1", Jail: "sshd"},
		{Timestamp: 1700000020, Kind: "ssh_success", IP: "192.0.2.2", Username: "audit-test", RemotePort: 42000, LocalPort: 2222},
	}, snapshot.Events)
}

func TestReadHostAuditSnapshotSourceStates(t *testing.T) {
	snapshot, err := ReadHostAuditSnapshot("")
	require.NoError(t, err)
	assert.Equal(t, "unconfigured", snapshot.State)
	assert.Empty(t, snapshot.Events)

	path := filepath.Join(t.TempDir(), "snapshot.json")
	_, err = ReadHostAuditSnapshot(path)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, []byte(`{"collected_at":1700000100,"ssh":"unavailable","fail2ban":"ok","events":[]}`), 0600))
	snapshot, err = ReadHostAuditSnapshot(path)
	require.NoError(t, err)
	assert.Equal(t, "unavailable", snapshot.SSH)
	assert.Equal(t, "ok", snapshot.Fail2ban)
	assert.Empty(t, snapshot.Events)
}
