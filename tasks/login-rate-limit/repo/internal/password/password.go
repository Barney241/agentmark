package password

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	defaultIterations = 60_000
	saltBytes         = 16
	keyBytes          = 32
	scheme            = "pbkdf2-sha256"
)

var ErrMalformedHash = errors.New("password: malformed hash")

type Hasher struct {
	Iterations int
}

func NewHasher() Hasher {
	return Hasher{Iterations: defaultIterations}
}

func (h Hasher) Hash(plain string) (string, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, plain, salt, h.Iterations, keyBytes)
	if err != nil {
		return "", err
	}
	encode := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("%s$%d$%s$%s", scheme, h.Iterations, encode(salt), encode(key)), nil
}

func (h Hasher) Verify(encoded, plain string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != scheme {
		return false, ErrMalformedHash
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations <= 0 {
		return false, ErrMalformedHash
	}
	decode := base64.RawStdEncoding.DecodeString
	salt, err := decode(parts[2])
	if err != nil {
		return false, ErrMalformedHash
	}
	want, err := decode(parts[3])
	if err != nil {
		return false, ErrMalformedHash
	}
	got, err := pbkdf2.Key(sha256.New, plain, salt, iterations, len(want))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
