package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gbackup/gbackup/adapter/backuply"
	"github.com/gbackup/gbackup/proto"
)

func main() {
	cfgPath := flag.String("config", "", "path to agent bundle JSON (default /etc/gbackup/agent.json)")
	once := flag.Bool("once", false, "run a single sync cycle and exit")
	showVersion := flag.Bool("version", false, "print agent version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("gbackup-agent", agentVersion)
		return
	}

	cfgFile := configPath(*cfgPath)
	cfg, err := loadConfig(cfgFile)
	if err != nil {
		log.Fatalf("agent: %v", err)
	}
	// One-command onboarding: install.sh writes a token-only config. Exchange
	// the single-use token for a client certificate, persist it, and continue
	// with mTLS from here on.
	if cfg.Token != "" && (cfg.AgentCertPEM == "" || cfg.AgentKeyPEM == "") {
		boot, err := newHubClient(cfg)
		if err != nil {
			log.Fatalf("agent: %v", err)
		}
		ectx, ecancel := context.WithTimeout(context.Background(), 60*time.Second)
		enr, err := boot.Enroll(ectx)
		ecancel()
		if err != nil {
			log.Fatalf("agent: enroll failed (token expired or already used?): %v", err)
		}
		cfg.ServerID = enr.ServerID
		cfg.ServerName = enr.ServerName
		cfg.AgentCertPEM = enr.AgentCertPEM
		cfg.AgentKeyPEM = enr.AgentKeyPEM
		cfg.HubPublicKey = enr.HubPublicKey
		cfg.ProtocolVersion = enr.ProtocolVersion
		cfg.Token = ""
		if err := saveConfig(cfgFile, cfg); err != nil {
			log.Printf("[agent] warning: enrolled but could not persist certificate to %s: %v", cfgFile, err)
		} else {
			log.Printf("[agent] enrolled server_id=%s; certificate saved to %s", enr.ServerID, cfgFile)
		}
	}
	client, err := newHubClient(cfg)
	if err != nil {
		log.Fatalf("agent: %v", err)
	}
	// Rotate the client certificate before it expires so no reinstall/bundle
	// is needed; the hub revokes the old serial immediately.
	{
		rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Second)
		client = rotateAgentCertIfNeeded(rctx, cfgFile, cfg, client)
		rcancel()
	}
	adapter := buildAdapter(cfg)
	exec := &Executor{adapter: adapter, serverID: cfg.ServerID, client: client}
	seen := loadSeenStore(cfgFile + ".seen.json")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("[agent] server_id=%s hub=%s version=%s fake=%v", cfg.ServerID, cfg.HubURL, agentVersion, cfg.FakeMode)
	if *once {
		if err := runOnce(ctx, cfg, client, adapter, exec, seen); err != nil {
			log.Fatalf("agent: %v", err)
		}
		return
	}
	go runMetricsLoop(ctx, cfg, client)
	runLoop(ctx, cfg, client, adapter, exec, seen)
}

func buildAdapter(cfg *Config) backuply.Adapter {
	if cfg.FakeMode {
		f := backuply.NewFake()
		if cfg.BackupDataPath != "" {
			f.DataPath = cfg.BackupDataPath
		}
		return f
	}
	return backuply.NewReal(backuply.Options{
		BackuplyBin:    cfg.BackuplyBin,
		ResticBin:      cfg.ResticBin,
		LogDir:         cfg.LogDir,
		BackupDataPath: cfg.BackupDataPath,
		APIURL:         cfg.APIURL,
		APIUser:        cfg.APIUser,
		APIKey:         cfg.APIKey,
		APICAFile:      cfg.APICAFile,
		ResticRepo:     cfg.ResticRepo,
		ResticPassword: cfg.ResticPassword,
		SQLitePath:     cfg.SQLitePath,
	})
}

