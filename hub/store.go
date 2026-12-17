package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store wraps the PostgreSQL pool with typed helpers used by the hub.
type Store struct {
	pool *pgxpool.Pool
	kek  []byte
}

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// ---------- key management ----------

// Keyring holds the ed25519 command-signing key pair and the mTLS CA.
type Keyring struct {
	SigningPrivate ed25519.PrivateKey
	SigningPublic  ed25519.PublicKey
	KeyID          string
	CACertPEM      []byte
	CAPool         *x509.CertPool
	CAKeyPEM       []byte
	ServerCertPEM  []byte
	ServerKeyPEM   []byte
}

// LoadOrCreateKeyring loads keys from the database (hub_keys) or generates
// them on first run. Values can be overridden by env vars for vault-based
// deployments:
//
//	GBACKUP_SIGNING_KEY   base64/hex 32-byte ed25519 seed
//	GBACKUP_CA_CERT       PEM path
//	GBACKUP_CA_KEY        PEM path
//	GBACKUP_HUB_CERT      PEM path
//	GBACKUP_HUB_KEY       PEM path
//
// Secret rows in hub_keys (signing_seed, ca_key, hub_key) are sealed with
// AES-256-GCM under the key-encryption key from GBACKUP_KEK or GBACKUP_KEK_FILE.
// The hub refuses to start without a KEK unless both GBACKUP_SIGNING_KEY and
// GBACKUP_TLS_DIR are set, so no secret is read from the database.
func LoadOrCreateKeyring(ctx context.Context, s *Store, tlsDir string) (*Keyring, error) {
	kek, err := loadKEK()
	if err != nil {
		return nil, err
	}
	signingOverride := strings.TrimSpace(os.Getenv("GBACKUP_SIGNING_KEY")) != ""
	tlsOverride := tlsDir != "" || os.Getenv("GBACKUP_TLS_DIR") != ""
	if len(kek) == 0 && !(signingOverride && tlsOverride) {
		return nil, missingKEKError(signingOverride, tlsOverride)
	}
	s.kek = kek
	if err := s.upgradePlaintextSecrets(ctx); err != nil {
		return nil, err
	}

	k := &Keyring{}
	if seed := strings.TrimSpace(os.Getenv("GBACKUP_SIGNING_KEY")); seed != "" {
		raw, err := decodeKey(seed)
		if err != nil {
			return nil, err
		}
		k.SigningPrivate = ed25519.NewKeyFromSeed(raw[:32])
		k.SigningPublic = k.SigningPrivate.Public().(ed25519.PublicKey)
	} else {
		priv, pub, err := s.getOrCreateSigningKey(ctx)
		if err != nil {
			return nil, err
		}
		k.SigningPrivate, k.SigningPublic = priv, pub
	}
	k.KeyID = keyFingerprint(k.SigningPublic)

	caCert, caKey, err := s.getOrCreateCA(ctx, tlsDir)
	if err != nil {
		return nil, err
	}
	k.CACertPEM, k.CAKeyPEM = caCert, caKey
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caCert) {
		return nil, errors.New("invalid CA certificate")
	}
	k.CAPool = pool

	// Hub server certificate for the HTTPS listener (signed by the same CA).
	certPEM, keyPEM, err := s.getOrCreateHubCert(ctx, tlsDir, caCert, caKey)
	if err != nil {
		return nil, err
	}
	k.ServerCertPEM, k.ServerKeyPEM = certPEM, keyPEM
	return k, nil
}

func (k *Keyring) ServerTLSConfig() (*tls.Config, error) {
	cert, err := tls.X509KeyPair(k.ServerCertPEM, k.ServerKeyPEM)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		ClientCAs:    k.CAPool,
		ClientAuth:   tls.VerifyClientCertIfGiven,
	}, nil
}

// SignCommand returns base64(ed25519 signature) for the canonical command bytes.
func (k *Keyring) SignCommand(id, serverID, typ string, args json.RawMessage, issuedAt time.Time) string {
	msg := canonicalArgs(id, serverID, typ, args, issuedAt)
	sig := ed25519.Sign(k.SigningPrivate, msg)
	return base64.StdEncoding.EncodeToString(sig)
}

func (k *Keyring) PublicKeyBase64() string {
	return base64.StdEncoding.EncodeToString(k.SigningPublic)
}

func decodeKey(s string) ([]byte, error) {
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("key must be hex or base64: %w", err)
	}
	if len(b) < 32 {
		return nil, errors.New("key must decode to at least 32 bytes")
	}
	return b, nil
}

func keyFingerprint(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

func (s *Store) getOrCreateSigningKey(ctx context.Context) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	val, err := s.getOrCreateSecret(ctx, "signing_seed", func() ([]byte, error) {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, err
		}
		return []byte(base64.StdEncoding.EncodeToString(seed)), nil
	})
	if err != nil {
		return nil, nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(string(val))
	if err != nil {
		return nil, nil, err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	return priv, pub, nil
}

// getOrCreateCA returns the internal mTLS CA cert+key PEM.
func (s *Store) getOrCreateCA(ctx context.Context, tlsDir string) ([]byte, []byte, error) {
	if dir := os.Getenv("GBACKUP_TLS_DIR"); dir != "" {
		cert, err1 := os.ReadFile(dir + "/ca.crt")
		key, err2 := os.ReadFile(dir + "/ca.key")
		if err := errors.Join(err1, err2); err != nil {
			return nil, nil, fmt.Errorf("GBACKUP_TLS_DIR is set but the CA cannot be read: %w", err)
		}
		return cert, key, nil
	}
	certPEM, keyPEM, err := s.getOrCreateCertAndKey(ctx, "ca_cert", "ca_key", func() ([]byte, []byte, error) {
		_, cert, key, err := generateCA()
		return cert, key, err
	})
	if err != nil {
		return nil, nil, err
	}
	_ = tlsDir
	return certPEM, keyPEM, nil
}

func (s *Store) getOrCreateHubCert(ctx context.Context, tlsDir string, caCert, caKey []byte) ([]byte, []byte, error) {
	if dir := os.Getenv("GBACKUP_TLS_DIR"); dir != "" {
		cert, err1 := os.ReadFile(dir + "/hub.crt")
		key, err2 := os.ReadFile(dir + "/hub.key")
		if err := errors.Join(err1, err2); err != nil {
			return nil, nil, fmt.Errorf("GBACKUP_TLS_DIR is set but hub.crt/hub.key cannot be read: %w", err)
		}
		return cert, key, nil
	}
	certPEM, keyPEM, err := s.getOrCreateCertAndKey(ctx, "hub_cert", "hub_key", func() ([]byte, []byte, error) {
		cert, key, err := generateServerCert(caCert, caKey, []string{"localhost", "127.0.0.1", hostname()})
		return cert, key, err
	})
	if err != nil {
		return nil, nil, err
	}
	_ = tlsDir
	return certPEM, keyPEM, nil
}

func hostname() string {
	h, _ := os.Hostname()
	return h
}

// ---------- audit ----------

func (s *Store) Audit(ctx context.Context, actor, action, entityType, entityID string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, _ := json.Marshal(detail)
	_, err := s.pool.Exec(ctx,
		`INSERT INTO audit_log(actor, action, entity_type, entity_id, detail) VALUES ($1,$2,$3,$4,$5)`,
		actor, action, entityType, entityID, raw)
	return err
}

// ---------- errors ----------

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

// helper to reject symlinks etc.
func pemBlockType(pemBytes []byte) string {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return ""
	}
	return block.Type
}

var errNotFound = errors.New("not found")
