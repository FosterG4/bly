package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// CloneDestination creates a new Backuply destination that reuses the cloud
// connection (OAuth token / auth code) Backuply already stores for an existing
// destination — the "get it from Backuply itself" path for Google Drive,
// Dropbox and OneDrive. The stored credentials are copied server-side into the
// add form and never leave the server or appear in logs/results.
//
// Verified flow on 1.3.8: GET act=backup_servers exposes each destination's
// settings (including cloud tokens); GET act=add_backup_server gives the add
// form; POST act=add_backup_server&api=json with those fields + new name/path
// creates the destination.

var cloudCloneTypes = map[string]bool{"gdrive": true, "dropbox": true, "onedrive": true, "softaws": true}

func (r *Real) CloneDestination(ctx context.Context, sourceID, name, backupLocation, diskLimit string) (string, error) {
	sourceID = strings.TrimSpace(sourceID)
	name = strings.TrimSpace(name)
	backupLocation = strings.TrimSpace(backupLocation)
	diskLimit = strings.TrimSpace(diskLimit)
	if !destinationIDRe.MatchString(sourceID) {
		return "", errors.New("backuply: source destination id must be a positive integer")
	}
	if !destNameRe.MatchString(name) || !destTypeAllow["gdrive"] {
		return "", errors.New("backuply: destination name is invalid")
	}
	if !destPathRe.MatchString(backupLocation) || strings.Contains(backupLocation, "..") {
		return "", errors.New("backuply: backup_location must be an absolute path without '..'")
	}
	if diskLimit == "" {
		diskLimit = "95"
	}
	if n, err := strconv.Atoi(diskLimit); err != nil || n < 1 || n > 100 {
		return "", errors.New("backuply: disk_limit_percent must be 1-100")
	}
	p, err := r.openPanelBridge(ctx)
	if err != nil {
		return "", err
	}
	defer p.Close()

	listPage, status, err := p.get(ctx, "act=backup_servers")
	if err != nil || status != http.StatusOK {
		return "", fmt.Errorf("backuply: load backup servers page failed (%v, HTTP %d)", err, status)
	}
	servers, err := parseBackupServersJS(string(listPage))
	if err != nil {
		return "", err
	}
	src, ok := servers[sourceID]
	if !ok {
		return "", fmt.Errorf("backuply: source destination %s not found", sourceID)
	}
	typ, _ := src["type"].(string)
	if !cloudCloneTypes[typ] {
		return "", fmt.Errorf("backuply: destination %s is %q — cloning is only for cloud connections (gdrive, dropbox, onedrive, softaws)", sourceID, typ)
	}

	formPage, status, err := p.get(ctx, "act=add_backup_server")
	if err != nil || status != http.StatusOK {
		return "", fmt.Errorf("backuply: load add backup server form failed (%v, HTTP %d)", err, status)
	}
	form, err := parseNamedForm(string(formPage), "addbackupserver")
	if err != nil {
		return "", err
	}
	form.Set("server_id", "")
	for k, v := range src {
		switch val := v.(type) {
		case string:
			// Only copy fields the form knows about (or cloud token fields).
			if form.Has(k) || strings.HasSuffix(k, "_token") || strings.HasSuffix(k, "_auth_code") || strings.HasPrefix(k, "aws_") || k == "password" || k == "username" || k == "hostname" || k == "port" || k == "auth_type" || k == "type" || k == "aws_endpoint" || k == "aws_region" || k == "aws_bucketname" {
				form.Set(k, val)
			}
		case json.Number:
			if form.Has(k) || strings.HasPrefix(k, "aws_") {
				form.Set(k, val.String())
			}
		}
	}
	form.Set("name", name)
	form.Set("backup_location", backupLocation)
	form.Set("disk_limit_percent", diskLimit)
	if form.Get("addbackupserver") == "" {
		form.Set("addbackupserver", "Add Backup Server")
	}
	body, status, err := p.postForm(ctx, "act=add_backup_server&api=json", form)
	if err != nil {
		return "", fmt.Errorf("backuply: clone destination request: %w", err)
	}
	if status == http.StatusInternalServerError {
		return "", errors.New("backuply: Backuply could not add the cloned destination (connection check failed)")
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("backuply: clone destination returned HTTP %d", status)
	}
	var res struct {
		Done struct {
			Msg string `json:"msg"`
		} `json:"done"`
		Error json.RawMessage `json:"error"`
	}
	if jerr := json.Unmarshal(body, &res); jerr != nil {
		return "", errors.New("backuply: clone destination returned an unexpected response")
	}
	if len(res.Error) > 0 && string(res.Error) != "null" && string(res.Error) != "[]" {
		return "", fmt.Errorf("backuply: clone destination: %s", truncate(plainPanelError(string(res.Error)), 300))
	}
	if strings.TrimSpace(res.Done.Msg) == "" {
		return "", errors.New("backuply: clone destination did not confirm success")
	}
	return truncate(plainPanelError(strings.TrimSpace(res.Done.Msg)), 300), nil
}

func (f *Fake) CloneDestination(ctx context.Context, sourceID, name, backupLocation, diskLimit string) (string, error) {
	if !destinationIDRe.MatchString(strings.TrimSpace(sourceID)) {
		return "", errors.New("fake: source destination id must be a positive integer")
	}
	if !destNameRe.MatchString(strings.TrimSpace(name)) {
		return "", errors.New("fake: destination name is invalid")
	}
	return "backup server " + strings.TrimSpace(name) + " added from existing connection (fake)", nil
}

var _ = url.Values{}
