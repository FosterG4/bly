package backuply

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gbackup/gbackup/proto"
)

// ParseAccountsJSON parses `backuply --list_accounts --json`:
//
//	[{"username":"alice","status":"Active","backups_count":3}]
func ParseAccountsJSON(out string) ([]proto.Account, error) {
	trimmed := strings.TrimSpace(out)
	if !strings.HasPrefix(trimmed, "[") {
		return nil, fmt.Errorf("unexpected --list_accounts output: %s", truncate(trimmed, 200))
	}
	var rows []struct {
		Username     string `json:"username"`
		Status       string `json:"status"`
		BackupsCount int    `json:"backups_count"`
	}
	if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
		return nil, fmt.Errorf("parse --list_accounts: %w", err)
	}
	accts := make([]proto.Account, 0, len(rows))
	for _, r := range rows {
		u := strings.TrimSpace(r.Username)
		if u == "" {
			continue
		}
		accts = append(accts, proto.Account{Username: u, Status: strings.TrimSpace(r.Status), BackupsCount: r.BackupsCount})
	}
	return accts, nil
}

// listAccounts runs `backuply --list_accounts --json`.
func (r *Real) listAccounts(ctx context.Context) ([]proto.Account, error) {
	out, stderr, err := r.run(ctx, "--list_accounts", "--json")
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w: %s", err, truncate(strings.TrimSpace(stderr+out), 300))
	}
	return ParseAccountsJSON(out)
}

// inventorySnapshot returns accounts and restore points. Listing restore points
// costs one Backuply CLI call per account, and CollectState runs on every
// agent poll, so the result is cached for Options.InventoryEvery (a poll that
// misses the cache keeps the previous snapshot when a fresh call fails).
// dests is passed through: destinations are derived from each poll's job list.
func (r *Real) inventorySnapshot(ctx context.Context, dests []proto.Destination) ([]proto.Account, []proto.Destination, []proto.RestorePoint, []string) {
	r.invMu.Lock()
	defer r.invMu.Unlock()

	now := r.opts.Now()
	if r.invValid && r.opts.InventoryEvery > 0 && now.Sub(r.invAt) < r.opts.InventoryEvery {
		return r.accounts, dests, r.restorePts, nil
	}

	var warns []string
	accts, err := r.listAccounts(ctx)
	if err != nil {
		warns = append(warns, fmt.Sprintf("inventory: %v", err))
		if r.invValid {
			return r.accounts, dests, r.restorePts, warns
		}
		return nil, dests, nil, warns
	}
	rps := make([]proto.RestorePoint, 0)
	for _, a := range accts {
		backups, err := r.listUserBackups(ctx, a.Username)
		if err != nil {
			warns = append(warns, fmt.Sprintf("restore points for %s: %v", a.Username, err))
			continue
		}
		for _, b := range backups {
			rps = append(rps, proto.RestorePoint{
				User:         a.Username,
				Filename:     b.Filename,
				Type:         b.Type,
				BackupMethod: b.BackupMethod,
				Date:         b.Date,
				Tech:         b.Tech,
				Size:         b.Size,
				SizeHuman:    b.SizeHuman,
			})
		}
	}
	r.invAt = now
	r.invValid = true
	r.accounts = accts
	r.restorePts = rps
	return accts, dests, rps, warns
}
