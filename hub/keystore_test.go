package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testKEK(t *testing.T) []byte {
	t.Helper()
	kek := make([]byte, 32)
	for i := range kek {
		kek[i] = byte(i + 1)
	}
	return kek
}

func TestSealOpenRoundTrip(t *testing.T) {
	kek := testKEK(t)
	secret := []byte("-----BEGIN EC PRIVATE KEY-----\nsecret-material\n-----END EC PRIVATE KEY-----\n")
	sealed, err := sealSecret(kek, "ca_key", secret)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, "enc:v1:") {
		t.Fatalf("envelope prefix missing: %q", sealed)
	}
	if strings.Contains(sealed, "secret-material") {
		t.Fatal("sealed value contains plaintext")
	}
	if got := len(strings.Split(sealed, ":")); got != 5 {
		t.Fatalf("envelope has %d fields, want 5: %q", got, sealed)
	}
	plain, legacy, err := openSecret(kek, "ca_key", sealed)
	if err != nil {
		t.Fatal(err)
	}
	if legacy {
		t.Fatal("sealed value reported as legacy")
	}
	if !bytes.Equal(plain, secret) {
		t.Fatalf("round trip mismatch: got %q", plain)
	}
	// Each sealing uses a fresh random nonce.
	sealed2, err := sealSecret(kek, "ca_key", secret)
	if err != nil {
		t.Fatal(err)
	}
	if sealed == sealed2 {
		t.Fatal("two seals produced identical ciphertext")
	}
}

func TestOpenWithWrongKeyFails(t *testing.T) {
	kek := testKEK(t)
	wrong := make([]byte, 32)
	for i := range wrong {
		wrong[i] = byte(100 + i)
	}
	sealed, err := sealSecret(kek, "signing_seed", []byte("seed"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := openSecret(wrong, "signing_seed", sealed); err == nil {
		t.Fatal("wrong KEK opened sealed secret")
	} else if !strings.Contains(err.Error(), "wrong GBACKUP_KEK") {
		t.Fatalf("wrong-KEK error not clear: %v", err)
	}
	// Tampering with the ciphertext or tag must fail authentication.
	parts := strings.Split(sealed, ":")
	ct, _ := base64.StdEncoding.DecodeString(parts[4])
	ct[0] ^= 0xff
	parts[4] = base64.StdEncoding.EncodeToString(ct)
	if _, _, err := openSecret(kek, "signing_seed", strings.Join(parts, ":")); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
}

func TestSecretBoundToRowName(t *testing.T) {
	kek := testKEK(t)
	sealed, err := sealSecret(kek, "ca_key", []byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := openSecret(kek, "hub_key", sealed); err == nil {
		t.Fatal("secret sealed for ca_key opened as hub_key")
	}
}

func TestLegacyPlaintextAcceptedAndUpgradable(t *testing.T) {
	kek := testKEK(t)
	legacy := "legacy-plain-text-seed"
	plain, isLegacy, err := openSecret(kek, "signing_seed", legacy)
	if err != nil {
		t.Fatal(err)
	}
	if !isLegacy || string(plain) != legacy {
		t.Fatalf("legacy value: legacy=%v plain=%q", isLegacy, plain)
	}
	// Without a KEK legacy plaintext is still readable (openSecret returns it
	// before checking the key).
	if plain, _, err := openSecret(nil, "signing_seed", legacy); err != nil || string(plain) != legacy {
		t.Fatalf("legacy without KEK: %q, %v", plain, err)
	}

	sealed, changed, err := encryptLegacySecret(kek, "signing_seed", legacy)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || !strings.HasPrefix(sealed, "enc:v1:") {
		t.Fatalf("legacy value not upgraded: changed=%v sealed=%q", changed, sealed)
	}
	got, isLegacy, err := openSecret(kek, "signing_seed", sealed)
	if err != nil || isLegacy || string(got) != legacy {
		t.Fatalf("upgraded value does not reopen: %q legacy=%v err=%v", got, isLegacy, err)
	}
	// An already-sealed value is left untouched.
	same, changed, err := encryptLegacySecret(kek, "signing_seed", sealed)
	if err != nil || changed || same != sealed {
		t.Fatalf("sealed value re-encrypted: changed=%v err=%v", changed, err)
	}
}

func TestMalformedEnvelopeRejected(t *testing.T) {
	kek := testKEK(t)
	valid, err := sealSecret(kek, "ca_key", []byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, ":")
	bad := map[string]string{
		"unsupported version": "enc:v2:" + strings.Join(parts[2:], ":"),
		"too few fields":      "enc:v1:" + parts[2] + ":" + parts[3],
		"too many fields":     valid + ":extra",
		"bad nonce base64":    "enc:v1:%%%:" + parts[3] + ":" + parts[4],
		"bad tag base64":      "enc:v1:" + parts[2] + ":%%%:" + parts[4],
		"bad cipher base64":   "enc:v1:" + parts[2] + ":" + parts[3] + ":%%%",
		"short nonce":         "enc:v1:" + base64.StdEncoding.EncodeToString([]byte("short")) + ":" + parts[3] + ":" + parts[4],
		"short tag":           "enc:v1:" + parts[2] + ":" + base64.StdEncoding.EncodeToString([]byte("tag")) + ":" + parts[4],
		"empty ciphertext":    "enc:v1:" + parts[2] + ":" + parts[3] + ":",
		"empty":               "enc:v1:",
	}
	for name, env := range bad {
		if _, _, err := openSecret(kek, "ca_key", env); err == nil {
			t.Errorf("%s: malformed envelope accepted", name)
		}
	}
	// A well-formed envelope cannot be opened without a KEK.
	if _, _, err := openSecret(nil, "ca_key", valid); err == nil {
		t.Fatal("sealed value opened without KEK")
	}
}

func TestDecodeKEKHexAndBase64(t *testing.T) {
	raw := testKEK(t)
	hexKey := hex.EncodeToString(raw)
	got, err := decodeKEK(hexKey)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("hex KEK: %x, %v", got, err)
	}
	got, err = decodeKEK("  " + strings.ToUpper(hexKey) + "\n")
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("uppercase hex KEK: %x, %v", got, err)
	}

	// Standard padded base64, raw unpadded base64, and 32-byte key input.
	b64 := base64.StdEncoding.EncodeToString(raw)
	got, err = decodeKEK(b64)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("base64 KEK: %x, %v", got, err)
	}
	got, err = decodeKEK(base64.RawStdEncoding.EncodeToString(raw))
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("unpadded base64 KEK: %x, %v", got, err)
	}

	short := base64.StdEncoding.EncodeToString([]byte("too-short"))
	if _, err := decodeKEK(short); err == nil {
		t.Fatal("16-byte KEK accepted")
	}
	// 48 bytes of 0xff encode to 64 chars that are not valid hex (so the value
	// is decoded as base64 and rejected for the wrong length).
	long := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xff}, 48))
	if _, err := decodeKEK(long); err == nil {
		t.Fatal("48-byte KEK accepted")
	}
	if _, err := decodeKEK(""); err == nil {
		t.Fatal("empty KEK accepted")
	}
	if _, err := decodeKEK("not hex nor base64!!!"); err == nil {
		t.Fatal("garbage KEK accepted")
	}
}

