package cangyuanmusic

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

func VoiceID(user, channel int, upstreamID string) (string, error) {
	aead, binding, err := voiceCipher(user, channel)
	if err != nil || upstreamID == "" || len(upstreamID) > 512 {
		return "", fmt.Errorf("invalid voice registration")
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return "voice_" + base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(upstreamID), binding)), nil
}

func ResolveVoiceID(user, channel int, voiceID string) (string, error) {
	aead, binding, err := voiceCipher(user, channel)
	encoded, ok := strings.CutPrefix(voiceID, "voice_")
	if err != nil || !ok || len(encoded) > 800 {
		return "", fmt.Errorf("invalid voice_id")
	}
	value, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(value) <= aead.NonceSize() {
		return "", fmt.Errorf("invalid voice_id")
	}
	plaintext, err := aead.Open(nil, value[:aead.NonceSize()], value[aead.NonceSize():], binding)
	if err != nil {
		return "", fmt.Errorf("voice_id is unavailable for this account")
	}
	return string(plaintext), nil
}

func voiceCipher(user, channel int) (cipher.AEAD, []byte, error) {
	key := sha256.Sum256([]byte("music-voice-v1\x00" + common.CryptoSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCM(block)
	return aead, fmt.Appendf(nil, "%d:%d", user, channel), err
}
