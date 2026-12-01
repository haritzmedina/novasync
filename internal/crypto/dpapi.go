package crypto

import (
	"encoding/json"
	"errors"
)

// ErrDPAPIUnsupported is returned on non-Windows platforms where DPAPI is unavailable.
var ErrDPAPIUnsupported = errors.New("windows DPAPI is only supported on Windows")

// EncryptString encrypts a UTF-8 string using Windows DPAPI.
// An empty string yields nil, nil.
func EncryptString(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	return Encrypt([]byte(s))
}

// DecryptString decrypts a DPAPI blob back into a UTF-8 string.
// An empty slice yields "", nil.
func DecryptString(blob []byte) (string, error) {
	if len(blob) == 0 {
		return "", nil
	}
	plain, err := Decrypt(blob)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// EncryptJSON marshals v to JSON and encrypts it via DPAPI.
func EncryptJSON[T any](v T) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return Encrypt(raw)
}

// DecryptJSON decrypts a DPAPI blob and unmarshals it into T.
// An empty blob returns the zero value of T without error.
func DecryptJSON[T any](blob []byte) (T, error) {
	var out T
	if len(blob) == 0 {
		return out, nil
	}
	plain, err := Decrypt(blob)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(plain, &out); err != nil {
		return out, err
	}
	return out, nil
}
