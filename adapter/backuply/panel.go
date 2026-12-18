package backuply

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// Backuply panel HTTP bridge (WHM session) for destination test and delete.
// Verified on 1.3.8:
//   - POST index.php?act=add_backup_server&edit_backup_server=1&conn_check=1
//     with server_id + form fields -> body starts "1" (ok) or "0" (failed)
//   - POST index.php?act=backup_servers&api=json server_ids=<id>[&del_backup_servers=1]
//     -> {"done":{"msg":"Backup Server removed succesfully"}}

var destinationIDRe = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)

type panelBridge struct {
	client *http.Client
	tr     *http.Transport
	base   string
	// purge terminates the one-time WHM session created for this bridge. It is
	// called exactly once by Close so the cpsess token dies as soon as the
	// panel call finishes.
	purge func()
}

// openPanelBridge creates a fresh WHM session and returns an authenticated
// local client for the Backuply admin panel. Session URL/token stay in memory.
func (r *Real) openPanelBridge(ctx context.Context) (*panelBridge, error) {
	if err := r.ensureBridgeVersion(ctx); err != nil {
		return nil, err
	}
	bin := r.opts.Whmapi1Bin
	if bin == "" {
		bin = "whmapi1"
	}
	out, stderr, err := r.opts.Exec(ctx, bin, "create_user_session", "user=root", "service=whostmgrd", "--output=json")
	if err != nil {
		return nil, fmt.Errorf("backuply: create WHM session: %w: %s", err, truncate(strings.TrimSpace(stderr), 300))
	}
	var sess struct {
		Metadata struct {
			Result int `json:"result"`
		} `json:"metadata"`
		Data struct {
			URL     string `json:"url"`
			Token   string `json:"cp_security_token"`
			Session string `json:"session"`
		} `json:"data"`
	}
	if jerr := json.Unmarshal([]byte(out), &sess); jerr != nil || sess.Data.URL == "" || sess.Metadata.Result != 1 {
		return nil, errors.New("backuply: unexpected create_user_session response")
	}
	startURL, perr := url.Parse(sess.Data.URL)
	if perr != nil || startURL.Hostname() == "" {
		return nil, errors.New("backuply: invalid WHM session URL")
	}
	host := startURL.Hostname()
	port := startURL.Port()
	if port == "" {
		port = "2087"
	}
	pool, _ := x509.SystemCertPool()
	if pool == nil {
		pool = x509.NewCertPool()
	}
	caFile := r.opts.APICAFile
	if caFile == "" {
		caFile = "/var/cpanel/ssl/cpanel/cpanel.pem"
	}
	if pem, rerr := os.ReadFile(caFile); rerr == nil {
		pool.AppendCertsFromPEM(pem)
	}
	dialAddr := net.JoinHostPort("127.0.0.1", port)
	tr := &http.Transport{
		Proxy: nil,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
			ServerName: host,
		},
		DialContext: func(dctx context.Context, network, _ string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 15 * time.Second}
			return d.DialContext(dctx, "tcp", dialAddr)
		},
		ResponseHeaderTimeout: 120 * time.Second,
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: tr, Jar: jar, Timeout: 120 * time.Second}
	loginReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sess.Data.URL, nil)
	if err != nil {
		tr.CloseIdleConnections()
		r.purgeWHMSession(sess.Data.Session)
		return nil, err
	}
	loginResp, err := client.Do(loginReq)
	if err != nil {
		tr.CloseIdleConnections()
		r.purgeWHMSession(sess.Data.Session)
		return nil, fmt.Errorf("backuply: WHM session login: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(loginResp.Body, 1<<20))
	_ = loginResp.Body.Close()
	if loginResp.StatusCode >= 400 {
		tr.CloseIdleConnections()
		r.purgeWHMSession(sess.Data.Session)
		return nil, fmt.Errorf("backuply: WHM session login returned HTTP %d", loginResp.StatusCode)
	}
	prefix := strings.TrimSuffix(strings.TrimSuffix(startURL.Path, "/"), "/login")
	base := "https://" + net.JoinHostPort(host, port) + prefix + "/cgi/backuply/index.php"
	p := &panelBridge{client: client, tr: tr, base: base}
	if sess.Data.Session != "" {
		session := sess.Data.Session
		p.purge = func() { r.purgeWHMSession(session) }
	}
	return p, nil
}

func (p *panelBridge) Close() {
	p.tr.CloseIdleConnections()
	if p.purge != nil {
		fn := p.purge
		p.purge = nil
		fn()
	}
}

var whmSessionNameRe = regexp.MustCompile(`^[A-Za-z0-9_.:,+-]{8,256}$`)

// purgeWHMSession deletes the WHM session created for one panel bridge call so
// its cpsess token is invalid immediately afterwards. Best effort; errors are
// ignored because the session also expires on its own (5 minutes).
func (r *Real) purgeWHMSession(session string) {
	if !whmSessionNameRe.MatchString(session) {
		return
	}
	bin := r.opts.WhmPerlBin
	if bin == "" {
		bin = "/usr/local/cpanel/3rdparty/bin/perl"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = r.opts.Exec(ctx, bin, "-I/usr/local/cpanel", "-e", `require Cpanel::Session; Cpanel::Session->new()->purge($ARGV[0], "gbackup-agent");`, "--", session)
}

func (p *panelBridge) get(ctx context.Context, query string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"?"+query, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return body, resp.StatusCode, rerr
}

func (p *panelBridge) postForm(ctx context.Context, query string, form url.Values) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"?"+query, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return body, resp.StatusCode, rerr
}

// parseBackupServersJS extracts the `backup_servers = {...}` JSON object the
// panel embeds on act=backup_servers. Values may contain credentials; the
// caller must never log or return them.
func parseBackupServersJS(page string) (map[string]map[string]any, error) {
	loc := regexp.MustCompile(`backup_servers\s*=\s*`).FindStringIndex(page)
	if loc == nil {
		return nil, errors.New("backuply: backup servers data not found in panel page")
	}
	rest := strings.TrimLeft(page[loc[1]:], " \t\r\n")
	if strings.HasPrefix(rest, "[]") {
		// PHP json_encode renders an empty destination map as [].
		return map[string]map[string]any{}, nil
	}
	dec := json.NewDecoder(strings.NewReader(rest))
	dec.UseNumber()
	var out map[string]map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("backuply: parse backup servers data: %w", err)
	}
	return out, nil
}

