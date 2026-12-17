package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/jackc/pgx/v5"
)

// hub_keys stores public certificates (ca_cert, hub_cert) in plain text and
// private key material (signing_seed, ca_key, hub_key) sealed with AES-256-GCM.
//
// The key-encryption key (KEK) comes from GBACKUP_KEK or GBACKUP_KEK_FILE and
// is never written to the database. The hub_keys table has no RLS; encryption
// at rest is what protects the key material if the database or its backups
// leak.
//
// Encrypted values use the versioned envelope
//
//	enc:v1:<base64 nonce>:<base64 auth tag>:<base64 ciphertext>
//
// with a random 12-byte GCM nonce for every write and the row name bound as
// associated authenticated data (so a ciphertext cannot be swapped between
// rows). Legacy plain-text rows are still readable and are re-encrypted in
// place on startup.
//
// Rotating the KEK is intentionally not automatic: rows sealed with the old
// KEK cannot be opened with a new one. To rotate, decrypt hub_keys with the
// old KEK and re-seal with the new one before restarting the hub with the new
// KEK; keep the old KEK available until the rotation is complete.
const (
	kekEnvVar            = "GBACKUP_KEK"
	kekFileEnvVar        = "GBACKUP_KEK_FILE"
	secretEnvelopePrefix = "enc:v1:"
	// anySealedPrefix distinguishes an envelope (possibly malformed or an
	// unsupported version) from a legacy plain-text secret.
	anySealedPrefix = "enc:"
)

// decodeKEK decodes a 32-byte key-encryption key from 64 hex characters or
// standard base64 (padded or unpadded).
func decodeKEK(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("key must not be empty")
	}
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(s)
	}
	if err != nil {
		return nil, fmt.Errorf("key must be 32 bytes encoded as 64 hex chars or base64: %w", err)
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("key must decode to exactly 32 bytes, got %d", len(b))
	}
	return b, nil
}

func kekFilePermOK(mode os.FileMode) bool {
	return mode.Perm()&0o077 == 0
}

// loadKEK reads the key-encryption key from GBACKUP_KEK or GBACKUP_KEK_FILE.
// It returns (nil, nil) when neither variable is set.
func loadKEK() ([]byte, error) {
	direct := strings.TrimSpace(os.Getenv(kekEnvVar))
	file := strings.TrimSpace(os.Getenv(kekFileEnvVar))
	if direct != "" && file != "" {
		return nil, fmt.Errorf("set only one of %s or %s", kekEnvVar, kekFileEnvVar)
	}
	if direct != "" {
		kek, err := decodeKEK(direct)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", kekEnvVar, err)
		}
		return kek, nil
	}
	if file == "" {
		return nil, nil
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kekFileEnvVar, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s %s is not a regular file", kekFileEnvVar, file)
	}
	// Windows does not have Unix permission bits; only enforce 0600-ish modes
	// where the operating system understands them.
	if runtime.GOOS != "windows" && !kekFilePermOK(info.Mode()) {
		return nil, fmt.Errorf("%s %s has permissions %04o, want 0600", kekFileEnvVar, file, info.Mode().Perm())
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kekFileEnvVar, err)
	}
	kek, err := decodeKEK(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", kekFileEnvVar, file, err)
	}
	return kek, nil
}

func secretAAD(name string) []byte {
	return []byte("hub_keys:" + name)
}

