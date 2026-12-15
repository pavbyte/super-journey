package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
)

type Box struct {
	gcm   cipher.AEAD
	keyID string
}

func NewBox(keyB64, keyID string) (*Box, error) {
	raw, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		// try raw 32-byte string
		raw = []byte(keyB64)
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("encryption key must be 32 bytes (got %d)", len(raw))
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if keyID == "" {
		keyID = "v1"
	}
	return &Box{gcm: gcm, keyID: keyID}, nil
}

func (b *Box) KeyID() string { return b.keyID }

func (b *Box) Encrypt(plaintext []byte) (ciphertext, nonce []byte, err error) {
	nonce = make([]byte, b.gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = b.gcm.Seal(nil, nonce, plaintext, nil)
	return ciphertext, nonce, nil
}

func (b *Box) Decrypt(ciphertext, nonce []byte) ([]byte, error) {
	return b.gcm.Open(nil, nonce, ciphertext, nil)
}
