// Package atrest encrypts Herald-owned files that are not SQLite databases.
package atrest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

const (
	fileMagic = "HERALD-ATREST-1\n"
	lineMagic = "HERALD1."
)

func aead(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("data encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts plaintext with AES-256-GCM and binds it to aad.
func Seal(key, aad, plain []byte) ([]byte, error) {
	gcm, err := aead(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(fileMagic)+len(nonce)+len(plain)+gcm.Overhead())
	out = append(out, fileMagic...)
	return gcm.Seal(append(out, nonce...), nonce, plain, aad), nil
}

// Open decrypts a sealed file. Legacy plaintext is returned unchanged so
// callers can migrate on the next write.
func Open(key, aad, data []byte) ([]byte, error) {
	if !IsSealed(data) {
		return data, nil
	}
	gcm, err := aead(key)
	if err != nil {
		return nil, err
	}
	payload := data[len(fileMagic):]
	if len(payload) < gcm.NonceSize() {
		return nil, errors.New("truncated encrypted file")
	}
	plain, err := gcm.Open(nil, payload[:gcm.NonceSize()], payload[gcm.NonceSize():], aad)
	if err != nil {
		return nil, errors.New("cannot decrypt file; restore the original mailbox data key")
	}
	return plain, nil
}

func IsSealed(data []byte) bool {
	return strings.HasPrefix(string(data), fileMagic)
}

// SealLine encrypts one append-only record.
func SealLine(key, aad, plain []byte) (string, error) {
	gcm, err := aead(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plain, aad)
	return lineMagic + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// OpenLine decrypts one append-only record. Legacy plaintext JSON is returned
// unchanged.
func OpenLine(key, aad []byte, line string) ([]byte, error) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, lineMagic) {
		return []byte(line), nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(line, lineMagic))
	if err != nil {
		return nil, errors.New("invalid encrypted record")
	}
	gcm, err := aead(key)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("truncated encrypted record")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], aad)
	if err != nil {
		return nil, errors.New("cannot decrypt record; restore the original mailbox data key")
	}
	return plain, nil
}