// sealSecret encrypts plaintext with AES-256-GCM under kek and returns the
// versioned envelope string stored in hub_keys.value.
func sealSecret(kek []byte, name string, plaintext []byte) (string, error) {
	if len(kek) != 32 {
		return "", errors.New("key-encryption key must be exactly 32 bytes (AES-256)")
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return "", fmt.Errorf("encrypt hub key material %q: %w", name, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("encrypt hub key material %q: %w", name, err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("encrypt hub key material %q: random nonce: %w", name, err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, secretAAD(name))
	tagStart := len(sealed) - gcm.Overhead()
	return secretEnvelopePrefix +
		base64.StdEncoding.EncodeToString(nonce) + ":" +
		base64.StdEncoding.EncodeToString(sealed[tagStart:]) + ":" +
		base64.StdEncoding.EncodeToString(sealed[:tagStart]), nil
}

// openSecret decrypts a value read from hub_keys. A value without the "enc:"
// prefix is a legacy plain-text secret and is returned unchanged with legacy
// set to true.
func openSecret(kek []byte, name, stored string) (plaintext []byte, legacy bool, err error) {
	if !strings.HasPrefix(stored, anySealedPrefix) {
		return []byte(stored), true, nil
	}
	if !strings.HasPrefix(stored, secretEnvelopePrefix) {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: unsupported envelope (want %s...)", name, secretEnvelopePrefix)
	}
	if len(kek) == 0 {
		return nil, false, fmt.Errorf("cannot decrypt hub key material %q: %s is not configured", name, kekEnvVar)
	}
	if len(kek) != 32 {
		return nil, false, fmt.Errorf("cannot decrypt hub key material %q: %s must be 32 bytes", name, kekEnvVar)
	}
	parts := strings.Split(stored, ":")
	if len(parts) != 5 {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: expected enc:v1:<iv>:<tag>:<ciphertext>", name)
	}
	iv, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: invalid nonce encoding: %w", name, err)
	}
	tag, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: invalid tag encoding: %w", name, err)
	}
	ct, err := base64.StdEncoding.DecodeString(parts[4])
	if err != nil {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: invalid ciphertext encoding: %w", name, err)
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, false, fmt.Errorf("cannot decrypt hub key material %q: %w", name, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, false, fmt.Errorf("cannot decrypt hub key material %q: %w", name, err)
	}
	if len(iv) != gcm.NonceSize() {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: nonce must be %d bytes, got %d", name, gcm.NonceSize(), len(iv))
	}
	if len(tag) != gcm.Overhead() {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: tag must be %d bytes, got %d", name, gcm.Overhead(), len(tag))
	}
	if len(ct) == 0 {
		return nil, false, fmt.Errorf("malformed sealed hub key material %q: empty ciphertext", name)
	}
	combined := make([]byte, 0, len(ct)+len(tag))
	combined = append(combined, ct...)
	combined = append(combined, tag...)
	plain, err := gcm.Open(nil, iv, combined, secretAAD(name))
	if err != nil {
		return nil, false, fmt.Errorf("cannot decrypt hub key material %q (wrong %s?): %w", name, kekEnvVar, err)
	}
	return plain, false, nil
}

// encryptLegacySecret returns the sealed form of a legacy plain-text value.
// changed is false when stored is already a v1 envelope (left untouched).
func encryptLegacySecret(kek []byte, name, stored string) (sealed string, changed bool, err error) {
	if strings.HasPrefix(stored, anySealedPrefix) {
		if !strings.HasPrefix(stored, secretEnvelopePrefix) {
			return "", false, fmt.Errorf("malformed sealed hub key material %q: unsupported envelope version", name)
		}
		return stored, false, nil
	}
	sealed, err = sealSecret(kek, name, []byte(stored))
	if err != nil {
		return "", false, err
	}
	return sealed, true, nil
}

func missingKEKError(signingOverride, tlsOverride bool) error {
	const hint = "set GBACKUP_KEK to a 32-byte key (64 hex chars or base64) or GBACKUP_KEK_FILE to the path of a 0600 file containing it"
	switch {
	case tlsOverride && !signingOverride:
		return fmt.Errorf("refusing to start: GBACKUP_TLS_DIR supplies the CA and hub TLS keys, but the ed25519 signing seed still lives in hub_keys; %s", hint)
	case signingOverride && !tlsOverride:
		return fmt.Errorf("refusing to start: GBACKUP_SIGNING_KEY supplies the ed25519 seed, but ca_key and hub_key still live in hub_keys; %s", hint)
	default:
		return fmt.Errorf("refusing to start: hub key material (signing_seed, ca_key, hub_key) in hub_keys must be encrypted at rest; %s (or provide both GBACKUP_SIGNING_KEY and GBACKUP_TLS_DIR to keep all keys out of the database)", hint)
	}
}

// ---------- Store secret helpers ----------

func (s *Store) sealSecretValue(name string, plaintext []byte) (string, error) {
	if len(s.kek) == 0 {
		return "", fmt.Errorf("cannot encrypt hub key material %q: %s is not configured", name, kekEnvVar)
	}
	return sealSecret(s.kek, name, plaintext)
}

// getSecret loads and decrypts hub_keys[name]. Legacy plain-text rows are
// accepted and, when a KEK is configured, re-written in sealed form in place.
func (s *Store) getSecret(ctx context.Context, name string) ([]byte, bool, error) {
	var raw string
	err := s.pool.QueryRow(ctx, `SELECT value FROM hub_keys WHERE name=$1`, name).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !strings.HasPrefix(raw, anySealedPrefix) {
		if len(s.kek) > 0 {
			sealed, changed, err := encryptLegacySecret(s.kek, name, raw)
			if err != nil {
				return nil, false, err
			}
			if changed {
				if _, err := s.pool.Exec(ctx, `UPDATE hub_keys SET value=$2 WHERE name=$1 AND value=$3`, name, sealed, raw); err != nil {
					return nil, false, fmt.Errorf("encrypt legacy hub_keys row %q: %w", name, err)
				}
				log.Printf("[hub] encrypted legacy plain-text hub_keys row %q", name)
			}
		}
		return []byte(raw), true, nil
	}
	plain, _, err := openSecret(s.kek, name, raw)
	if err != nil {
		return nil, false, err
	}
	return plain, true, nil
}

func (s *Store) getOrCreateSecret(ctx context.Context, name string, gen func() ([]byte, error)) ([]byte, error) {
	val, found, err := s.getSecret(ctx, name)
	if err != nil {
		return nil, err
	}
	if found {
		return val, nil
	}
	plain, err := gen()
	if err != nil {
		return nil, err
	}
	sealed, err := s.sealSecretValue(name, plain)
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO hub_keys(name, value) VALUES ($1, $2) ON CONFLICT (name) DO NOTHING`, name, sealed); err != nil {
		return nil, err
	}
	val, found, err = s.getSecret(ctx, name)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("hub_keys row %q disappeared while creating it", name)
	}
	return val, nil
}

// getOrCreateCertAndKey loads a certificate (plain text) and its private key
// (sealed) from hub_keys, generating and storing both together on first run.
func (s *Store) getOrCreateCertAndKey(ctx context.Context, certName, keyName string, gen func() ([]byte, []byte, error)) ([]byte, []byte, error) {
	var certVal string
	err := s.pool.QueryRow(ctx, `SELECT value FROM hub_keys WHERE name=$1`, certName).Scan(&certVal)
	if errors.Is(err, pgx.ErrNoRows) {
		newCert, newKey, genErr := gen()
		if genErr != nil {
			return nil, nil, genErr
		}
		sealedKey, sealErr := s.sealSecretValue(keyName, newKey)
		if sealErr != nil {
			return nil, nil, sealErr
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO hub_keys(name, value) VALUES ($1, $2) ON CONFLICT (name) DO NOTHING`, keyName, sealedKey); err != nil {
			return nil, nil, err
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO hub_keys(name, value) VALUES ($1, $2) ON CONFLICT (name) DO NOTHING`, certName, string(newCert)); err != nil {
			return nil, nil, err
		}
		if err := s.pool.QueryRow(ctx, `SELECT value FROM hub_keys WHERE name=$1`, certName).Scan(&certVal); err != nil {
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	}
	keyVal, found, err := s.getSecret(ctx, keyName)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, fmt.Errorf("hub_keys row %q is missing while %q exists", keyName, certName)
	}
	return []byte(certVal), keyVal, nil
}

// saveHubCert stores a re-issued hub certificate and its sealed private key
// atomically.
func (s *Store) saveHubCert(ctx context.Context, certPEM, keyPEM []byte) error {
	sealedKey, err := s.sealSecretValue("hub_key", keyPEM)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO hub_keys(name, value) VALUES ('hub_cert', $1)
		ON CONFLICT (name) DO UPDATE SET value=EXCLUDED.value`, string(certPEM)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO hub_keys(name, value) VALUES ('hub_key', $1)
		ON CONFLICT (name) DO UPDATE SET value=EXCLUDED.value`, sealedKey); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// upgradePlaintextSecrets re-encrypts any legacy plain-text secret rows in
// hub_keys when the hub starts with a KEK. This also covers rows the current
// process does not read because GBACKUP_SIGNING_KEY or GBACKUP_TLS_DIR
// supplies those keys from elsewhere.
func (s *Store) upgradePlaintextSecrets(ctx context.Context) error {
	if len(s.kek) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `SELECT name, value FROM hub_keys WHERE name IN ('signing_seed', 'ca_key', 'hub_key')`)
	if err != nil {
		return err
	}
	type legacyRow struct{ name, value string }
	var legacy []legacyRow
	for rows.Next() {
		var r legacyRow
		if err := rows.Scan(&r.name, &r.value); err != nil {
			rows.Close()
			return err
		}
		if strings.HasPrefix(r.value, anySealedPrefix) {
			// Validate the KEK against every sealed row before touching any
			// legacy plain-text row, so a wrong KEK cannot seal plaintext
			// under the wrong key.
			if _, _, err := openSecret(s.kek, r.name, r.value); err != nil {
				rows.Close()
				return err
			}
		} else {
			legacy = append(legacy, r)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, r := range legacy {
		sealed, err := sealSecret(s.kek, r.name, []byte(r.value))
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, `UPDATE hub_keys SET value=$2 WHERE name=$1 AND value=$3`, r.name, sealed, r.value); err != nil {
			return fmt.Errorf("encrypt legacy hub_keys row %q: %w", r.name, err)
		}
		log.Printf("[hub] encrypted legacy plain-text hub_keys row %q", r.name)
	}
	return nil
}
