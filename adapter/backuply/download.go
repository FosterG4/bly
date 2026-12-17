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

// Downloading a backup uses Backuply's own panel download endpoint through the
// local WHM session bridge: root runs `whmapi1 create_user_session` (fresh,
// short-lived session; token kept in memory), logs into the panel, then GETs
//
//	index.php?act=restore&download=1&filename=<archive>&server_id=<id>&user=<user>
//
// Verified on Backuply 1.3.8: HTTP 200, Content-Type application/download,
// Content-Disposition attachment, body is the archive (gzip). The archive is
// written to a private temp file for the agent to upload to the hub.

var (
	downloadUserRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	downloadFileRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,200}$`)
	downloadServerIDRe = regexp.MustCompile(`^-?[0-9]{1,10}$`)
)

// DownloadBackup fetches one archive and returns the path of a temp file
// holding its bytes. The caller must remove the file.
func (r *Real) DownloadBackup(ctx context.Context, user, filename, serverID string) (string, error) {
	user = strings.TrimSpace(user)
	filename = strings.TrimSpace(filename)
	serverID = strings.TrimSpace(serverID)
	if serverID == "" {
		serverID = "-1"
	}
	if !downloadUserRe.MatchString(user) {
		return "", errors.New("backuply: invalid user for download")
	}
	if !downloadFileRe.MatchString(filename) {
		return "", errors.New("backuply: invalid filename for download")
	}
	if !downloadServerIDRe.MatchString(serverID) {
		return "", errors.New("backuply: invalid server_id for download")
	}
	bin := r.opts.Whmapi1Bin
	if bin == "" {
		bin = "whmapi1"
	}
	out, stderr, err := r.opts.Exec(ctx, bin, "create_user_session", "user=root", "service=whostmgrd", "--output=json")
	if err != nil {
		return "", fmt.Errorf("backuply: create WHM session for download: %w: %s", err, truncate(strings.TrimSpace(stderr), 300))
	}
	var sess struct {
		Metadata struct {
			Result int `json:"result"`
		} `json:"metadata"`
		Data struct {
			URL   string `json:"url"`
			Token string `json:"cp_security_token"`
		} `json:"data"`
	}
	if jerr := json.Unmarshal([]byte(out), &sess); jerr != nil || sess.Data.URL == "" || sess.Data.Token == "" || sess.Metadata.Result != 1 {
		return "", errors.New("backuply: unexpected create_user_session response")
	}
	startURL, perr := url.Parse(sess.Data.URL)
	if perr != nil || startURL.Hostname() == "" {
		return "", errors.New("backuply: invalid WHM session URL")
	}
	host := startURL.Hostname()
	port := startURL.Port()
	if port == "" {
		port = "2087"
	}

	// Verify TLS against the server's certificate (system roots plus the WHM
	// CA/cert bundle when present); connect to loopback since the agent is
	// co-located with WHM. Verification is never disabled.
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
	client := &http.Client{Transport: tr, Jar: jar}
	defer tr.CloseIdleConnections()

	loginReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sess.Data.URL, nil)
	if err != nil {
		return "", err
	}
	loginResp, err := client.Do(loginReq)
	if err != nil {
		return "", fmt.Errorf("backuply: WHM session login: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(loginResp.Body, 1<<20))
	_ = loginResp.Body.Close()
	if loginResp.StatusCode >= 400 {
		return "", fmt.Errorf("backuply: WHM session login returned HTTP %d", loginResp.StatusCode)
	}

	prefix := strings.TrimSuffix(strings.TrimSuffix(startURL.Path, "/"), "/login")
	q := url.Values{}
	q.Set("act", "restore")
	q.Set("download", "1")
	q.Set("filename", filename)
	q.Set("server_id", serverID)
	q.Set("user", user)
	dlURL := "https://" + net.JoinHostPort(host, port) + prefix + "/cgi/backuply/index.php?" + q.Encode()
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(dlReq)
	if err != nil {
		return "", fmt.Errorf("backuply: download request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("backuply: download endpoint returned HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || resp.Header.Get("Content-Disposition") == "" {
		return "", errors.New("backuply: download endpoint did not return an archive")
	}
	tmp, err := os.CreateTemp("", "gbackup-download-*.tar.gz")
	if err != nil {
		return "", err
	}
	_ = tmp.Chmod(0o600)
	n, cerr := io.Copy(tmp, resp.Body)
	if closeErr := tmp.Close(); cerr != nil || closeErr != nil {
		_ = os.Remove(tmp.Name())
		if cerr == nil {
			cerr = closeErr
		}
		return "", fmt.Errorf("backuply: save downloaded archive: %w", cerr)
	}
	if n == 0 {
		_ = os.Remove(tmp.Name())
		return "", errors.New("backuply: download endpoint returned an empty body")
	}
	return tmp.Name(), nil
}

// Fake implementation for tests / fake mode.
func (f *Fake) DownloadBackup(ctx context.Context, user, filename, serverID string) (string, error) {
	if !downloadUserRe.MatchString(user) || !downloadFileRe.MatchString(filename) {
		return "", errors.New("fake: invalid download request")
	}
	tmp, err := os.CreateTemp("", "gbackup-fake-download-*.tar.gz")
	if err != nil {
		return "", err
	}
	_, _ = tmp.WriteString("fake-backup-" + filename)
	_ = tmp.Close()
	return tmp.Name(), nil
}
