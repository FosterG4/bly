package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"testing"
	"time"

	"github.com/gbackup/gbackup/proto"
)

func TestVerifyCommand(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	at := time.Now().Truncate(time.Second)
	args := json.RawMessage(`{"user":"alice"}`)
	msg := proto.CanonicalCommandBytes("cmd-1", "srv-1", proto.CmdBackupNow, args, at)
	cmd := proto.SignedCommand{
		ID: "cmd-1", ServerID: "srv-1", Type: proto.CmdBackupNow, Args: args,
		IssuedAt:  at,
		Signature: base64Encode(ed25519.Sign(priv, msg)),
	}
	if err := verifyCommand(pub, cmd); err != nil {
		t.Fatalf("valid command rejected: %v", err)
	}
	cmd.Args = json.RawMessage(`{"user":"bob"}`)
	if err := verifyCommand(pub, cmd); err == nil {
		t.Fatal("tampered command accepted")
	}
}

func base64Encode(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

func TestGenerateAndParseCerts(t *testing.T) {
	_, caCert, caKey, err := generateCA()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ca cert type=%s key type=%s", pemBlockType(caCert), pemBlockType(caKey))
	certPEM, keyPEM, err := generateAgentCert(caCert, caKey, "srv-42")
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("no PEM block in agent cert")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Subject.CommonName != "srv-42" {
		t.Fatalf("CN = %q, want srv-42", cert.Subject.CommonName)
	}
	if cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		t.Fatal("agent cert missing digital signature usage")
	}
	// Verify chain against CA.
	pool := x509.NewCertPool()
	caBlock, _ := pem.Decode(caCert)
	if caBlock == nil {
		t.Fatal("no PEM block in CA cert")
	}
	caParsed, err := x509.ParseCertificate(caBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pool.AddCert(caParsed)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("agent cert does not verify against CA: %v", err)
	}
	serverPEM, _, err := generateServerCert(caCert, caKey, []string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	sblock, _ := pem.Decode(serverPEM)
	scert, err := x509.ParseCertificate(sblock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scert.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost", KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		t.Fatalf("server cert does not verify: %v", err)
	}
	_ = keyPEM
}

func TestHashTokenDeterministic(t *testing.T) {
	tok, hash := randomToken()
	if tok == "" || hash == "" {
		t.Fatal("empty token/hash")
	}
	if hashToken(tok) != hash {
		t.Fatal("hash mismatch")
	}
	tok2, hash2 := randomToken()
	if tok == tok2 || hash == hash2 {
		t.Fatal("tokens are not random")
	}
}