// TestDestination tests connection for an existing remote destination using
// Backuply's own conn_check action with that destination's stored settings.
func (r *Real) TestDestination(ctx context.Context, destID string) (string, error) {
	destID = strings.TrimSpace(destID)
	if !destinationIDRe.MatchString(destID) {
		return "", errors.New("backuply: destination id must be a positive integer")
	}
	p, err := r.openPanelBridge(ctx)
	if err != nil {
		return "", err
	}
	defer p.Close()
	page, status, err := p.get(ctx, "act=backup_servers")
	if err != nil || status != http.StatusOK {
		return "", fmt.Errorf("backuply: load backup servers page failed (%v, HTTP %d)", err, status)
	}
	servers, err := parseBackupServersJS(string(page))
	if err != nil {
		return "", err
	}
	srv, ok := servers[destID]
	if !ok {
		return "", fmt.Errorf("backuply: backup server %s not found", destID)
	}
	form := url.Values{}
	form.Set("server_id", destID)
	for k, v := range srv {
		switch val := v.(type) {
		case string:
			form.Set(k, val)
		case json.Number:
			form.Set(k, val.String())
		case bool:
			if val {
				form.Set(k, "1")
			}
		}
	}
	body, status, err := p.postForm(ctx, "act=add_backup_server&edit_backup_server=1&conn_check=1", form)
	if err != nil {
		return "", fmt.Errorf("backuply: connection test request: %w", err)
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("backuply: connection test returned HTTP %d", status)
	}
	text := strings.TrimSpace(string(body))
	if strings.HasPrefix(text, "1") {
		msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "1"), ":"))
		if msg == "" {
			msg = "connection succeeded"
		}
		return truncate(msg, 300), nil
	}
	msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "0"), ":"))
	msg = strings.TrimSpace(plainPanelError(msg))
	if msg == "" {
		msg = "connection failed"
	}
	return "", errors.New("backuply: connection test failed: " + truncate(msg, 300))
}

