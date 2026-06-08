package service

import (
	"crypto/rand"
	"math/big"
)

const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// generateCode returns a cryptographically-random base62 string of length n.
func generateCode(n int) (string, error) {
	b := make([]byte, n)
	max := big.NewInt(int64(len(base62Alphabet)))
	for i := range b {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = base62Alphabet[idx.Int64()]
	}
	return string(b), nil
}
