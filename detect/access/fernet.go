package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// fernetKey is the Stealth Bench V2 dataset key. The benchmark derives it in the open
// (base64url(sha256("Stealth_Bench_V2"))): the encryption only keeps the site list out of training
// data, it is not access control. Its authors ask that the decrypted tasks not be published, so they
// are only ever written under detect/out, which git ignores.
func fernetKey() []byte {
	sum := sha256.Sum256([]byte("Stealth_Bench_V2"))
	return sum[:]
}

// decryptFernet opens a Fernet token (version 0x80, timestamp, IV, AES-128-CBC ciphertext, HMAC-SHA256)
// with a 32-byte key: the first half signs, the second half encrypts.
func decryptFernet(key []byte, token string) ([]byte, error) {
	data, err := base64.URLEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil {
		return nil, err
	}

	if len(key) != 32 || len(data) < 1+8+16+32+aes.BlockSize || data[0] != 0x80 {
		return nil, errors.New("not a Fernet token")
	}

	body, signature := data[:len(data)-32], data[len(data)-32:]

	mac := hmac.New(sha256.New, key[:16])
	mac.Write(body)

	if !hmac.Equal(mac.Sum(nil), signature) {
		return nil, errors.New("the Fernet signature does not match")
	}

	iv, ciphertext := body[9:25], body[25:]
	if len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("the Fernet ciphertext is not whole blocks")
	}

	block, err := aes.NewCipher(key[16:])
	if err != nil {
		return nil, err
	}

	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)

	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
		return nil, errors.New("the Fernet padding is wrong")
	}

	return plain[:len(plain)-pad], nil
}
