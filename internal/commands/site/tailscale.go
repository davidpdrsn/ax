package site

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiBase = "https://api.tailscale.com/api/v2"

// service is a Tailscale Service, as the API reads and writes it.
type service struct {
	Name        string            `json:"name"`
	Addrs       []string          `json:"addrs,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Ports       []string          `json:"ports"`
	Tags        []string          `json:"tags"`
}

func (s service) hasTag(tag string) bool { return slices.Contains(s.Tags, tag) }

// api calls the Tailscale API as the OAuth client. It's safe to use from
// several goroutines.
type api struct {
	secret string

	mu      sync.Mutex
	token   string
	expires time.Time
}

// newAPI reads the OAuth client's secret from ~/.config/tailscale/auth-key,
// where `just tailscale-auth-key` in ~/config puts it on every server.
func newAPI() (*api, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, ".config", "tailscale", "auth-key")
	secret, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the Tailscale OAuth client's secret: %w", err)
	}
	return &api{secret: strings.TrimSpace(string(secret))}, nil
}

// accessToken returns a token from the OAuth client, and gets a new one a
// minute before the old one expires. The API takes the secret without the
// client's ID.
func (a *api) accessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Now().Before(a.expires) {
		return a.token, nil
	}
	form := url.Values{"client_secret": {a.secret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := do(req, &body); err != nil {
		return "", fmt.Errorf("getting a Tailscale API token: %w", err)
	}
	a.token = body.AccessToken
	a.expires = time.Now().Add(time.Duration(body.ExpiresIn)*time.Second - time.Minute)
	return a.token, nil
}

func (a *api) call(ctx context.Context, method, path string, in, out any) error {
	token, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := do(req, out); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	return nil
}

// do sends req and decodes the JSON response into out, unless out is nil.
func do(req *http.Request, out any) error {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

// services returns every service in the tailnet, sorted by name.
func (a *api) services(ctx context.Context) ([]service, error) {
	var body struct {
		Services []service `json:"vipServices"`
	}
	if err := a.call(ctx, http.MethodGet, "/tailnet/-/services", nil, &body); err != nil {
		return nil, err
	}
	slices.SortFunc(body.Services, func(a, b service) int { return strings.Compare(a.Name, b.Name) })
	return body.Services, nil
}

// putService creates s, or replaces the service with its name.
func (a *api) putService(ctx context.Context, s service) error {
	return a.call(ctx, http.MethodPut, "/tailnet/-/services/"+s.Name, s, nil)
}

func (a *api) deleteService(ctx context.Context, name Name) error {
	return a.call(ctx, http.MethodDelete, "/tailnet/-/services/"+name.service(), nil, nil)
}

// tailnetName returns the tailnet's DNS name, such as tailbfde08.ts.net.
func tailnetName(ctx context.Context) (string, error) {
	out, err := tailscale(ctx, "status", "--json")
	if err != nil {
		return "", err
	}
	var status struct {
		MagicDNSSuffix string
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return "", fmt.Errorf("reading tailscale status: %w", err)
	}
	if status.MagicDNSSuffix == "" {
		return "", errors.New("tailscale status has no tailnet name. Is tailscaled running and logged in?")
	}
	return status.MagicDNSSuffix, nil
}

// serve makes this machine host name's service and forward it to port.
// tailscaled keeps it across restarts.
func serve(ctx context.Context, name Name, port int) error {
	_, err := tailscale(ctx, "serve", "--bg", "--service="+name.service(), "--https=443", "http://127.0.0.1:"+strconv.Itoa(port))
	return err
}

// unserve stops hosting name's service on this machine. It succeeds when the
// machine doesn't host it.
func unserve(ctx context.Context, name Name) error {
	_, err := tailscale(ctx, "serve", "clear", name.service())
	return err
}

func tailscale(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "tailscale", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("tailscale %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
