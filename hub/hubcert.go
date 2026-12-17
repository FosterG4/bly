package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"time"
)

// hubNames lists every name agents and browsers may use to reach the hub.
func hubNames(publicURL, extra string) ([]string, error) {
	u, err := url.Parse(publicURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, fmt.Errorf("GBACKUP_HUB_PUBLIC_URL must be an https URL, got %q", publicURL)
	}
	names := []string{"localhost", "127.0.0.1", hostname(), u.Hostname()}
	return append(names, commaList(strings.TrimSpace(extra))...), nil
}

func certCovers(certPEM []byte, names []string) error {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return errors.New("not a PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	if time.Until(cert.NotAfter) < 30*24*time.Hour {
		return fmt.Errorf("expires %s", cert.NotAfter.Format("2006-01-02"))
	}
	for _, n := range names {
		if n == "" {
			continue
		}
		if err := cert.VerifyHostname(n); err != nil {
			return err
		}
	}
	return nil
}

// EnsureHubCert re-issues the database-managed hub certificate (same CA, so
// deployed agents keep trusting it) when it lacks a required name or is about to
// expire. Certificates supplied through GBACKUP_TLS_DIR are never replaced.
func (k *Keyring) EnsureHubCert(ctx context.Context, s *Store, names []string) error {
	reason := certCovers(k.ServerCertPEM, names)
	if reason == nil {
		return nil
	}
	if os.Getenv("GBACKUP_TLS_DIR") != "" {
		log.Printf("[hub] WARNING: certificate in GBACKUP_TLS_DIR: %v", reason)
		return nil
	}
	cert, key, err := generateServerCert(k.CACertPEM, k.CAKeyPEM, names)
	if err != nil {
		return err
	}
	if err := s.saveHubCert(ctx, cert, key); err != nil {
		return err
	}
	k.ServerCertPEM, k.ServerKeyPEM = cert, key
	log.Printf("[hub] re-issued hub certificate (%v)", reason)
	return nil
}
