package interactionrelay

import "testing"

func TestAuthenticatorMapsFingerprintOnly(t *testing.T) {
	a, err := NewAuthenticator([]SourceConfig{{ID: "source-a", Fingerprint: "AA:BB"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.LookupFingerprint("aa:bb"); !ok {
		t.Fatal("fingerprint lookup failed")
	}
	if _, ok := a.LookupFingerprint("source-a"); ok {
		t.Fatal("source id treated as fingerprint")
	}
}
