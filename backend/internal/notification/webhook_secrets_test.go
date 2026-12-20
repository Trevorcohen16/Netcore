package notification

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func testSecretCipher(t *testing.T) *SecretCipher {
	t.Helper()
	key := bytes.Repeat([]byte{0x42}, 32)
	cipher, err := NewSecretCipher(base64.StdEncoding.EncodeToString(key))
	if err != nil { t.Fatal(err) }
	return cipher
}

func TestSecretCipherRoundTripAndContextBinding(t *testing.T) {
	c := testSecretCipher(t)
	secret := "01234567890123456789012345678901"
	context := "org-123:endpoint-456"
	envelope, err := c.Encrypt(secret, context)
	if err != nil { t.Fatal(err) }
	got, err := c.Decrypt(envelope, context)
	if err != nil || got != secret { t.Fatalf("decrypt mismatch: %v", err) }
	if _, err := c.Decrypt(envelope, "org-999:endpoint-456"); err == nil {
		t.Fatal("ciphertext must not decrypt under another tenant context")
	}
}

func TestSecretCipherRejectsTamperingAndUnknownVersion(t *testing.T) {
	c := testSecretCipher(t)
	envelope, err := c.Encrypt("01234567890123456789012345678901", "org:endpoint")
	if err != nil { t.Fatal(err) }
	envelope[len(envelope)-1] ^= 0x01
	if _, err := c.Decrypt(envelope, "org:endpoint"); err == nil {
		t.Fatal("tampered ciphertext must be rejected")
	}
	envelope[0] = 99
	if _, err := c.Decrypt(envelope, "org:endpoint"); err == nil {
		t.Fatal("unknown envelope version must be rejected")
	}
}

func TestSecretCipherRejectsInvalidConfigurationAndInput(t *testing.T) {
	for _, key := range []string{"", "not-base64", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := NewSecretCipher(key); err == nil { t.Errorf("expected invalid key rejection: %q", key) }
	}
	c := testSecretCipher(t)
	if _, err := c.Encrypt("short", "org:endpoint"); err == nil { t.Fatal("short secret must be rejected") }
	if _, err := c.Encrypt("01234567890123456789012345678901", " "); err == nil { t.Fatal("empty AAD must be rejected") }
}

func TestGenerateWebhookSecret(t *testing.T) {
	first, err := GenerateWebhookSecret()
	if err != nil { t.Fatal(err) }
	second, err := GenerateWebhookSecret()
	if err != nil { t.Fatal(err) }
	decoded, err := base64.RawURLEncoding.DecodeString(first)
	if err != nil || len(decoded) != 32 { t.Fatalf("generated secret is not 256-bit: %v", err) }
	if first == second { t.Fatal("generated secrets must be unique") }
}
