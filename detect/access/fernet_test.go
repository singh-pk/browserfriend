package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

// seal makes a Fernet token the way Python's cryptography does, to check decryptFernet against.
func seal(key, plain []byte) string {
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	for range pad {
		plain = append(plain, byte(pad))
	}

	iv := []byte("0123456789abcdef")
	block, _ := aes.NewCipher(key[16:])
	ciphertext := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, plain)

	body := append(append([]byte{0x80, 0, 0, 0, 0, 0, 0, 0, 1}, iv...), ciphertext...)
	mac := hmac.New(sha256.New, key[:16])
	mac.Write(body)

	return base64.URLEncoding.EncodeToString(append(body, mac.Sum(nil)...))
}

func TestDecryptFernet(t *testing.T) {
	key := fernetKey()

	for _, plain := range []string{"", "x", "exactly sixteen!", `[{"task_id": "shs100-001"}]`} {
		got, err := decryptFernet(key, seal(key, []byte(plain)))
		if err != nil || string(got) != plain {
			t.Errorf("decrypt(%q) = %q, %v", plain, got, err)
		}
	}

	token := []byte(seal(key, []byte("data")))
	token[20] ^= 1

	if _, err := decryptFernet(key, string(token)); err == nil {
		t.Error("a changed token decrypted")
	}
}
