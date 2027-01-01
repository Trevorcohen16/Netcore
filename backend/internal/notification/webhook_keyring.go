package notification

import (
	"errors"
	"regexp"
)

// SecretKeyring encrypts new webhook secrets with one active key while keeping
// explicitly configured older keys available for decrypting existing records.
// Key material must be supplied by the runtime secret manager, never the DB.
type SecretKeyring struct {
	activeID string
	keys     map[string]*SecretCipher
}

var secretKeyIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// NewSecretKeyring validates every configured key and requires the active key
// to be present. A missing active key must fail closed rather than fall back.
func NewSecretKeyring(activeID string, encodedKeys map[string]string) (*SecretKeyring, error) {
	if !secretKeyIDPattern.MatchString(activeID) || len(encodedKeys) == 0 {
		return nil, errors.New("a valid active webhook key ID and at least one key are required")
	}
	keys := make(map[string]*SecretCipher, len(encodedKeys))
	for id, encoded := range encodedKeys {
		if !secretKeyIDPattern.MatchString(id) {
			return nil, errors.New("webhook encryption key ID is invalid")
		}
		cipher, err := NewSecretCipher(encoded)
		if err != nil {
			return nil, errors.New("configured webhook encryption key is invalid")
		}
		keys[id] = cipher
	}
	if keys[activeID] == nil {
		return nil, errors.New("active webhook encryption key is not configured")
	}
	return &SecretKeyring{activeID: activeID, keys: keys}, nil
}

// ActiveKeyID returns the ID used for all newly encrypted secrets.
func (k *SecretKeyring) ActiveKeyID() string {
	if k == nil { return "" }
	return k.activeID
}

// Encrypt always uses the active key and returns its ID for persistence beside
// the ciphertext envelope.
func (k *SecretKeyring) Encrypt(plaintext, associatedData string) ([]byte, string, error) {
	if k == nil || k.keys[k.activeID] == nil {
		return nil, "", errors.New("webhook secret keyring is not configured")
	}
	envelope, err := k.keys[k.activeID].Encrypt(plaintext, associatedData)
	if err != nil { return nil, "", err }
	return envelope, k.activeID, nil
}

// Decrypt selects the exact historical key recorded with the endpoint. It
// never guesses another key, which prevents ambiguous key selection.
func (k *SecretKeyring) Decrypt(envelope []byte, keyID, associatedData string) (string, error) {
	if k == nil { return "", errors.New("webhook secret keyring is not configured") }
	cipher := k.keys[keyID]
	if cipher == nil { return "", errors.New("webhook encryption key ID is unknown") }
	return cipher.Decrypt(envelope, associatedData)
}

// Reencrypt decrypts with the recorded historical key and encrypts with the
// current active key, preserving tenant/endpoint associated-data binding.
func (k *SecretKeyring) Reencrypt(envelope []byte, oldKeyID, associatedData string) ([]byte, string, error) {
	plaintext, err := k.Decrypt(envelope, oldKeyID, associatedData)
	if err != nil { return nil, "", err }
	return k.Encrypt(plaintext, associatedData)
}
