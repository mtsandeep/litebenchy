package litebin

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is a small LiteBin orchestrator API client.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// Meta is the public platform metadata returned by /meta.
type Meta struct {
	Domain             string `json:"domain"`
	DashboardSubdomain string `json:"dashboard_subdomain"`
	PokeSubdomain      string `json:"poke_subdomain"`
	RoutingMode        string `json:"routing_mode"`
	Version            string `json:"version"`
}

// Whoami identifies the active token.
type Whoami struct {
	Kind      string  `json:"kind"`
	Name      *string `json:"name"`
	Scope     *string `json:"scope"`
	ProjectID *string `json:"project_id"`
	TokenID   *string `json:"token_id"`
	Username  *string `json:"username"`
}

// Project is the API-facing project shape.
type Project struct {
	ID             string  `json:"id"`
	Name           *string `json:"name"`
	Status         string  `json:"status"`
	CustomDomain   *string `json:"custom_domain"`
	IsBackground   bool    `json:"is_background"`
	IsStaged       bool    `json:"is_staged"`
	NodeID         *string `json:"node_id"`
	AutoStop       bool    `json:"auto_stop_enabled"`
	ServiceSummary *string `json:"service_summary"`
}

// DeployResult is returned by single-image and compose deploys.
type DeployResult struct {
	Status    string  `json:"status"`
	ProjectID string  `json:"project_id"`
	URL       *string `json:"url"`
	Message   string  `json:"message"`
}

// APIError is a non-2xx LiteBin API response.
type APIError struct {
	StatusCode int
	Message    string
	Body       string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("LiteBin API %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("LiteBin API %d", e.StatusCode)
}

// New builds a client. The base may omit the scheme; https is assumed.
func New(base, token string, insecure bool) (*Client, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil, errors.New("LiteBin server URL is required")
	}
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid LiteBin server URL %q", base)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported LiteBin server scheme %q", u.Scheme)
	}
	base = strings.TrimRight(u.String(), "/")
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 - explicit opt-in
	}
	return &Client{
		BaseURL: base,
		Token:   strings.TrimSpace(token),
		HTTP:    &http.Client{Timeout: 30 * time.Second, Transport: tr},
	}, nil
}

func (c *Client) request(ctx context.Context, method, path string, body io.Reader, contentType string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "litebenchy")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &payload)
		return nil, &APIError{StatusCode: resp.StatusCode, Message: payload.Error, Body: string(b)}
	}
	return b, nil
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	b, err := c.request(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// Meta fetches platform metadata.
func (c *Client) Meta(ctx context.Context) (Meta, error) {
	var m Meta
	err := c.getJSON(ctx, "/meta", &m)
	return m, err
}

// Whoami fetches the active credential.
func (c *Client) Whoami(ctx context.Context) (Whoami, error) {
	var w Whoami
	err := c.getJSON(ctx, "/whoami", &w)
	return w, err
}

// Validate checks that the server answers and the token is valid.
func (c *Client) Validate(ctx context.Context) (Meta, Whoami, error) {
	if c.Token == "" {
		return Meta{}, Whoami{}, errors.New("admin token is required")
	}
	meta, err := c.Meta(ctx)
	if err != nil {
		return Meta{}, Whoami{}, err
	}
	who, err := c.Whoami(ctx)
	if err != nil {
		return Meta{}, Whoami{}, err
	}
	if who.Kind != "token" {
		return meta, who, errors.New("this credential is a session, not a deploy token")
	}
	return meta, who, nil
}

// PairingStart is the response from POST /auth/device/start.
type PairingStart struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int64  `json:"expires_in"`
	Interval        int64  `json:"interval"`
}

// ApprovalURL is the browser URL a logged-in human opens to approve the
// device. The CLI uses the same /connect?code=... path.
func (p PairingStart) ApprovalURL(server string) string {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	path := strings.TrimSpace(p.VerificationURL)
	if path == "" {
		path = "/connect"
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path + "?code=" + url.QueryEscape(p.UserCode)
	}
	return server + "/" + strings.TrimLeft(path, "/") + "?code=" + url.QueryEscape(p.UserCode)
}

// PairingPoll is one POST /auth/device/token result.
type PairingPoll struct {
	Status    string  `json:"status"`
	Token     string  `json:"token"`
	Scope     string  `json:"scope"`
	ProjectID *string `json:"project_id"`
}

// StartPairing begins the device flow. scope is a suggestion; the approver
// chooses the final scope in the dashboard.
func (c *Client) StartPairing(ctx context.Context, clientName, scope string) (PairingStart, error) {
	body, _ := json.Marshal(map[string]any{"client_name": clientName, "scope": scope})
	b, err := c.request(ctx, http.MethodPost, "/auth/device/start", bytes.NewReader(body), "application/json")
	if err != nil {
		return PairingStart{}, err
	}
	var out PairingStart
	if err := json.Unmarshal(b, &out); err != nil {
		return PairingStart{}, fmt.Errorf("parse pairing start: %w", err)
	}
	if out.DeviceCode == "" || out.UserCode == "" {
		return PairingStart{}, errors.New("pairing start response is missing codes")
	}
	return out, nil
}

