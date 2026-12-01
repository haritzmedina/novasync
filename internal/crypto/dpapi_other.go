//go:build !windows

package crypto

// Encrypt is unsupported outside Windows.
func Encrypt(_ []byte) ([]byte, error) {
	return nil, ErrDPAPIUnsupported
}

// Decrypt is unsupported outside Windows.
func Decrypt(_ []byte) ([]byte, error) {
	return nil, ErrDPAPIUnsupported
}
