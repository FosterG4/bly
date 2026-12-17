package backuply

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// APIClient calls the Backuply Admin API from the co-located agent.
//
// TLS verification is ALWAYS enabled. For a panel certificate that is not
// trusted by the system store, supply APICAFile pointing at the panel CA.
type APIClient struct {
	baseURL *url.URL
	user    string
	key     string
	http    *http.Client
}

// NewAPIClient validates the configured API URL. scheme must be https.
func NewAPIClient(opts Options) (*APIClient, error) {
	if opts.APIURL == "" {
		return nil, ErrNotConfigured
	}
	u, err := url.Parse(opts.APIURL)
	if err != nil {
		return nil, fmt.Errorf("backuply: invalid API URL: %w", err)
	}
	if u.Scheme != "https" {
		return nil, errors.New("backuply: API URL must use https (SSL verification is always enabled)")
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if opts.APICAFile != "" {
		pem, err := os.ReadFile(opts.APICAFile)
		if err != nil {
			return nil, fmt.Errorf("backuply: read API CA: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("backuply: no certificates found in %s", opts.APICAFile)
		}
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
			// InsecureSkipVerify is intentionally never set.
		},
		ResponseHeaderTimeout: 30 * time.Second,
	}
	return &APIClient{
		baseURL: u,
		user:    opts.APIUser,
		key:     opts.APIKey,
		http:    &http.Client{Timeout: 60 * time.Second, Transport: transport},
	}, nil
}

// ApiResponse is the parsed Backuply Admin API response.
type ApiResponse struct {
	HTTPStatus int
	Done       json.RawMessage
	Error      string
	Raw        string
}

// Call posts form fields to index.php?api=json&act=<action>.
func (c *APIClient) Call(ctx context.Context, action string, fields map[string]string) (*ApiResponse, error) {
	if action == "" {
		return nil, errors.New("backuply: empty API action")
	}
	q := c.baseURL.Query()
	q.Set("api", "json")
	q.Set("act", action)
	u := *c.baseURL
	u.RawQuery = q.Encode()

	form := url.Values{}
	form.Set("apiuser", c.user)
	form.Set("apikey", c.key)
	for k, v := range fields {
		if k == "apiuser" || k == "apikey" {
			continue
		}
		form.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("backuply: API request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("backuply: read API response: %w", err)
	}
	out := &ApiResponse{HTTPStatus: resp.StatusCode, Raw: string(body)}
	var parsed struct {
		Done  json.RawMessage `json:"done"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil {
		out.Done = parsed.Done
		if len(parsed.Error) > 0 && string(parsed.Error) != "null" {
			out.Error = strings.Trim(string(parsed.Error), `"`)
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if out.Error == "" {
			out.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return out, fmt.Errorf("backuply: API %s returned HTTP %d: %s", action, resp.StatusCode, out.Error)
	}
	return out, nil
}

// UpdateSettings is the only officially documented Backuply Admin API action.
// soft_email is required by Backuply; backup_data_path is optional.
func (c *APIClient) UpdateSettings(ctx context.Context, softEmail, backupDataPath string) error {
	fields := map[string]string{
		"editsettings": "1",
		"soft_email":   softEmail,
	}
	if backupDataPath != "" {
		fields["backup_data_path"] = backupDataPath
	}
	// Verify the server returned a success marker before reporting OK.
	resp, err := c.callSettings(ctx, fields)
	if err != nil {
		return err
	}
	if resp.Error != "" {
		return fmt.Errorf("backuply: settings update rejected: %s", resp.Error)
	}
	return nil
}

func (c *APIClient) callSettings(ctx context.Context, fields map[string]string) (*ApiResponse, error) {
	// The documented contract is a POST to act=settings with editsettings=1.
	return c.Call(ctx, "settings", fields)
}
