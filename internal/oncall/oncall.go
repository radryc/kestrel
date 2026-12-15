// Package oncall resolves the currently active on-call principal from an
// external on-call provider such as FCB (fcm-bridge) or Doctor.
package oncall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/radryc/kestrel/internal/domain"
)

const maxStatusBodyBytes = 256 << 10

// Client fetches on-call status from an HTTP JSON endpoint.
type Client struct {
	URL        string
	Token      string
	HTTPClient *http.Client
}

// New normalizes the status URL. A bare base URL defaults to /api/status,
// which matches the FCB On-Call Console API.
func New(rawURL, token string, client *http.Client) (*Client, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return nil, errors.New("oncall: URL is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("oncall: invalid URL %q", raw)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("oncall: unsupported URL scheme %q", parsed.Scheme)
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/api/status"
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{URL: parsed.String(), Token: strings.TrimSpace(token), HTTPClient: client}, nil
}

// CurrentOnCall fetches and parses the active on-call principal.
func (c *Client) CurrentOnCall(ctx context.Context) (domain.OnCallInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return domain.OnCallInfo{}, fmt.Errorf("oncall: request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("X-Admin-Token", c.Token)
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return domain.OnCallInfo{}, fmt.Errorf("oncall: request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return domain.OnCallInfo{}, fmt.Errorf("oncall: provider returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStatusBodyBytes))
	if err != nil {
		return domain.OnCallInfo{}, fmt.Errorf("oncall: read response: %w", err)
	}
	return parseStatus(body)
}

type providerDevice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Owner   string `json:"owner"`
	OwnerID string `json:"ownerId"`
}

func (d providerDevice) principal() string {
	for _, candidate := range []string{d.Owner, d.OwnerID, d.Name, d.ID} {
		if v := strings.TrimSpace(candidate); v != "" {
			return v
		}
	}
	return ""
}

type shiftInfo struct {
	Device providerDevice `json:"device"`
}

type statusPayload struct {
	Status struct {
		ActiveDevices []providerDevice `json:"activeDevices"`
		CurrentShift  *shiftInfo       `json:"currentShift"`
		Source        string           `json:"source"`
		User          string           `json:"user"`
	} `json:"status"`
	// Direct FCB-like status payloads (without the status wrapper).
	ActiveDevices []providerDevice `json:"activeDevices"`
	CurrentShift  *shiftInfo       `json:"currentShift"`
	Source        string           `json:"source"`
	// Doctor oncall resolution payload: {"user":"alice","source":"schedule"}.
	User      string `json:"user"`
	Assignee  string `json:"assignee"`
	Principal string `json:"principal"`
	Owner     string `json:"owner"`
}

func parseStatus(body []byte) (domain.OnCallInfo, error) {
	var payload statusPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return domain.OnCallInfo{}, fmt.Errorf("oncall: decode status: %w", err)
	}

	if info, ok := infoFromDevices(payload.Status.ActiveDevices, payload.Status.CurrentShift, payload.Status.Source); ok {
		return info, nil
	}
	if info, ok := infoFromDevices(payload.ActiveDevices, payload.CurrentShift, payload.Source); ok {
		return info, nil
	}
	for _, candidate := range []struct {
		value  string
		source string
	}{
		{payload.Status.User, payload.Status.Source},
		{payload.User, payload.Source},
		{payload.Assignee, payload.Source},
		{payload.Principal, payload.Source},
		{payload.Owner, payload.Source},
	} {
		if v := strings.TrimSpace(candidate.value); v != "" {
			source := strings.TrimSpace(candidate.source)
			if source == "" {
				source = "provider"
			}
			return domain.OnCallInfo{Assignee: v, Source: source}, nil
		}
	}
	return domain.OnCallInfo{}, errors.New("oncall: provider returned no current on-caller")
}

func infoFromDevices(active []providerDevice, shift *shiftInfo, source string) (domain.OnCallInfo, bool) {
	for _, d := range active {
		if principal := d.principal(); principal != "" {
			if source == "" {
				source = "active-device"
			}
			return domain.OnCallInfo{Assignee: principal, Source: source}, true
		}
	}
	if shift != nil {
		if principal := shift.Device.principal(); principal != "" {
			if source == "" {
				source = "shift"
			}
			return domain.OnCallInfo{Assignee: principal, Source: source}, true
		}
	}
	return domain.OnCallInfo{}, false
}
