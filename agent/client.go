package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// HubClient talks to the hub over mTLS (client certificate) or a token header.
type HubClient struct {
	cfg    *Config
	http   *http.Client
	pubKey ed25519.PublicKey
}

func newHubClient(cfg *Config) (*HubClient, error) {
	pool := x509.NewCertPool()
	if cfg.CACertPEM == "" {
		return nil, errors.New("agent: ca_cert_pem is required to verify the hub")
	}
	if !pool.AppendCertsFromPEM([]byte(cfg.CACertPEM)) {
		return nil, errors.New("agent: invalid hub CA certificate")
	}
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    pool,
		// ServerName is derived from the hub URL; verification is never disabled.
	}
	if cfg.AgentCertPEM != "" && cfg.AgentKeyPEM != "" {
		cert, err := tls.X509KeyPair([]byte(cfg.AgentCertPEM), []byte(cfg.AgentKeyPEM))
		if err != nil {
			return nil, fmt.Errorf("agent: load client certificate: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	var pub ed25519.PublicKey
	if cfg.HubPublicKey != "" {
		raw, err := base64.StdEncoding.DecodeString(cfg.HubPublicKey)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, errors.New("agent: invalid hub_public_key")
		}
		pub = ed25519.PublicKey(raw)
	}
	return &HubClient{
		cfg: cfg,
		http: &http.Client{
			Timeout: 90 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig:       tlsCfg,
				ResponseHeaderTimeout: 60 * time.Second,
				IdleConnTimeout:       60 * time.Second,
				MaxIdleConns:          4,
			},
		},
		pubKey: pub,
	}, nil
}

func (c *HubClient) do(ctx context.Context, method, path string, body any, out any) error {
	url := strings.TrimRight(c.cfg.HubURL, "/") + path
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Agent-Version", agentVersion)
	if c.cfg.Token != "" {
		req.Header.Set("X-Agent-Token", c.cfg.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e proto.ErrorResponse
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = strings.TrimSpace(string(raw))
		}
		return &hubHTTPError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode hub response: %w", err)
		}
	}
	return nil
}

type hubHTTPError struct {
	Status  int
	Message string
}

func (e *hubHTTPError) Error() string {
	return fmt.Sprintf("hub HTTP %d: %s", e.Status, e.Message)
}

func (e *hubHTTPError) Retryable() bool {
	return e.Status >= 500 || e.Status == 429
}

func (c *HubClient) Sync(ctx context.Context, req proto.SyncRequest) (*proto.SyncResponse, error) {
	var resp proto.SyncResponse
	if err := c.do(ctx, http.MethodPost, "/agent/v1/sync", req, &resp); err != nil {
		return nil, err
	}
	if resp.ProtocolVersion != proto.ProtocolVersion {
		return nil, fmt.Errorf("agent: hub protocol %q unsupported (agent speaks %s)", resp.ProtocolVersion, proto.ProtocolVersion)
	}
	return &resp, nil
}

// SendMetrics posts a batch of monitoring samples (and specs when collected)
// to POST /agent/v1/metrics.
func (c *HubClient) SendMetrics(ctx context.Context, req proto.MetricsBatch) (proto.MetricsAck, error) {
	var ack proto.MetricsAck
	err := c.do(ctx, http.MethodPost, "/agent/v1/metrics", req, &ack)
	return ack, err
}

func (c *HubClient) ReportResult(ctx context.Context, commandID string, res proto.CommandResultRequest) error {
	return c.do(ctx, http.MethodPost, "/agent/v1/commands/"+commandID+"/result", res, nil)
}

// EnrollResponse is returned by POST /agent/v1/enroll.
type EnrollResponse struct {
	ServerID        string `json:"server_id"`
	ServerName      string `json:"server_name"`
	AgentCertPEM    string `json:"agent_cert_pem"`
	AgentKeyPEM     string `json:"agent_key_pem"`
	HubPublicKey    string `json:"hub_public_key"`
	ProtocolVersion string `json:"protocol_version"`
}

// Enroll exchanges the one-time install token for a client certificate. The
// client is created from a token-only config (TLS verified by ca_cert_pem, no
// client certificate yet).
func (c *HubClient) Enroll(ctx context.Context) (EnrollResponse, error) {
	var out EnrollResponse
	if err := c.do(ctx, http.MethodPost, "/agent/v1/enroll", map[string]any{}, &out); err != nil {
		return out, err
	}
	if out.ServerID == "" || out.AgentCertPEM == "" || out.AgentKeyPEM == "" {
		return out, errors.New("agent: hub returned an incomplete enrollment response")
	}
	if out.ProtocolVersion != "" && out.ProtocolVersion != proto.ProtocolVersion {
		return out, fmt.Errorf("agent: hub protocol %q unsupported (agent speaks %s)", out.ProtocolVersion, proto.ProtocolVersion)
	}
	return out, nil
}

// VerifyCommands checks protocol version, whitelist, server binding, signature
// (ed25519 over the canonical bytes) and signature age.
func (c *HubClient) VerifyCommands(commands []proto.SignedCommand) ([]proto.SignedCommand, []proto.SignedCommand, error) {
	var ok, bad []proto.SignedCommand
	if c.pubKey == nil {
		return nil, commands, errors.New("agent: hub_public_key not configured; refusing to run commands")
	}
	now := time.Now()
	for _, cmd := range commands {
		reason := ""
		switch {
		case !proto.IsAllowedCommandType(cmd.Type):
			reason = "command type not in whitelist"
		case cmd.ServerID != c.cfg.ServerID:
			reason = "command server_id does not match this agent"
		case cmd.IssuedAt.IsZero() || now.Sub(cmd.IssuedAt) > 15*time.Minute:
			reason = "command is too old or has no issued_at"
		case now.Sub(cmd.IssuedAt) < -5*time.Minute:
			reason = "command issued_at is in the future"
		default:
			msg := proto.CanonicalCommandBytes(cmd.ID, cmd.ServerID, cmd.Type, cmd.Args, cmd.IssuedAt)
			sig, err := base64.StdEncoding.DecodeString(cmd.Signature)
			if err != nil || len(sig) != ed25519.SignatureSize {
				reason = "malformed signature"
			} else if !ed25519.Verify(c.pubKey, msg, sig) {
				reason = "signature verification failed"
			}
		}
		if reason == "" {
			ok = append(ok, cmd)
		} else {
			bad = append(bad, cmd)
		}
	}
	return ok, bad, nil
}

// UploadDownload streams a downloaded backup archive to the hub for the given
// download_backup command. Uses the same mTLS client transport as other calls
// but no overall timeout, since archives can be large.
func (c *HubClient) UploadDownload(ctx context.Context, commandID, filename, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	url := strings.TrimRight(c.cfg.HubURL, "/") + "/agent/v1/downloads/" + commandID
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, f)
	if err != nil {
		return err
	}
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("X-Filename", filename)
	req.Header.Set("X-Agent-Version", agentVersion)
	if c.cfg.Token != "" {
		req.Header.Set("X-Agent-Token", c.cfg.Token)
	}
	hc := &http.Client{Transport: c.http.Transport}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("hub upload returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
