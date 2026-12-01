package crypto

import (
	"bytes"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	plain := []byte("super-secret-smb-password-\x00\xff")
	ct, err := Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if len(ct) == 0 || bytes.Equal(ct, plain) {
		t.Fatalf("expected non-empty ciphertext distinct from plaintext")
	}

	got, err := Decrypt(ct)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, plain)
	}
}

func TestEncryptDecryptStringAndJSON(t *testing.T) {
	type secretPayload struct {
		Password    string `json:"password"`
		S3SecretKey string `json:"s3_secret_key"`
	}

	ctStr, err := EncryptString("p@ssw0rd!")
	if err != nil {
		t.Fatalf("EncryptString failed: %v", err)
	}
	gotStr, err := DecryptString(ctStr)
	if err != nil {
		t.Fatalf("DecryptString failed: %v", err)
	}
	if gotStr != "p@ssw0rd!" {
		t.Fatalf("DecryptString mismatch: got %q", gotStr)
	}

	in := secretPayload{Password: "abc", S3SecretKey: "xyz/123"}
	ctJSON, err := EncryptJSON(in)
	if err != nil {
		t.Fatalf("EncryptJSON failed: %v", err)
	}
	gotJSON, err := DecryptJSON[secretPayload](ctJSON)
	if err != nil {
		t.Fatalf("DecryptJSON failed: %v", err)
	}
	if gotJSON != in {
		t.Fatalf("DecryptJSON mismatch: got %+v, want %+v", gotJSON, in)
	}
}

func TestEncryptDecryptEmptyInput(t *testing.T) {
	ct, err := Encrypt(nil)
	if err != nil || ct != nil {
		t.Fatalf("Encrypt(nil) = (%v, %v), want (nil, nil)", ct, err)
	}
	pt, err := Decrypt([]byte{})
	if err != nil || pt != nil {
		t.Fatalf("Decrypt(empty) = (%v, %v), want (nil, nil)", pt, err)
	}
	if s, err := DecryptString(nil); err != nil || s != "" {
		t.Fatalf("DecryptString(nil) = (%q, %v), want (\"\", nil)", s, err)
	}
}

func TestEncryptRandomnessAndTamperDetection(t *testing.T) {
	plain := []byte("identical-secret")
	ct1, err := Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt #1 failed: %v", err)
	}
	ct2, err := Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt #2 failed: %v", err)
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatalf("expected distinct DPAPI ciphertexts for identical plaintext")
	}

	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := Decrypt(tampered); err == nil {
		t.Fatalf("expected error decrypting tampered ciphertext")
	}
}