// DeleteDestination removes a remote backup server via Backuply's panel
// action. The caller (hub) requires an explicit confirm before this runs; the
// panel's del_backup_servers flag is always sent so destinations holding
// backups are removed too. Returns the panel's success message.
func (r *Real) DeleteDestination(ctx context.Context, destID string) (string, error) {
	destID = strings.TrimSpace(destID)
	if !destinationIDRe.MatchString(destID) {
		return "", errors.New("backuply: destination id must be a positive integer")
	}
	p, err := r.openPanelBridge(ctx)
	if err != nil {
		return "", err
	}
	defer p.Close()
	form := url.Values{}
	form.Set("server_ids", destID)
	form.Set("del_backup_servers", "1")
	body, status, err := p.postForm(ctx, "act=backup_servers&api=json", form)
	if err != nil {
		return "", fmt.Errorf("backuply: delete destination request: %w", err)
	}
	// The panel's POST response is not reliable: for a real destination it may
	// return an empty/non-JSON body even though the delete succeeded. Always
	// verify against the destination list before reporting the outcome.
	doneMsg := ""
	if status == http.StatusOK {
		var res struct {
			Done struct {
				Msg string `json:"msg"`
			} `json:"done"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(body, &res) == nil {
			if len(res.Error) > 0 && string(res.Error) != "null" && string(res.Error) != "[]" {
				return "", fmt.Errorf("backuply: delete destination: %s", truncate(plainPanelError(string(res.Error)), 300))
			}
			doneMsg = strings.TrimSpace(res.Done.Msg)
		}
	}
	if page, _, gerr := p.get(ctx, "act=backup_servers"); gerr == nil {
		if list, ok := parseBackupServersPage(page); ok {
			if _, still := list[destID]; !still {
				if doneMsg != "" {
					return truncate(plainPanelError(doneMsg), 300), nil
				}
				return "Backup Server removed successfully", nil
			}
			return "", fmt.Errorf("backuply: destination %s still present after delete", destID)
		}
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("backuply: delete destination returned HTTP %d", status)
	}
	if doneMsg != "" {
		return truncate(plainPanelError(doneMsg), 300), nil
	}
	return "", errors.New("backuply: delete destination did not confirm success")
}

// parseBackupServersPage extracts the backup_servers JS object from the
// backup_servers admin page.
func parseBackupServersPage(page []byte) (map[string]json.RawMessage, bool) {
	loc := regexp.MustCompile(`backup_servers\s*=\s*`).FindIndex(page)
	if loc == nil {
		return nil, false
	}
	rest := strings.TrimLeft(string(page[loc[1]:]), " \t\r\n")
	if strings.HasPrefix(rest, "[]") {
		// PHP json_encode renders an empty destination map as [].
		return map[string]json.RawMessage{}, true
	}
	var list map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(rest))
	if err := dec.Decode(&list); err != nil {
		return nil, false
	}
	return list, true
}

func (f *Fake) TestDestination(ctx context.Context, destID string) (string, error) {
	if !destinationIDRe.MatchString(strings.TrimSpace(destID)) {
		return "", errors.New("fake: destination id must be a positive integer")
	}
	return "connection succeeded (fake)", nil
}

func (f *Fake) DeleteDestination(ctx context.Context, destID string) (string, error) {
	if !destinationIDRe.MatchString(strings.TrimSpace(destID)) {
		return "", errors.New("fake: destination id must be a positive integer")
	}
	return "backup server deleted (fake)", nil
}
