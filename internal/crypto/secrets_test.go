package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestEncryptDecrypt(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	box, err := NewBox(key, "v1")
	if err != nil {
		t.Fatal(err)
	}
	ct, nonce, err := box.Encrypt([]byte("super-secret"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := box.Decrypt(ct, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pt, []byte("super-secret")) {
		t.Fatalf("%s", pt)
	}
}
