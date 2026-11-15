package interactionpackage

import "testing"

func TestManifestRejectsMalformed(t *testing.T) {
	var m PackageManifest
	if err := ParseManifest([]byte("{}"), &m); err == nil {
		t.Fatal("expected error")
	}
}