func TestLoadKEKFromEnvAndFile(t *testing.T) {
	raw := testKEK(t)
	// Ensure ambient env cannot leak in.
	t.Setenv(kekEnvVar, "")
	t.Setenv(kekFileEnvVar, "")
	if kek, err := loadKEK(); err != nil || kek != nil {
		t.Fatalf("unset KEK: %x, %v", kek, err)
	}

	t.Setenv(kekEnvVar, hex.EncodeToString(raw))
	if kek, err := loadKEK(); err != nil || !bytes.Equal(kek, raw) {
		t.Fatalf("GBACKUP_KEK hex: %x, %v", kek, err)
	}

	t.Setenv(kekEnvVar, "")
	path := filepath.Join(t.TempDir(), "kek")
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(raw)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(kekFileEnvVar, path)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if kek, err := loadKEK(); err != nil || !bytes.Equal(kek, raw) {
		t.Fatalf("GBACKUP_KEK_FILE: %x, %v", kek, err)
	}

	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadKEK(); err == nil {
			t.Fatal("world-readable KEK file accepted")
		}
	}

	// Missing file is an error, not silently "no KEK".
	t.Setenv(kekFileEnvVar, filepath.Join(t.TempDir(), "missing"))
	if _, err := loadKEK(); err == nil {
		t.Fatal("missing GBACKUP_KEK_FILE accepted")
	}

	// Setting both is ambiguous and rejected.
	t.Setenv(kekEnvVar, hex.EncodeToString(raw))
	if _, err := loadKEK(); err == nil {
		t.Fatal("both GBACKUP_KEK and GBACKUP_KEK_FILE accepted")
	}
}

func TestMissingKEKErrorMentionsHowToSet(t *testing.T) {
	for name, tc := range map[string]struct {
		signingOverride, tlsOverride bool
		want                         string
	}{
		"neither":      {false, false, "GBACKUP_SIGNING_KEY and GBACKUP_TLS_DIR"},
		"signing only": {true, false, "GBACKUP_SIGNING_KEY supplies the ed25519 seed"},
		"tls only":     {false, true, "GBACKUP_TLS_DIR supplies the CA"},
	} {
		err := missingKEKError(tc.signingOverride, tc.tlsOverride)
		if err == nil {
			t.Fatalf("%s: missing-KEK error is nil", name)
		}
		msg := err.Error()
		if !strings.Contains(msg, "GBACKUP_KEK") || !strings.Contains(msg, "GBACKUP_KEK_FILE") {
			t.Errorf("%s: error does not explain how to set GBACKUP_KEK: %s", name, msg)
		}
		if !strings.Contains(msg, tc.want) {
			t.Errorf("%s: error %q does not mention %q", name, msg, tc.want)
		}
	}
}

func TestSealRejectsNonAES256Key(t *testing.T) {
	for _, n := range []int{0, 16, 24, 31, 33, 48} {
		if _, err := sealSecret(make([]byte, n), "ca_key", []byte("x")); err == nil {
			t.Errorf("%d-byte key accepted for AES-256-GCM", n)
		}
	}
}
