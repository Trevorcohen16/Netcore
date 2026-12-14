package auth

import "testing"

func TestHashPasswordAndVerify(t *testing.T) {
	password := "correct horse battery staple 2026"
	encoded, err := HashPassword(password)
	if err != nil { t.Fatalf("HashPassword() error = %v", err) }
	if encoded == password { t.Fatal("password must not be stored in plaintext") }
	if !VerifyPassword(encoded, password) { t.Fatal("VerifyPassword() rejected the correct password") }
	if VerifyPassword(encoded, "incorrect password") { t.Fatal("VerifyPassword() accepted an incorrect password") }
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	for _, encoded := range []string{"", "not-a-hash", "$argon2id$v=19$m=999999999,t=3,p=2$c2FsdHNhbHQ$a2V5"} {
		if VerifyPassword(encoded, "anything") { t.Fatalf("VerifyPassword() accepted malformed hash %q", encoded) }
	}
}
