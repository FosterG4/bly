package main

import (
	"testing"
	"time"
)

func TestTOTPGenerateVerify(t *testing.T) {
	secret, err := generateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0).UTC()
	code, err := totpCodeAt(secret, now)
	if err != nil || len(code) != 6 {
		t.Fatalf("code=%q err=%v", code, err)
	}
	if !verifyTOTP(secret, code, now) {
		t.Fatal("current code rejected")
	}
	if !verifyTOTP(secret, code, now.Add(30*time.Second)) {
		t.Fatal("previous step code should be accepted for clock skew")
	}
	if verifyTOTP(secret, code, now.Add(3*time.Minute)) {
		t.Fatal("old code accepted beyond skew window")
	}
	if verifyTOTP(secret, "abcdef", now) || verifyTOTP(secret, "000000", now.Add(37*time.Second)) {
		t.Fatal("invalid code accepted")
	}
	if verifyTOTP("not-base32!!", code, now) {
		t.Fatal("invalid secret accepted")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := generateRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 8 {
		t.Fatalf("codes = %d, want 8", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if seen[c] {
			t.Fatalf("duplicate recovery code %q", c)
		}
		seen[c] = true
		if hashRecoveryCode(c) != hashRecoveryCode(" "+lower(c)+" ") {
			t.Fatalf("normalization mismatch for %q", c)
		}
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
