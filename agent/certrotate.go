package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"time"
)

// certNeedsRotation reports whether the agent certificate expires within
// window (or cannot be parsed). Rotation uses the current mTLS certificate to
// request a fresh one from the hub; no reinstall or bundle is needed.
func certNeedsRotation(certPEM string, now time.Time, window time.Duration) bool {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	return now.Add(window).After(cert.NotAfter)
}

type rotateCertResponse struct {
	AgentCertPEM string `json:"agent_cert_pem"`
	AgentKeyPEM  string `json:"agent_key_pem"`
}

// RotateCert asks the hub for a fresh client certificate. The hub replaces the
// stored serial immediately so the old certificate stops working.
func (c *HubClient) RotateCert(ctx context.Context) (rotateCertResponse, error) {
	var out rotateCertResponse
	err := c.do(ctx, "POST", "/agent/v1/cert/rotate", map[string]any{}, &out)
	return out, err
}

// rotateAgentCertIfNeeded rotates and persists the certificate when it is
// inside the renewal window and returns a client using the new certificate.
// Failures are non-fatal: the existing certificate keeps working until expiry.
func rotateAgentCertIfNeeded(ctx context.Context, cfgFile string, cfg *Config, client *HubClient) *HubClient {
	if cfg.AgentCertPEM == "" || !certNeedsRotation(cfg.AgentCertPEM, time.Now(), 30*24*time.Hour) {
		return client
	}
	out, err := client.RotateCert(ctx)
	if err != nil || out.AgentCertPEM == "" || out.AgentKeyPEM == "" {
		return client
	}
	cfg.AgentCertPEM = out.AgentCertPEM
	cfg.AgentKeyPEM = out.AgentKeyPEM
	if err := saveConfig(cfgFile, cfg); err != nil {
		return client
	}
	nc, err := newHubClient(cfg)
	if err != nil {
		return client
	}
	return nc
}
