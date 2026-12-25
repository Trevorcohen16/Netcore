package notification

import (
	"encoding/base64"
	"testing"
)

func encodedTestKey(b byte) string {
	key := make([]byte, 32)
	for i := range key { key[i] = b }
	return base64.StdEncoding.EncodeToString(key)
}

func TestSecretKeyringEncryptsWithActiveAndDecryptsHistoricalKeys(t *testing.T) {
	oldKey, newKey := encodedTestKey(0x11), encodedTestKey(0x22)
	oldRing, err := NewSecretKeyring("old", map[string]string{"old": oldKey})
	if err != nil { t.Fatal(err) }
	secret := "a-webhook-secret-with-at-least-32-bytes"
	aad := "org-1:endpoint-1"
	oldEnvelope, oldID, err := oldRing.Encrypt(secret, aad)
	if err != nil || oldID != "old" { t.Fatalf("old key encryption failed: id=%q err=%v", oldID, err) }

	rotatedRing, err := NewSecretKeyring("new", map[string]string{"old": oldKey, "new": newKey})
	if err != nil { t.Fatal(err) }
	got, err := rotatedRing.Decrypt(oldEnvelope, oldID, aad)
	if err != nil || got != secret { t.Fatalf("historical key decrypt failed: %v", err) }

	newEnvelope, newID, err := rotatedRing.Reencrypt(oldEnvelope, oldID, aad)
	if err != nil || newID != "new" { t.Fatalf("reencryption failed: id=%q err=%v", newID, err) }
	got, err = rotatedRing.Decrypt(newEnvelope, newID, aad)
	if err != nil || got != secret { t.Fatalf("new key decrypt failed: %v", err) }
	if _, err := rotatedRing.Decrypt(oldEnvelope, "new", aad); err == nil {
		t.Fatal("ciphertext must not be decrypted with a mismatched key ID")
	}
	if _, err := rotatedRing.Decrypt(oldEnvelope, oldID, "org-2:endpoint-1"); err == nil {
		t.Fatal("ciphertext must remain bound to tenant and endpoint")
	}
}

func TestSecretKeyringRejectsInvalidConfiguration(t *testing.T) {
	cases := []struct { name, active string; keys map[string]string }{
		{"missing active", "new", map[string]string{"old": encodedTestKey(1)}},
		{"empty keys", "new", map[string]string{}},
		{"invalid key ID", "bad/key", map[string]string{"bad/key": encodedTestKey(1)}},
		{"invalid key material", "primary", map[string]string{"primary": "not-base64"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewSecretKeyring(tc.active, tc.keys); err == nil {
				t.Fatal("expected invalid keyring configuration to fail")
			}
		})
	}
}
