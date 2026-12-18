package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Dashboard-initiated OAuth for brand-new Backuply cloud destinations.
// Verified 1.3.8 flow (probe 2026-12-18):
//   POST act=add_backup_server&api=json (type=gdrive) returns {"redirect":"<panel url>&auth_req=1&auth_url=..."}
//   GET that redirect returns a small HTML page with a meta refresh to the
//   provider consent URL (redirect_uri=https://s2.softaculous.com/gdrive/callback.php,
//   state carries loc_name, backup_loc and the panel session URL).
// The provider consent URL is returned to the admin's browser; after consent
// the broker redirects back to the server panel which creates the destination.
// SECURITY: the consent URL's state embeds a live WHM session URL. A fresh
// short-lived session is minted per call; the URL is never logged and is only
// returned through the admin-only command output. Nothing is persisted.

var oauthProviders = map[string]bool{"gdrive": true, "dropbox": true, "onedrive": true}

var oauthProviderHosts = map[string]map[string]bool{
	"gdrive":   {"accounts.google.com": true},
	"dropbox":  {"www.dropbox.com": true, "dropbox.com": true},
	"onedrive": {"login.microsoftonline.com": true, "login.live.com": true},
}

var metaRefreshURLRe = regexp.MustCompile(`(?i)url=([^"'>\s]+)`)

var dropboxAuthCodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,512}$`)

var brokerAuthCodeRe = regexp.MustCompile(`^[A-Za-z0-9._!*+/=~-]{8,}$`)

var dropboxAppKeyRe = regexp.MustCompile(`dropbox\.com/oauth2/authorize[^;]*?encodeURIComponent\("([A-Za-z0-9]{4,64})"\)`)

// StartOAuth begins the Backuply cloud connection flow and returns the
// provider consent URL (or "already added: ..." when Backuply created the
// destination without needing consent).
func (r *Real) StartOAuth(ctx context.Context, provider, name, backupLocation, diskLimit, authCode string) (string, error) {
	provider = strings.TrimSpace(provider)
	authCode = strings.TrimSpace(authCode)
	name = strings.TrimSpace(name)
	backupLocation = strings.TrimSpace(backupLocation)
	diskLimit = strings.TrimSpace(diskLimit)
	if !oauthProviders[provider] {
		return "", errors.New("backuply: provider must be gdrive, dropbox or onedrive")
	}
	if !destNameRe.MatchString(name) {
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

	if (provider == "gdrive" || provider == "onedrive") && authCode != "" {
		// Broker callback replay: after the provider consent, Softaculous
		// redirects the admin's browser to the panel callback URL
		// (act=add_backup_server&addbackuploc=1&...&<provider>_auth_code=...).
		// That URL embeds the *agent's* WHM session cpsess token, so the
		// admin's browser gets a 401 security-token error. Replaying the same
		// callback query under a fresh session from the agent completes the add.
		if len(authCode) > 4096 || !brokerAuthCodeRe.MatchString(authCode) {
			return "", errors.New("backuply: authorization code has an invalid format")
		}
		p, err := r.openPanelBridge(ctx)
		if err != nil {
			return "", err
		}
		defer p.Close()
		q := url.Values{}
		q.Set("act", "add_backup_server")
		q.Set("addbackuploc", "1")
		q.Set("backup_loc", backupLocation)
		q.Set("csrf_token", "1")
		q.Set("custom_disk_limit_percent", "")
		q.Set("disk_limit_percent", diskLimit)
		q.Set("error", "")
		q.Set("location_name", name)
		q.Set(provider+"_auth_code", authCode)
		q.Set("protocol", provider)
		body, status, err := p.get(ctx, q.Encode())
		if err != nil {
			return "", fmt.Errorf("backuply: complete cloud authorization: %w", err)
		}
		if status != http.StatusOK && status != http.StatusFound && status != http.StatusSeeOther {
			return "", fmt.Errorf("backuply: complete cloud authorization returned HTTP %d", status)
		}
		if page, _, gerr := p.get(ctx, "act=backup_servers"); gerr == nil {
			if list, ok := parseBackupServersPage(page); ok {
				for _, raw := range list {
					var d struct {
						Name string `json:"name"`
						Type string `json:"type"`
					}
					if json.Unmarshal(raw, &d) == nil && d.Name == name && d.Type == provider {
						return "connected: Backup Server has been added successfully.", nil
					}
				}
				return "", fmt.Errorf("backuply: complete cloud authorization failed: %s", panelBodyError(body))
			}
		}
		return "", errors.New("backuply: complete cloud authorization could not be confirmed")
	}

	if provider == "dropbox" {
		// Dropbox in Backuply 1.3.8 is a two-step manual-code flow: open
		// https://www.dropbox.com/oauth2/authorize?client_id=<app_key>&response_type=code&token_access_type=offline
		// then paste the code into dropbox_auth_code.
		if authCode == "" {
			authURL, err := r.dropboxAuthorizeURL(ctx, p)
			if err != nil {
				return "", err
			}
			return "authorize:" + authURL, nil
		}
		if !dropboxAuthCodeRe.MatchString(authCode) {
			return "", errors.New("backuply: Dropbox authorization code has an invalid format")
		}
	}

	form := url.Values{}
	form.Set("server_id", "")
	if provider == "dropbox" && authCode != "" {
		form.Set("dropbox_auth_code", authCode)
	}
	form.Set("name", name)
	form.Set("type", provider)
	form.Set("backup_location", backupLocation)
	form.Set("disk_limit_percent", diskLimit)
	form.Set("addbackupserver", "Add Backup Server")
	body, status, err := p.postForm(ctx, "act=add_backup_server&api=json", form)
	if err != nil {
		return "", fmt.Errorf("backuply: start cloud connection: %w", err)
	}
	if status == http.StatusInternalServerError {
		return "", errors.New("backuply: Backuply could not start the cloud connection (request failed)")
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("backuply: start cloud connection returned HTTP %d", status)
	}
	var res struct {
		Redirect string `json:"redirect"`
		Done     struct {
			Msg string `json:"msg"`
		} `json:"done"`
		Error json.RawMessage `json:"error"`
	}
	if jerr := json.Unmarshal(body, &res); jerr != nil {
		return "", errors.New("backuply: start cloud connection returned an unexpected response")
	}
	if len(res.Error) > 0 && string(res.Error) != "null" && string(res.Error) != "[]" {
		return "", fmt.Errorf("backuply: start cloud connection: %s", truncate(plainPanelError(string(res.Error)), 300))
	}
	if strings.TrimSpace(res.Done.Msg) != "" {
		return "connected: " + truncate(plainPanelError(strings.TrimSpace(res.Done.Msg)), 250), nil
	}
	if res.Redirect == "" {
		return "", errors.New("backuply: Backuply did not return an authorization URL")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.Redirect, nil)
	if err != nil {
		return "", err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("backuply: fetch authorization page: %w", err)
	}
	defer resp.Body.Close()
	page := make([]byte, 0)
	buf := make([]byte, 32<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			page = append(page, buf[:n]...)
			if len(page) > 256<<10 {
				break
			}
		}
		if rerr != nil {
			break
		}
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("backuply: authorization page returned HTTP %d", resp.StatusCode)
	}
	authURL := ""
	if loc := resp.Header.Get("Location"); loc != "" {
		authURL = loc
	} else {
		m := metaRefreshURLRe.FindSubmatch(page)
		if len(m) > 1 {
			authURL = html.UnescapeString(strings.Trim(string(m[1]), `"'`))
		}
	}
	if authURL == "" {
		return "", errors.New("backuply: authorization URL not found in Backuply response")
	}
	u, perr := url.Parse(authURL)
	if perr != nil || u.Scheme != "https" || !oauthProviderHosts[provider][u.Hostname()] {
		return "", errors.New("backuply: unexpected authorization URL host from Backuply")
	}
	return authURL, nil
}

