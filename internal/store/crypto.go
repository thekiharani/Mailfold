package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

const (
	encPrefix    = "enc:v2:"
	legacyPrefix = "enc:v1:"
)

type sealer struct{ aead cipher.AEAD }

func newSealer(key []byte) (*sealer, error) {
	if len(key) != 32 {
		return nil, errors.New("a 32-byte encryption key is required")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead: aead}, nil
}

// Bind ciphertext to its purpose, mailbox and provider ID.
func (s *sealer) seal(plain []byte, identity string) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := s.aead.Seal(nonce, nonce, plain, []byte(identity))
	return encPrefix + base64.StdEncoding.EncodeToString(out), nil
}

func (s *sealer) open(value, identity string) ([]byte, error) {
	if !strings.HasPrefix(value, encPrefix) {
		return nil, errors.New("expected encrypted data")
	}
	return s.decrypt(strings.TrimPrefix(value, encPrefix), []byte(identity))
}

func (s *sealer) decrypt(encoded string, aad []byte) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	ns := s.aead.NonceSize()
	if len(raw) < ns+s.aead.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	return s.aead.Open(nil, raw[:ns], raw[ns:], aad)
}

// Keep the existing JSONB columns. A JSON string contains the authenticated
// ciphertext while SQL NULL and the empty insights object remain sentinels.
func (s *sealer) sealJSON(raw, identity string) (string, error) {
	if !json.Valid([]byte(raw)) {
		return "", errors.New("invalid JSON payload")
	}
	encrypted, err := s.seal([]byte(raw), identity)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(encrypted)
	return string(data), err
}

func (s *sealer) openJSON(raw, identity string) (string, error) {
	var encrypted string
	if err := json.Unmarshal([]byte(raw), &encrypted); err != nil {
		return "", err
	}
	plain, err := s.open(encrypted, identity)
	return string(plain), err
}
