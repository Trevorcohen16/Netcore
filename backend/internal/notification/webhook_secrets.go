package notification

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

// SecretCipher encrypts endpoint credentials using AES-256-GCM. The key must
// come from a secret manager or runtime environment, never from PostgreSQL.
type SecretCipher struct {
	aead cipher.AEAD
}

func NewSecretCipher(encodedKey string) (*SecretCipher, error) {
	encodedKey = strings.TrimSpace(encodedKey)
	if encodedKey == "" {
		return nil, errors.New("webhook encryption key is required")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("webhook encryption key must be base64-encoded 32-byte key material")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("webhook encryption cipher initialization failed")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("webhook encryption AEAD initialization failed")
	}
	return &SecretCipher{aead: aead}, nil
}

// GenerateWebhookSecret returns a cryptographically random 256-bit secret.
// The returned value is intended to be shown once to the endpoint creator.
func GenerateWebhookSecret() (string, error) {
	secret := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, secret); err != nil {
		return "", errors.New("webhook secret generation failed")
	}
	return base64.RawURLEncoding.EncodeToString(secret), nil
}

// Encrypt returns a versioned nonce+ciphertext envelope. associatedData must
// bind the ciphertext to its organization and endpoint identifiers.
func (c *SecretCipher) Encrypt(plaintext, associatedData string) ([]byte, error) {
	if c == nil || c.aead == nil {
		return nil, errors.New("webhook secret cipher is not configured")
	}
	if len(plaintext) < 32 || len(plaintext) > 256 {
		return nil, errors.New("webhook signing secret length is invalid")
	}
	if strings.TrimSpace(associatedData) == "" {
		return nil, errors.New("webhook secret context is required")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, errors.New("webhook secret nonce generation failed")
	}
	sealed := c.aead.Seal(nil, nonce, []byte(plaintext), []byte(associatedData))
	envelope := make([]byte, 1, 1+len(nonce)+len(sealed))
	envelope[0] = 1 // envelope format version
	envelope = append(envelope, nonce...)
	envelope = append(envelope, sealed...)
	return envelope, nil
}

// Decrypt authenticates both the ciphertext and its organization/endpoint
// context. It never returns unauthenticated plaintext.
func (c *SecretCipher) Decrypt(envelope []byte, associatedData string) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("webhook secret cipher is not configured")
	}
	if len(envelope) < 1+c.aead.NonceSize()+c.aead.Overhead() || envelope[0] != 1 {
		return "", errors.New("webhook secret envelope is invalid")
	}
	if strings.TrimSpace(associatedData) == "" {
		return "", errors.New("webhook secret context is required")
	}
	nonceEnd := 1 + c.aead.NonceSize()
	plaintext, err := c.aead.Open(nil, envelope[1:nonceEnd], envelope[nonceEnd:], []byte(associatedData))
	if err != nil {
		return "", errors.New("webhook secret authentication failed")
	}
	return string(plaintext), nil
}