// panelBodyError extracts a readable error from a Backuply panel response
// body (JSON error field or stripped HTML).
func panelBodyError(body []byte) string {
	var res struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &res) == nil && len(res.Error) > 0 && string(res.Error) != "null" && string(res.Error) != "[]" {
		return truncate(plainPanelError(string(res.Error)), 300)
	}
	msg := truncate(plainPanelError(string(body)), 300)
	if msg == "" {
		msg = "no details returned by Backuply"
	}
	return msg
}

// dropboxAuthorizeURL reads the Dropbox app key that Backuply renders into the
// add-server page so the dashboard can open the same authorize URL the panel uses.
func (r *Real) dropboxAuthorizeURL(ctx context.Context, p *panelBridge) (string, error) {
	page, status, err := p.get(ctx, "act=add_backup_server")
	if err != nil {
		return "", fmt.Errorf("backuply: open add server page: %w", err)
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("backuply: add server page returned HTTP %d", status)
	}
	m := dropboxAppKeyRe.FindSubmatch(page)
	if len(m) < 2 {
		return "", errors.New("backuply: could not find Dropbox app key in Backuply panel")
	}
	key := string(m[1])
	return "https://www.dropbox.com/oauth2/authorize?client_id=" + url.QueryEscape(key) + "&response_type=code&token_access_type=offline", nil
}

func (f *Fake) StartOAuth(ctx context.Context, provider, name, backupLocation, diskLimit, authCode string) (string, error) {
	provider = strings.TrimSpace(provider)
	if !oauthProviders[provider] {
		return "", errors.New("fake: provider must be gdrive, dropbox or onedrive")
	}
	if !destNameRe.MatchString(strings.TrimSpace(name)) {
		return "", errors.New("fake: destination name is invalid")
	}
	if provider == "dropbox" && strings.TrimSpace(authCode) == "" {
		return "authorize:https://www.dropbox.com/oauth2/authorize?client_id=fake&response_type=code&token_access_type=offline", nil
	}
	if provider == "dropbox" {
		return "connected: Fake backup server has been added successfully.", nil
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?state=fake", nil
}
