package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/gbackup/gbackup/adapter/backuply"
	"github.com/gbackup/gbackup/proto"
)

func signCmd(t *testing.T, priv ed25519.PrivateKey, cmd proto.SignedCommand) proto.SignedCommand {
	t.Helper()
	msg := proto.CanonicalCommandBytes(cmd.ID, cmd.ServerID, cmd.Type, cmd.Args, cmd.IssuedAt)
	cmd.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))
	return cmd
}

func testClient(t *testing.T, pub ed25519.PublicKey, serverID string) *HubClient {
	t.Helper()
	return &HubClient{
		cfg:    &Config{ServerID: serverID},
		pubKey: pub,
	}
}

func TestVerifyCommandsAcceptValid(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	c := testClient(t, pub, "srv-1")
	cmd := signCmd(t, priv, proto.SignedCommand{
		ID: "c1", ServerID: "srv-1", Type: proto.CmdBackupNow,
		Args: json.RawMessage(`{"user":"alice"}`), IssuedAt: time.Now(),
	})
	ok, bad, err := c.VerifyCommands([]proto.SignedCommand{cmd})
	if err != nil {
		t.Fatal(err)
	}
	if len(ok) != 1 || len(bad) != 0 {
		t.Fatalf("ok=%d bad=%d, want 1/0", len(ok), len(bad))
	}
}

func TestVerifyCommandsRejectsBadSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	c := testClient(t, pub, "srv-1")
	cmd := signCmd(t, priv, proto.SignedCommand{
		ID: "c1", ServerID: "srv-1", Type: proto.CmdBackupNow,
		Args: json.RawMessage(`{"user":"alice"}`), IssuedAt: time.Now(),
	})
	// Tamper with args after signing.
	cmd.Args = json.RawMessage(`{"user":"root"}`)
	ok, bad, _ := c.VerifyCommands([]proto.SignedCommand{cmd})
	if len(ok) != 0 || len(bad) != 1 {
		t.Fatalf("tampered command was accepted: ok=%d bad=%d", len(ok), len(bad))
	}
}

func TestVerifyCommandsRejectsWrongSigner(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	c := testClient(t, pub, "srv-1")
	cmd := signCmd(t, otherPriv, proto.SignedCommand{
		ID: "c1", ServerID: "srv-1", Type: proto.CmdBackupNow,
		Args: json.RawMessage(`{}`), IssuedAt: time.Now(),
	})
	ok, bad, _ := c.VerifyCommands([]proto.SignedCommand{cmd})
	if len(ok) != 0 || len(bad) != 1 {
		t.Fatalf("wrong signer accepted: ok=%d bad=%d", len(ok), len(bad))
	}
}

func TestVerifyCommandsRejectsNonWhitelisted(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	c := testClient(t, pub, "srv-1")
	cmd := signCmd(t, priv, proto.SignedCommand{
		ID: "c1", ServerID: "srv-1", Type: "rm_rf_everything",
		Args: json.RawMessage(`{}`), IssuedAt: time.Now(),
	})
	ok, bad, _ := c.VerifyCommands([]proto.SignedCommand{cmd})
	if len(ok) != 0 || len(bad) != 1 {
		t.Fatalf("non-whitelisted command accepted: ok=%d bad=%d", len(ok), len(bad))
	}
}

func TestVerifyCommandsRejectsWrongServerAndStale(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	c := testClient(t, pub, "srv-1")
	otherServer := signCmd(t, priv, proto.SignedCommand{
		ID: "c1", ServerID: "srv-2", Type: proto.CmdRefreshLicense,
		Args: json.RawMessage(`{}`), IssuedAt: time.Now(),
	})
	stale := signCmd(t, priv, proto.SignedCommand{
		ID: "c2", ServerID: "srv-1", Type: proto.CmdRefreshLicense,
		Args: json.RawMessage(`{}`), IssuedAt: time.Now().Add(-time.Hour),
	})
	ok, bad, _ := c.VerifyCommands([]proto.SignedCommand{otherServer, stale})
	if len(ok) != 0 || len(bad) != 2 {
		t.Fatalf("ok=%d bad=%d, want 0/2", len(ok), len(bad))
	}
}

