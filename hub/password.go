package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters (OWASP baseline: 64 MiB, 1 iteration, 4 lanes).
const (
	argonTime    = 1
	argonMemory  = 64 * 1024
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

// hashPassword returns a PHC-formatted argon2id hash.
func hashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password must not be empty")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// verifyPassword performs a constant-time comparison against the encoded hash.
func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &timeCost, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	if mem == 0 || timeCost == 0 || threads == 0 || len(salt) == 0 || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, mem, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyPasswordHash is a valid argon2id hash with the same parameters as
// hashPassword, verified against when the username does not exist so unknown
// users cost the same as a wrong password (no timing oracle for usernames).
var dummyPasswordHash = func() string {
	h, err := hashPassword("gbackup-dummy-password-timing-equalizer")
	if err != nil {
		panic(err)
	}
	return h
}()

// verifyPasswordOrDummy verifies password against encoded when the user exists
// (ok=true) and against the fixed dummy hash otherwise, always doing the full
// argon2id work.
func verifyPasswordOrDummy(password, encoded string, exists bool) bool {
	if !exists || encoded == "" {
		_ = verifyPassword(password, dummyPasswordHash)
		return false
	}
	return verifyPassword(password, encoded)
}
