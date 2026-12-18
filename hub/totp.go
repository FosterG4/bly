package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// RFC 6238 TOTP (SHA-1, 30 s step, 6 digits) with recovery codes. No external
// dependency. Secrets are stored sealed under GBACKUP_KEK.

var totpB32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func generateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return totpB32.EncodeToString(buf), nil
}

func totpCodeAt(secret string, t time.Time) (string, error) {
	s := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := totpB32.DecodeString(s)
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("invalid TOTP secret")
	}
	return totpHotp(key, uint64(t.Unix()/30)), nil
}

func totpHotp(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	val := (uint32(sum[off]&0x7f) << 24) | (uint32(sum[off+1]) << 16) | (uint32(sum[off+2]) << 8) | uint32(sum[off+3])
	return fmt.Sprintf("%06d", val%1_000_000)
}

// verifyTOTP accepts a 6-digit code for the current 30 s step and one step on
// either side (clock skew). Constant-time comparison.
func verifyTOTP(secret, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	for _, delta := range []int{-1, 0, 1} {
		want, err := totpCodeAt(secret, now.Add(time.Duration(delta)*30*time.Second))
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

func totpProvisioningURL(username, secret string) string {
	// Key URI format used by authenticator apps.
	return "otpauth://totp/" + urlEscape("GBackup:"+username) + "?secret=" + secret + "&issuer=GBackup&algorithm=SHA1&digits=6&period=30"
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '@':
			b.WriteString("%40")
		case r == ':':
			b.WriteString("%3A")
		case r == ' ':
			b.WriteString("%20")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// generateRecoveryCodes returns 8 one-time codes in XXXX-XXXX form.
func generateRecoveryCodes() ([]string, error) {
	codes := make([]string, 0, 8)
	seen := map[string]bool{}
	for len(codes) < 8 {
		buf := make([]byte, 5)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		raw := strings.ToUpper(totpB32.EncodeToString(buf)) // 8 chars
		c := raw[:4] + "-" + raw[4:]
		if !seen[c] {
			seen[c] = true
			codes = append(codes, c)
		}
	}
	return codes, nil
}

func normalizeRecoveryCode(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	c = strings.ReplaceAll(c, "-", "")
	c = strings.ReplaceAll(c, " ", "")
	return c
}

func hashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte("gbackup-recovery:" + normalizeRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}