// PollPairing checks one pairing request. Transient errors are the caller's to
// retry; "pending", "ok", "denied", and "expired" are normal statuses.
func (c *Client) PollPairing(ctx context.Context, deviceCode string) (PairingPoll, error) {
	body, _ := json.Marshal(map[string]any{"device_code": deviceCode})
	b, err := c.request(ctx, http.MethodPost, "/auth/device/token", bytes.NewReader(body), "application/json")
	if err != nil {
		return PairingPoll{}, err
	}
	var out PairingPoll
	if err := json.Unmarshal(b, &out); err != nil {
		return PairingPoll{}, fmt.Errorf("parse pairing poll: %w", err)
	}
	return out, nil
}

// Scope returns the token scope.
func (w Whoami) ScopeValue() string {
	if w.Scope == nil {
		return ""
	}
	return *w.Scope
}

// HasAdmin reports whether the token can delete projects and volumes.
func (w Whoami) HasAdmin() bool { return w.ScopeValue() == "admin" }

// ListProjects lists all projects.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var out []Project
	if err := c.getJSON(ctx, "/projects", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetProject fetches one project, falling back to the list for token clients.
func (c *Client) GetProject(ctx context.Context, id string) (Project, error) {
	var p Project
	err := c.getJSON(ctx, "/projects/"+url.PathEscape(id), &p)
	if err == nil {
		return p, nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
		list, listErr := c.ListProjects(ctx)
		if listErr != nil {
			return Project{}, err
		}
		for _, q := range list {
			if q.ID == id {
				return q, nil
			}
		}
	}
	return Project{}, err
}

// DeployImage deploys a registry image without building. Resource limits are
// set to 0 (LiteBin's "unlimited"), so a benchmark is not capped below the
// node's full capacity.
func (c *Client) DeployImage(ctx context.Context, projectID, image string, port int) (DeployResult, error) {
	body, _ := json.Marshal(map[string]any{
		"project_id":        projectID,
		"image":             image,
		"port":              port,
		"auto_stop_enabled": false,
		"memory_limit_mb":   0,
		"cpu_limit":         0,
	})
	b, err := c.request(ctx, http.MethodPost, "/deploy", bytes.NewReader(body), "application/json")
	if err != nil {
		return DeployResult{}, err
	}
	var out DeployResult
	_ = json.Unmarshal(b, &out)
	if out.ProjectID == "" {
		out.ProjectID = projectID
	}
	return out, nil
}

// DeployCompose deploys a multi-service compose project. Form-level limits are
// set to 0 (LiteBin's "unlimited") so the benchmark is not capped below the
// node's full capacity; compose-level limits still win when present.
func (c *Client) DeployCompose(ctx context.Context, projectID, compose string) (DeployResult, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("project_id", projectID)
	_ = mw.WriteField("auto_stop_enabled", "false")
	_ = mw.WriteField("strip_host_ports", "true")
	_ = mw.WriteField("memory_limit_mb", "0")
	_ = mw.WriteField("cpu_limit", "0")
	fw, err := mw.CreateFormFile("compose", "docker-compose.yml")
	if err != nil {
		return DeployResult{}, err
	}
	if _, err := fw.Write([]byte(compose)); err != nil {
		return DeployResult{}, err
	}
	if err := mw.Close(); err != nil {
		return DeployResult{}, err
	}
	b, err := c.request(ctx, http.MethodPost, "/deploy/compose", &body, mw.FormDataContentType())
	if err != nil {
		return DeployResult{}, err
	}
	var out DeployResult
	_ = json.Unmarshal(b, &out)
	if out.ProjectID == "" {
		out.ProjectID = projectID
	}
	return out, nil
}

// DeleteProject removes a project, its containers, and its volumes.
func (c *Client) DeleteProject(ctx context.Context, id string) error {
	_, err := c.request(ctx, http.MethodDelete, "/projects/"+url.PathEscape(id), nil, "")
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

// WaitRunning waits until a project is running, failed, or the context ends.
func (c *Client) WaitRunning(ctx context.Context, id string, timeout time.Duration) (Project, error) {
	deadline := time.Now().Add(timeout)
	var last Project
	for {
		p, err := c.GetProject(ctx, id)
		if err == nil {
			last = p
			switch p.Status {
			case "running", "completed":
				return p, nil
			case "error", "failed":
				return p, fmt.Errorf("project %s entered %s", id, p.Status)
			}
		}
		if time.Now().After(deadline) {
			if err != nil {
				return last, fmt.Errorf("waiting for %s: %w", id, err)
			}
			return last, fmt.Errorf("timed out waiting for project %s (last status %q)", id, last.Status)
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// URL computes the managed URL for a project.
func (c *Client) URL(meta Meta, p Project) string { return ProjectURL(meta, p) }

// ProjectURL computes the public URL for a project without needing a client.
func ProjectURL(meta Meta, p Project) string {
	if p.CustomDomain != nil && *p.CustomDomain != "" {
		d := strings.TrimSpace(*p.CustomDomain)
		if !strings.Contains(d, "://") {
			return "https://" + d
		}
		return d
	}
	domain := strings.TrimSpace(meta.Domain)
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	domain = strings.TrimSuffix(domain, "/")
	return "https://" + p.ID + "." + domain
}
