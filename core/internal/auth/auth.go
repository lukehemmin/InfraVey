package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/argon2"
)

var encoding = base64.RawURLEncoding

func Token() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return encoding.EncodeToString(b), nil
}

func TokenHash(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

func EqualToken(a, b string) bool { return subtle.ConstantTimeCompare(TokenHash(a), TokenHash(b)) == 1 }

func HashPassword(password string) (string, error) {
	if len(password) < 12 || len(password) > 128 {
		return "", errors.New("password must be 12–128 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return "argon2id-v1$" + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(derive(password, salt)), nil
}

func VerifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 || parts[0] != "argon2id-v1" || len(password) > 128 {
		return false
	}
	salt, e := encoding.DecodeString(parts[1])
	key, f := encoding.DecodeString(parts[2])
	if e != nil || f != nil || len(salt) != 16 || len(key) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(derive(password, salt), key) == 1
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, 32)
}

func Allowed(role, permission string) bool {
	switch permission {
	case "nodes.read", "metrics.read":
		return role == "owner" || role == "administrator" || role == "operator" || role == "viewer"
	case "agents.manage", "audit.read":
		return role == "owner" || role == "administrator"
	}
	return false
}