func TestVerifyCommandsWithoutPubKeyRefusesAll(t *testing.T) {
	c := testClient(t, nil, "srv-1")
	ok, bad, err := c.VerifyCommands([]proto.SignedCommand{{ID: "x", ServerID: "srv-1", Type: proto.CmdRefreshLicense}})
	if err == nil {
		t.Fatal("expected error without hub public key")
	}
	if len(ok) != 0 || len(bad) != 1 {
		t.Fatalf("expected all rejected; ok=%d bad=%d", len(ok), len(bad))
	}
}

func TestExecutorBackupNowValidation(t *testing.T) {
	exec := &Executor{adapter: nil, serverID: "srv-1"}
	// Missing user must fail before touching the adapter (nil would panic otherwise).
	res := exec.Execute(nil, proto.SignedCommand{Type: proto.CmdBackupNow, Args: json.RawMessage(`{}`)})
	if res.Status != "failed" || res.Error == "" {
		t.Fatalf("expected failure for missing user: %+v", res)
	}
}

func TestExecutorRestore(t *testing.T) {
	// Missing user must fail before touching the adapter (nil would panic otherwise).
	exec := &Executor{adapter: nil, serverID: "srv-1"}
	res := exec.Execute(context.Background(), proto.SignedCommand{Type: proto.CmdRestore, Args: json.RawMessage(`{}`)})
	if res.Status != "failed" || res.Error == "" {
		t.Fatalf("expected failure for missing user: %+v", res)
	}

	f := backuply.NewFake()
	okExec := &Executor{adapter: f, serverID: "srv-1"}
	res = okExec.Execute(context.Background(), proto.SignedCommand{
		Type: proto.CmdRestore,
		Args: json.RawMessage(`{"user":"alice"}`),
	})
	if res.Status != "succeeded" || res.Run == nil || res.Run.Kind != "restore" || res.Run.Status != "completed" {
		t.Fatalf("unexpected restore result: %+v run=%+v", res, res.Run)
	}
	res = okExec.Execute(context.Background(), proto.SignedCommand{
		Type: proto.CmdRestore,
		Args: json.RawMessage(`{"user":"alice","filename":"missing.tar.gz"}`),
	})
	if res.Status != "failed" || res.Run == nil || res.Run.Status != "failed" || res.Run.Kind != "restore" {
		t.Fatalf("missing archive should fail with a failed run: %+v run=%+v", res, res.Run)
	}
}

func TestConfigValidate(t *testing.T) {
	c := &Config{ServerID: "s", HubURL: "http://insecure"}
	if err := c.validate(); err == nil {
		t.Fatal("http hub URL must be rejected")
	}
	c.HubURL = "https://hub.example.com"
	c.CACertPEM = "ca"
	c.Token = "tok"
	if err := c.validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	// Bootstrap config from install.sh: token only, no server_id or cert yet.
	boot := &Config{HubURL: "https://hub.example.com", CACertPEM: "ca", Token: "tok"}
	if err := boot.validate(); err != nil {
		t.Fatalf("token-only bootstrap config rejected: %v", err)
	}
	if err := (&Config{HubURL: "https://hub.example.com", CACertPEM: "ca"}).validate(); err == nil {
		t.Fatal("missing token and cert must fail")
	}
	c.Token = ""
	if err := c.validate(); err == nil {
		t.Fatal("missing token and cert must fail")
	}
	if err := (&Config{HubURL: "https://hub.example.com", CACertPEM: "ca", AgentCertPEM: "cert", AgentKeyPEM: "key"}).validate(); err == nil {
		t.Fatal("enrolled config without server_id must fail")
	}
}

func TestNeedsFreshReport(t *testing.T) {
	for _, typ := range []string{
		proto.CmdBackupNow, proto.CmdApplyTemplate, proto.CmdEnableJob,
		proto.CmdDisableJob, proto.CmdDeleteJob, proto.CmdUpdate, proto.CmdSettingsUpdate,
	} {
		if !needsFreshReport(typ) {
			t.Errorf("%s should carry a fresh state report with its result", typ)
		}
	}
	// delete_job was missing from the list: the hub showed stale drift until
	// the next scheduled sync even though the job was already gone.
	for _, typ := range []string{proto.CmdCollectState, proto.CmdRestoreCheck, proto.CmdRefreshLicense, "unknown"} {
		if needsFreshReport(typ) {
			t.Errorf("%s should not carry a fresh state report", typ)
		}
	}
}
