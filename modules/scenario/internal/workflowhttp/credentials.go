package workflowhttp

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"fmt"
	"os"
)

func CredentialBox(env string) (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv(env))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("%s must contain a base64 encoded 32-byte key", env)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
