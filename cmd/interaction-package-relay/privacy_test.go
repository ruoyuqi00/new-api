package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionrelay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayHTTPDiagnosticsDoNotLogPeerAddresses(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "relay.json")
	data, err := common.Marshal(interactionrelay.Config{RootDir: t.TempDir()})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(configPath, data, 0600))
	t.Setenv(relayConfigEnvName, configPath)
	server, err := loadRelayServer()
	require.NoError(t, err)
	require.NotNil(t, server.ErrorLog, "nil uses the global logger, including TLS peer addresses")
	assert.Equal(t, io.Discard, server.ErrorLog.Writer())
}