func runLoop(ctx context.Context, cfg *Config, client *HubClient, adapter backuply.Adapter, exec *Executor, seen *seenStore) {
	poll := time.Duration(cfg.PollSeconds) * time.Second
	backoff := time.Second
	for {
		resp, err := syncCycle(ctx, cfg, client, adapter, exec, seen)
		if err != nil {
			log.Printf("[agent] sync failed: %v (retry in %s)", err, backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 2*time.Minute {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		next := poll
		if resp != nil && resp.NextPollSeconds > 0 {
			// The hub may ask for a fast poll (3 s) while a dashboard view is
			// active; clamp to 2 s minimum so it cannot spin, 10 min maximum.
			next = time.Duration(min(max(resp.NextPollSeconds, 2), 600)) * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}

func runOnce(ctx context.Context, cfg *Config, client *HubClient, adapter backuply.Adapter, exec *Executor, seen *seenStore) error {
	_, err := syncCycle(ctx, cfg, client, adapter, exec, seen)
	return err
}

func syncCycle(ctx context.Context, cfg *Config, client *HubClient, adapter backuply.Adapter, exec *Executor, seen *seenStore) (*proto.SyncResponse, error) {
	cycleCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	report, err := adapter.CollectState(cycleCtx)
	if err != nil {
		// State collection failure is reported to the hub as a warning, not fatal.
		report = proto.Report{
			CollectedAt: time.Now().UTC(),
			Inventory:   proto.Inventory{Hostname: hostname()},
			Adapter:     proto.AdapterInfo{Name: "backuply", Version: backuply.AdapterVersion, Mode: "error"},
			Warnings:    []string{"state collection failed: " + err.Error()},
		}
	}
	resp, err := client.Sync(cycleCtx, proto.SyncRequest{
		ProtocolVersion: proto.ProtocolVersion,
		AgentVersion:    agentVersion,
		Report:          report,
	})
	if err != nil {
		return nil, err
	}
	if len(resp.Commands) == 0 {
		return resp, nil
	}
	valid, invalid, err := client.VerifyCommands(resp.Commands)
	if err != nil {
		return resp, err
	}
	for _, bad := range invalid {
		log.Printf("[agent] rejected unsigned/invalid command %s type=%s", bad.ID, bad.Type)
		_ = client.ReportResult(ctx, bad.ID, proto.CommandResultRequest{
			Status: "rejected", ExitCode: -1, Error: "command failed signature or whitelist verification",
			StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(),
		})
	}
	if seen != nil {
		fresh, repeated := seen.claim(valid)
		for _, dup := range repeated {
			log.Printf("[agent] rejected repeated command %s type=%s", dup.ID, dup.Type)
			_ = client.ReportResult(ctx, dup.ID, proto.CommandResultRequest{
				Status: "rejected", ExitCode: -1, Error: "command already executed or expired in replay window",
				StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(),
			})
		}
		valid = fresh
	}
	for _, cmd := range valid {
		log.Printf("[agent] executing signed command %s type=%s", cmd.ID, cmd.Type)
		cmdCtx, cmdCancel := context.WithTimeout(ctx, 10*time.Minute)
		res := exec.Execute(cmdCtx, cmd)
		if res.Report == nil && needsFreshReport(cmd.Type) {
			// Include a fresh state report so the hub can reconcile drift right away.
			if rep, rerr := adapter.CollectState(cmdCtx); rerr == nil {
				res.Report = &rep
			}
		}
		cmdCancel()
		if err := reportWithRetry(ctx, client, cmd.ID, res); err != nil {
			log.Printf("[agent] failed to report result for %s: %v", cmd.ID, err)
		}
	}
	return resp, nil
}

// needsFreshReport lists commands whose execution changes the job list or
// state the hub reconciles drift from. Their result carries a fresh state
// report so drift updates without waiting for the next scheduled sync.
func needsFreshReport(typ string) bool {
	switch typ {
	case proto.CmdBackupNow, proto.CmdApplyTemplate, proto.CmdEnableJob,
		proto.CmdDisableJob, proto.CmdDeleteJob, proto.CmdUpdate, proto.CmdSettingsUpdate,
		proto.CmdAddDestination, proto.CmdDeleteDestination:
		return true
	}
	return false
}

// reportWithRetry retries transient failures; the command has already run and
// its result would otherwise be lost.
func reportWithRetry(ctx context.Context, client *HubClient, id string, res proto.CommandResultRequest) error {
	var err error
	for attempt := 1; attempt <= 4; attempt++ {
		rctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = client.ReportResult(rctx, id, res)
		cancel()
		var he *hubHTTPError
		if err == nil || (errors.As(err, &he) && !he.Retryable()) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(attempt*attempt) * time.Second):
		}
	}
	return err
}

func hostname() string {
	h, _ := os.Hostname()
	return h
}
