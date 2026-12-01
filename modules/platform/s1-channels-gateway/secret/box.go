package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// Box шифрует и расшифровывает токены ботов ключом AES-256-GCM.
type Box struct {
	aead cipher.AEAD
}

// New создаёт Box из ключа длиной 32 байта в кодировке base64.
func New(keyBase64 string) (*Box, error) {
	key, err := base64.StdEncoding.DecodeString(keyBase64)
	if err != nil {
		return nil, errors.New("token key must be base64")
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("token key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("token key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("token key: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Encrypt возвращает nonce и шифротекст одним срезом.
func (b *Box) Encrypt(plain string) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("encrypt token: %w", err)
	}
	return b.aead.Seal(nonce, nonce, []byte(plain), nil), nil
}

func (b *Box) Decrypt(data []byte) (string, error) {
	n := b.aead.NonceSize()
	if len(data) < n {
		return "", errors.New("decrypt token: data too short")
	}
	plain, err := b.aead.Open(nil, data[:n], data[n:], nil)
	if err != nil {
		return "", errors.New("decrypt token: wrong key or corrupted data")
	}
	return string(plain), nil
}
