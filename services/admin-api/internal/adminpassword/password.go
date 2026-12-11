// Package adminpassword encodes and verifies passwords for the local password-and-key profile.
package adminpassword

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const prefix = "$argon2id$v=19$m=19456,t=2,p=1$"

func valid(password string) bool {
	if len(password) > 512 || !utf8.ValidString(password) {
		return false
	}
	n := utf8.RuneCountInString(password)
	return n >= 15 && n <= 128
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
}

func Hash(password string) (string, error) {
	if !valid(password) {
		return "", errors.New("password must contain 15 to 128 Unicode characters")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	enc := base64.RawStdEncoding
	return prefix + enc.EncodeToString(salt) + "$" + enc.EncodeToString(derive(password, salt)), nil
}

func Verify(hash, password string) bool {
	if !valid(password) {
		return false
	}
	suffix, ok := strings.CutPrefix(hash, prefix)
	saltText, hashText, found := strings.Cut(suffix, "$")
	enc := base64.RawStdEncoding.Strict()
	salt, saltErr := enc.DecodeString(saltText)
	expected, hashErr := enc.DecodeString(hashText)
	validHash := ok && found && saltErr == nil && hashErr == nil && len(salt) == 16 && len(expected) == 32
	// Missing accounts incur the same hashing work as an incorrect password.
	if !validHash {
		salt = make([]byte, 16)
		expected = make([]byte, 32)
	}
	return subtle.ConstantTimeCompare(derive(password, salt), expected) == 1 && validHash
}
