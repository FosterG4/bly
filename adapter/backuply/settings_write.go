package backuply

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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

// Panel settings write through the local WHM session bridge.
// Verified on Backuply 1.3.8: POST index.php?act=settings&api=json with the
// settings form's fields (plus editsettings=<button value>) returns
// {"done":{"msg":"The settings were saved successfully"}}. The form renders
// some inputs empty; they are filled from verified defaults before posting.

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
var pathRe = regexp.MustCompile(`^/[A-Za-z0-9_./-]{0,200}$`)

func (r *Real) updateSettingsViaPanel(ctx context.Context, softEmail, backupDataPath string) error {
	softEmail = strings.TrimSpace(softEmail)
	backupDataPath = strings.TrimSpace(backupDataPath)
	if !emailRe.MatchString(softEmail) {
		return errors.New("backuply: a valid admin email address is required")
	}
	if backupDataPath != "" && (!pathRe.MatchString(backupDataPath) || strings.Contains(backupDataPath, "..")) {
		return errors.New("backuply: backup data path must be an absolute path without '..'")
	}

	bin := r.opts.Whmapi1Bin
	if bin == "" {
		bin = "whmapi1"
	}
	out, stderr, err := r.opts.Exec(ctx, bin, "create_user_session", "user=root", "service=whostmgrd", "--output=json")
	if err != nil {
		return fmt.Errorf("backuply: create WHM session for settings: %w: %s", err, truncate(strings.TrimSpace(stderr), 300))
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
		return errors.New("backuply: unexpected create_user_session response")
	}
	startURL, perr := url.Parse(sess.Data.URL)
	if perr != nil || startURL.Hostname() == "" {
		return errors.New("backuply: invalid WHM session URL")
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
	defer tr.CloseIdleConnections()

	loginReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sess.Data.URL, nil)
	if err != nil {
		return err
	}
	loginResp, err := client.Do(loginReq)
	if err != nil {
		return fmt.Errorf("backuply: WHM session login: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(loginResp.Body, 1<<20))
	_ = loginResp.Body.Close()
	if loginResp.StatusCode >= 400 {
		return fmt.Errorf("backuply: WHM session login returned HTTP %d", loginResp.StatusCode)
	}
	prefix := strings.TrimSuffix(strings.TrimSuffix(startURL.Path, "/"), "/login")
	base := "https://" + net.JoinHostPort(host, port) + prefix + "/cgi/backuply/index.php"

	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?act=settings", nil)
	if err != nil {
		return err
	}
	getResp, err := client.Do(getReq)
	if err != nil {
		return fmt.Errorf("backuply: load settings form: %w", err)
	}
	page, rerr := io.ReadAll(io.LimitReader(getResp.Body, 4<<20))
	_ = getResp.Body.Close()
	if rerr != nil || getResp.StatusCode != http.StatusOK {
		return fmt.Errorf("backuply: load settings form failed (HTTP %d)", getResp.StatusCode)
	}
	form, err := parseSettingsForm(string(page))
	if err != nil {
		return err
	}
	// Fill fields the panel renders empty (verified working values on 1.3.8).
	if form.Get("soft_email") == "" {
		form.Set("soft_email", softEmail)
	}
	if form.Get("from_email") == "" {
		form.Set("from_email", softEmail)
	}
	defaults := map[string]string{
		"time_format": "d/m/Y h:i A", "max_bg_process_autobackup": "1",
		"del_users_backup_retention": "0", "gzip_level": "6", "max_allowed_packet": "64",
		"retry_timeout": "60", "sftp_timeout": "60", "download_storage_limit": "1024",
	}
	for k, v := range defaults {
		if form.Get(k) == "" {
			form.Set(k, v)
		}
	}
	form.Set("soft_email", softEmail)
	if backupDataPath != "" {
		form.Set("backup_data_path", backupDataPath)
	}
	if form.Get("editsettings") == "" {
		form.Set("editsettings", "Edit Settings")
	}

	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"?act=settings&api=json", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	postResp, err := client.Do(postReq)
	if err != nil {
		return fmt.Errorf("backuply: save settings: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(postResp.Body, 1<<20))
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK {
		return fmt.Errorf("backuply: save settings returned HTTP %d", postResp.StatusCode)
	}
	var res struct {
		Done struct {
			Msg string `json:"msg"`
		} `json:"done"`
		Error json.RawMessage `json:"error"`
	}
	if jerr := json.Unmarshal(body, &res); jerr != nil {
		return errors.New("backuply: settings save returned an unexpected response")
	}
	if len(res.Error) > 0 && string(res.Error) != "null" && string(res.Error) != "[]" {
		msg := strings.TrimSpace(plainPanelError(string(res.Error)))
		if msg == "" {
			msg = "settings were rejected by Backuply"
		}
		return fmt.Errorf("backuply: save settings: %s", truncate(msg, 300))
	}
	if strings.TrimSpace(res.Done.Msg) == "" {
		return errors.New("backuply: settings save did not confirm success")
	}
	return nil
}

func plainPanelError(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch r {
		case '<':
			in = true
		case '>':
			in = false
		case '{', '}', '"', ':', '[':
			b.WriteRune(' ')
		default:
			if !in {
				b.WriteRune(r)
			}
		}
	}
	return strings.Join(strings.Fields(html.UnescapeString(b.String())), " ")
}

var (
	settingsFormRe = regexp.MustCompile(`(?s)<form[^>]*name=["']editsettings["'][^>]*>(.*?)</form>`)
	textareaRe     = regexp.MustCompile(`(?s)<textarea([^>]*)>(.*?)</textarea>`)
	selectRe       = regexp.MustCompile(`(?s)<select([^>]*)>(.*?)</select>`)
	optionRe       = regexp.MustCompile(`(?s)<option([^>]*)>([^<]*)`)
	inputRe        = regexp.MustCompile(`(?s)<input([^>]*?)/?>`)
	attrRe         = regexp.MustCompile(`([A-Za-z_:][-A-Za-z0-9_:.]*)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+))?`)
)

func parseHTMLAttrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		k := strings.ToLower(m[1])
		v := m[2]
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		out[k] = html.UnescapeString(v)
	}
	return out
}

// parseSettingsForm extracts the form fields of the Backuply settings form in
// the shape a browser would submit them.
func parseSettingsForm(page string) (url.Values, error) {
	return parseNamedForm(page, "editsettings")
}

// parseNamedForm extracts a named form's fields the way a browser submits them.
func parseNamedForm(page, formName string) (url.Values, error) {
	re := regexp.MustCompile(`(?s)<form[^>]*name=["']` + regexp.QuoteMeta(formName) + `["'][^>]*>(.*?)</form>`)
	fm := re.FindStringSubmatch(page)
	if len(fm) < 2 {
		return nil, errors.New("backuply: form not found in panel page")
	}
	body := fm[1]
	form := url.Values{}
	for _, m := range textareaRe.FindAllStringSubmatch(body, -1) {
		a := parseHTMLAttrs(m[1])
		if n := a["name"]; n != "" {
			form.Set(n, strings.TrimSpace(html.UnescapeString(m[2])))
		}
	}
	rest := textareaRe.ReplaceAllString(body, "")
	for _, m := range selectRe.FindAllStringSubmatch(rest, -1) {
		a := parseHTMLAttrs(m[1])
		n := a["name"]
		if n == "" {
			continue
		}
		first, chosen := "", ""
		for _, om := range optionRe.FindAllStringSubmatch(m[2], -1) {
			oa := parseHTMLAttrs(om[1])
			val, ok := oa["value"]
			if !ok {
				val = strings.TrimSpace(html.UnescapeString(om[2]))
			}
			if first == "" {
				first = val
			}
			if _, sel := oa["selected"]; sel {
				chosen = val
				break
			}
		}
		if chosen == "" {
			chosen = first
		}
		form.Set(n, chosen)
	}
	rest = selectRe.ReplaceAllString(rest, "")
	for _, m := range inputRe.FindAllStringSubmatch(rest, -1) {
		a := parseHTMLAttrs(m[1])
		n := a["name"]
		if n == "" {
			continue
		}
		t := strings.ToLower(a["type"])
		if t == "" {
			t = "text"
		}
		switch t {
		case "checkbox", "radio":
			if _, ok := a["checked"]; ok {
				v := a["value"]
				if v == "" {
					v = "on"
				}
				form.Set(n, v)
			}
		case "submit", "button", "reset", "file":
			if n == "editsettings" && t == "submit" {
				v := a["value"]
				if v == "" {
					v = "Edit Settings"
				}
				form.Set(n, v)
			}
		default:
			form.Set(n, a["value"])
		}
	}
	return form, nil
}
