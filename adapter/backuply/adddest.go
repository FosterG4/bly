package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// AddDestination creates a Backuply remote storage server through the panel
// add form (POST index.php?act=add_backup_server&api=json), reusing the
// verified bridge. Credentials are write-only: never logged, never returned.
// Verified 2026-12-18 on 1.3.8 with a temporary FTP destination ("Backup Server
// has been added successfully").

var (
	destNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,99}$`)
	destHostRe    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.:-]{0,252}[A-Za-z0-9])?$`)
	destUserRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,127}$`)
	destPathRe    = regexp.MustCompile(`^/[A-Za-z0-9_./-]{0,200}$`)
	destTypeAllow = map[string]bool{"ssh": true, "sftp": true, "ftp": true, "softaws": true, "dropbox": true, "gdrive": true, "onedrive": true}
)

// destinationSpecKeys is the write-only allowlist of destination fields.
var destinationSpecKeys = map[string]bool{
	"name": true, "type": true, "hostname": true, "port": true, "auth_type": true,
	"username": true, "password": true, "ssh_key": true, "ssh_key_pass": true,
	"aws_endpoint": true, "aws_region": true, "aws_bucketname": true,
	"aws_accessKey": true, "aws_secretKey": true, "backup_location": true,
	"disk_limit_percent": true, "custom_disk_limit_percent": true,
}

func validateDestinationSpec(spec map[string]any) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range spec {
		if !destinationSpecKeys[k] {
			return nil, fmt.Errorf("backuply: destination field %q is not allowed", k)
		}
		if v == nil {
			continue
		}
		var s string
		switch t := v.(type) {
		case string:
			s = strings.TrimSpace(t)
		case float64:
			s = strconv.FormatInt(int64(t), 10)
		case int:
			s = strconv.Itoa(t)
		case bool:
			if t {
				s = "1"
			}
		default:
			return nil, fmt.Errorf("backuply: destination field %q has an unsupported type", k)
		}
		if len(s) > 8192 || strings.ContainsAny(s, "\x00\r\n") {
			return nil, fmt.Errorf("backuply: destination field %q is invalid", k)
		}
		out[k] = s
	}
	name := out["name"]
	if !destNameRe.MatchString(name) {
		return nil, errors.New("backuply: destination name is invalid")
	}
	typ := out["type"]
	if !destTypeAllow[typ] {
		return nil, errors.New("backuply: destination type must be ssh, sftp, ftp, softaws, dropbox, gdrive or onedrive")
	}
	loc := out["backup_location"]
	if !destPathRe.MatchString(loc) || strings.Contains(loc, "..") {
		return nil, errors.New("backuply: backup_location must be an absolute path without '..'")
	}
	if p := out["disk_limit_percent"]; p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 100 {
			return nil, errors.New("backuply: disk_limit_percent must be 1-100")
		}
	} else {
		out["disk_limit_percent"] = "95"
	}
	if typ == "ssh" || typ == "sftp" || typ == "ftp" {
		if !destHostRe.MatchString(out["hostname"]) {
			return nil, errors.New("backuply: hostname is invalid")
		}
		port, err := strconv.Atoi(out["port"])
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("backuply: port must be 1-65535")
		}
		if !destUserRe.MatchString(out["username"]) {
			return nil, errors.New("backuply: username is invalid")
		}
		if out["password"] == "" && out["ssh_key"] == "" {
			return nil, errors.New("backuply: password or ssh_key is required for " + typ)
		}
	}
	if typ == "softaws" {
		for _, k := range []string{"aws_region", "aws_bucketname", "aws_accessKey", "aws_secretKey"} {
			if out[k] == "" {
				return nil, fmt.Errorf("backuply: %s is required for softaws", k)
			}
		}
	}
	return out, nil
}

// AddDestination posts the panel add form with the validated spec.
func (r *Real) AddDestination(ctx context.Context, spec map[string]any) (string, error) {
	clean, err := validateDestinationSpec(spec)
	if err != nil {
		return "", err
	}
	p, err := r.openPanelBridge(ctx)
	if err != nil {
		return "", err
	}
	defer p.Close()
	page, status, err := p.get(ctx, "act=add_backup_server")
	if err != nil || status != http.StatusOK {
		return "", fmt.Errorf("backuply: load add backup server form failed (%v, HTTP %d)", err, status)
	}
	form, err := parseNamedForm(string(page), "addbackupserver")
	if err != nil {
		return "", err
	}
	form.Set("server_id", "")
	for k, v := range clean {
		form.Set(k, v)
	}
	if form.Get("addbackupserver") == "" {
		form.Set("addbackupserver", "Add Backup Server")
	}
	body, status, err := p.postForm(ctx, "act=add_backup_server&api=json", form)
	if err != nil {
		return "", fmt.Errorf("backuply: add destination request: %w", err)
	}
	if status == http.StatusInternalServerError {
		return "", errors.New("backuply: Backuply could not add the destination (connection check failed or invalid settings)")
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("backuply: add destination returned HTTP %d", status)
	}
	var res struct {
		Done struct {
			Msg string `json:"msg"`
		} `json:"done"`
		Error json.RawMessage `json:"error"`
	}
	if jerr := json.Unmarshal(body, &res); jerr != nil {
		return "", errors.New("backuply: add destination returned an unexpected response")
	}
	if len(res.Error) > 0 && string(res.Error) != "null" && string(res.Error) != "[]" {
		return "", fmt.Errorf("backuply: add destination: %s", truncate(plainPanelError(string(res.Error)), 300))
	}
	if strings.TrimSpace(res.Done.Msg) == "" {
		return "", errors.New("backuply: add destination did not confirm success")
	}
	return truncate(plainPanelError(strings.TrimSpace(res.Done.Msg)), 300), nil
}

func (f *Fake) AddDestination(ctx context.Context, spec map[string]any) (string, error) {
	clean, err := validateDestinationSpec(spec)
	if err != nil {
		return "", err
	}
	return "backup server " + clean["name"] + " added (fake)", nil
}

var _ = url.Values{}
