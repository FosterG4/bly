package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

func makeTestCert(t *testing.T, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "srv"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestCertNeedsRotation(t *testing.T) {
	now := time.Now()
	soon := makeTestCert(t, now.Add(10*24*time.Hour))
	if !certNeedsRotation(soon, now, 30*24*time.Hour) {
		t.Error("cert expiring in 10 days should need rotation")
	}
	later := makeTestCert(t, now.Add(60*24*time.Hour))
	if certNeedsRotation(later, now, 30*24*time.Hour) {
		t.Error("cert expiring in 60 days should not need rotation")
	}
	if certNeedsRotation("not a cert", now, 30*24*time.Hour) {
		t.Error("unparseable cert should not trigger rotation")
	}
}
