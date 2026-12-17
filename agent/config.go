package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

// Config is the agent's runtime configuration, loaded from the hub-issued
// bundle file (agent-<id>.json) plus optional environment overrides.
type Config struct {
	ServerID        string `json:"server_id"`
	ServerName      string `json:"server_name"`
	HubURL          string `json:"hub_url"`
	Token           string `json:"token"`
	CACertPEM       string `json:"ca_cert_pem"`
	AgentCertPEM    string `json:"agent_cert_pem"`
	AgentKeyPEM     string `json:"agent_key_pem"`
	HubPublicKey    string `json:"hub_public_key"`
	ProtocolVersion string `json:"protocol_version"`
	PollSeconds     int    `json:"-"`

	// Local adapter configuration (not part of the hub bundle; set on the
	// server via environment).
	FakeMode       bool
	BackuplyBin    string
	ResticBin      string
	LogDir         string
	BackupDataPath string
	APIURL         string
	APIUser        string
	APIKey         string
	APICAFile      string
	ResticRepo     string
	ResticPassword string
	SQLitePath     string
}

func loadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	cfg.applyEnv()
	if cfg.PollSeconds <= 0 {
		cfg.PollSeconds = 60
	}
	if cfg.PollSeconds < 10 {
		cfg.PollSeconds = 10
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if c.ServerID == "" {
		return errors.New("config: server_id is required")
	}
	if c.HubURL == "" {
		return errors.New("config: hub_url is required")
	}
	if !strings.HasPrefix(c.HubURL, "https://") {
		return errors.New("config: hub_url must use https")
	}
	if c.Token == "" && (c.AgentCertPEM == "" || c.AgentKeyPEM == "") {
		return errors.New("config: either token or agent client certificate is required")
	}
	return nil
}

// applyEnv lets the operator override adapter settings on the server without
// regenerating the bundle.
func (c *Config) applyEnv() {
	env := func(k, cur string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return cur
	}
	c.BackuplyBin = env("BACKUPLY_BIN", "backuply")
	c.ResticBin = env("BACKUPLY_RESTIC_BIN", "restic")
	c.LogDir = env("BACKUPLY_LOG_DIR", "/var/backuply/logs")
	c.BackupDataPath = env("BACKUPLY_DATA_PATH", "")
	c.APIURL = env("BACKUPLY_API_URL", "")
	c.APIUser = env("BACKUPLY_API_USER", "root")
	c.APIKey = env("BACKUPLY_API_KEY", "")
	c.APICAFile = env("BACKUPLY_API_CA", "")
	c.ResticRepo = env("BACKUPLY_RESTIC_REPO", "")
	c.ResticPassword = env("BACKUPLY_RESTIC_PASSWORD", "")
	c.SQLitePath = env("BACKUPLY_SQLITE_PATH", "")
	// Fake mode for demos/tests: never enabled by default.
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("GBACKUP_AGENT_FAKE"))); v == "1" || v == "true" || v == "yes" {
		c.FakeMode = true
	}
}

// configPath resolves the bundle path from the argument or the default.
func configPath(arg string) string {
	if arg != "" {
		return arg
	}
	if p := strings.TrimSpace(os.Getenv("GBACKUP_AGENT_CONFIG")); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\GBackup\agent.json`
	}
	return "/etc/gbackup/agent.json"
}

// agentVersion is compiled in via -ldflags "-X main.agentVersion=...".
var agentVersion = "dev"

var startTime = time.Now()
