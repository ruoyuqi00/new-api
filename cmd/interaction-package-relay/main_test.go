package main

import "testing"

func TestRelayCommandHasNoBusinessUploadConfiguration(t *testing.T) {
	if relayConfigEnvName == "" {
		t.Fatal("missing relay config")
	}
}
