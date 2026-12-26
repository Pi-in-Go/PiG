package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DefaultTailscaleSocketPath is the standard Unix domain socket for external tailscaled LocalAPI.
const DefaultTailscaleSocketPath = "/var/run/tailscale/tailscaled.sock"

// TailscaleStatus is the subset of tailscaled /localapi/v0/status needed by PiG Roam.
type TailscaleStatus struct {
	BackendState   string   `json:"BackendState"`
	DNSName        string   `json:"DNSName"`
	MagicDNSSuffix string   `json:"MagicDNSSuffix"`
	TailscaleIPs   []string `json:"TailscaleIPs"`
	ControlURL     string   `json:"ControlURL,omitempty"`
}

// TailscaleWhoIs is the verified peer identity returned by /localapi/v0/whois.
type TailscaleWhoIs struct {
	NodeID      int64  `json:"NodeID"`
	NodeName    string `json:"NodeName"`
	LoginName   string `json:"LoginName"`
	DisplayName string `json:"DisplayName"`
}

// TailscaleClient is a lightweight pure-Go IPC client for an external tailscaled daemon's
// LocalAPI. It avoids embedding tailscale.com/tsnet (+15-25 MiB) in the default binary.
type TailscaleClient struct {
	httpClient *http.Client
	baseURL    string
	controlURL string
}

// NewTailscaleSocketClient connects to tailscaled LocalAPI over a Unix domain socket.
func NewTailscaleSocketClient(socketPath, controlURL string) *TailscaleClient {
	if strings.TrimSpace(socketPath) == "" {
		socketPath = DefaultTailscaleSocketPath
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	return &TailscaleClient{
		httpClient: &http.Client{Transport: tr, Timeout: 10 * time.Second},
		baseURL:    "http://local-tailscaled.sock",
		controlURL: strings.TrimSpace(controlURL),
	}
}

// NewTailscaleHTTPClient creates a TailscaleClient against a custom baseURL and http.Client
// (useful for testing or TCP LocalAPI proxies).
func NewTailscaleHTTPClient(baseURL, controlURL string, client *http.Client) *TailscaleClient {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &TailscaleClient{
		httpClient: client,
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		controlURL: strings.TrimSpace(controlURL),
	}
}

// ControlURL returns the configured self-hosted Headscale (or Tailscale) control URL metadata.
func (c *TailscaleClient) ControlURL() string {
	return c.controlURL
}

// Status queries tailscaled /localapi/v0/status.
func (c *TailscaleClient) Status(ctx context.Context) (*TailscaleStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/localapi/v0/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tailscaled status request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("tailscaled status returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var raw struct {
		BackendState   string `json:"BackendState"`
		MagicDNSSuffix string `json:"MagicDNSSuffix"`
		ControlURL     string `json:"ControlURL"`
		Self           *struct {
			DNSName      string   `json:"DNSName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
		DNSName      string   `json:"DNSName"`
		TailscaleIPs []string `json:"TailscaleIPs"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode tailscaled status: %w", err)
	}

	st := &TailscaleStatus{
		BackendState:   raw.BackendState,
		MagicDNSSuffix: raw.MagicDNSSuffix,
		DNSName:        strings.TrimSuffix(raw.DNSName, "."),
		TailscaleIPs:   raw.TailscaleIPs,
		ControlURL:     raw.ControlURL,
	}
	if raw.Self != nil {
		if raw.Self.DNSName != "" {
			st.DNSName = strings.TrimSuffix(raw.Self.DNSName, ".")
		}
		if len(raw.Self.TailscaleIPs) > 0 {
			st.TailscaleIPs = raw.Self.TailscaleIPs
		}
	}
	if st.ControlURL == "" {
		st.ControlURL = c.controlURL
	}
	return st, nil
}

// WhoIs queries tailscaled /localapi/v0/whois?addr=<remoteAddr> to authenticate a peer.
func (c *TailscaleClient) WhoIs(ctx context.Context, remoteAddr string) (*TailscaleWhoIs, error) {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return nil, errors.New("remoteAddr must not be empty")
	}
	endpoint := c.baseURL + "/localapi/v0/whois?addr=" + url.QueryEscape(addr)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tailscaled whois request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("tailscaled whois returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var raw struct {
		Node *struct {
			ID   int64  `json:"ID"`
			Name string `json:"Name"`
		} `json:"Node"`
		UserProfile *struct {
			LoginName   string `json:"LoginName"`
			DisplayName string `json:"DisplayName"`
		} `json:"UserProfile"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode tailscaled whois: %w", err)
	}
	if raw.UserProfile == nil || strings.TrimSpace(raw.UserProfile.LoginName) == "" {
		return nil, errors.New("tailscaled whois returned no user login")
	}

	out := &TailscaleWhoIs{
		LoginName:   strings.TrimSpace(raw.UserProfile.LoginName),
		DisplayName: strings.TrimSpace(raw.UserProfile.DisplayName),
	}
	if raw.Node != nil {
		out.NodeID = raw.Node.ID
		out.NodeName = strings.TrimSuffix(strings.TrimSpace(raw.Node.Name), ".")
	}
	return out, nil
}

// TailscaleBackend bridges an external tailscaled (or Headscale-managed) node
// into Roam's LoopbackBridge with WhoIs identity verification.
type TailscaleBackend struct {
	mu         sync.RWMutex
	client     *TailscaleClient
	bridge     *LoopbackBridge
	controlURL string
	status     Status
	revoked    map[string]struct{}
}

// NewTailscaleBackend creates a TailscaleBackend using the supplied LocalAPI client
// (or a default Unix socket client when client is nil).
func NewTailscaleBackend(client *TailscaleClient) *TailscaleBackend {
	return &TailscaleBackend{
		client:  client,
		status:  Status{Kind: StatusOff, RelayKind: PublicAddressKindRelay},
		revoked: make(map[string]struct{}),
	}
}

// Kind implements Backend.
func (b *TailscaleBackend) Kind() BackendKind { return BackendTSNet }

// Start validates lane policy (including Headscale control_url requirements in Secure Micro),
// queries tailscaled LocalAPI status, and publishes the MagicDNS origin.
func (b *TailscaleBackend) Start(ctx context.Context, cfg BackendConfig, bridge *LoopbackBridge) error {
	policy := cfg.EffectivePolicy()
	if err := policy.ValidateBackend(BackendTSNet, cfg); err != nil {
		return err
	}
	if err := ValidateRemoteAuth(cfg.AuthEnabled, cfg.HasOwner); err != nil {
		return err
	}
	if bridge == nil {
		return ErrBridgeRequired
	}

	b.mu.Lock()
	client := b.client
	if client == nil {
		client = NewTailscaleSocketClient(cfg.TailscaleSocketPath, cfg.ControlURL)
		b.client = client
	}
	b.bridge = bridge
	b.controlURL = strings.TrimSpace(cfg.ControlURL)
	b.status = Status{Kind: StatusConnecting, RelayKind: PublicAddressKindRelay}
	b.mu.Unlock()

	tsStatus, err := client.Status(ctx)
	if err != nil {
		b.mu.Lock()
		b.status = Status{
			Kind:      StatusOffline,
			RelayKind: PublicAddressKindRelay,
			Problem:   err.Error(),
		}
		b.mu.Unlock()
		return err
	}
	if tsStatus.BackendState != "" && tsStatus.BackendState != "Running" {
		err := fmt.Errorf("tailscaled backend state is %q (expected Running)", tsStatus.BackendState)
		b.mu.Lock()
		b.status = Status{
			Kind:      StatusOffline,
			RelayKind: PublicAddressKindRelay,
			Problem:   err.Error(),
		}
		b.mu.Unlock()
		return err
	}

	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(tsStatus.DNSName), "."))
	if host == "" && len(tsStatus.TailscaleIPs) > 0 {
		host = tsStatus.TailscaleIPs[0]
	}
	if host == "" {
		err := errors.New("tailscaled status returned no DNSName or TailscaleIP")
		b.mu.Lock()
		b.status = Status{
			Kind:      StatusOffline,
			RelayKind: PublicAddressKindRelay,
			Problem:   err.Error(),
		}
		b.mu.Unlock()
		return err
	}

	b.mu.Lock()
	b.status = Status{
		Kind:         StatusOnline,
		PublicURL:    "https://" + host,
		RelayKind:    PublicAddressKindRelay,
		AllowedHosts: []string{host},
	}
	b.mu.Unlock()
	return nil
}

// Stop transitions the Tailscale backend to StatusOff.
func (b *TailscaleBackend) Stop(_ context.Context) error {
	b.mu.Lock()
	b.status = Status{Kind: StatusOff, RelayKind: PublicAddressKindRelay}
	b.mu.Unlock()
	return nil
}

// Status returns the current Tailscale backend status.
func (b *TailscaleBackend) Status() Status {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st := b.status
	st.AllowedHosts = append([]string(nil), st.AllowedHosts...)
	return st
}

// ControlURL returns the configured Headscale/Tailscale control URL metadata.
func (b *TailscaleBackend) ControlURL() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.controlURL
}

// ServeHTTP authenticates r via tailscaled WhoIs, enforces revocation, and forwards
// through the LoopbackBridge.
func (b *TailscaleBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.RLock()
	client := b.client
	bridge := b.bridge
	origin := b.status.PublicURL
	online := b.status.Kind == StatusOnline
	b.mu.RUnlock()

	if !online || client == nil || bridge == nil {
		http.Error(w, "tailscale backend is not online", http.StatusServiceUnavailable)
		return
	}

	who, err := client.WhoIs(r.Context(), r.RemoteAddr)
	if err != nil {
		http.Error(w, "tailscale peer authentication failed", http.StatusUnauthorized)
		return
	}

	b.mu.RLock()
	_, isRevoked := b.revoked[who.LoginName]
	b.mu.RUnlock()
	if isRevoked {
		http.Error(w, "tailscale peer revoked", http.StatusForbidden)
		return
	}

	bridge.Forward(w, r, VerifiedIdentity{
		Provider: string(BackendTSNet),
		Subject:  who.LoginName,
		RoleHint: "peer",
		Origin:   origin,
	})
}

// Pair returns the Tailscale MagicDNS origin for sharing within the tailnet.
func (b *TailscaleBackend) Pair(_ context.Context, opts PairOptions) (PairArtifact, error) {
	b.mu.RLock()
	st := b.status
	b.mu.RUnlock()

	if st.Kind != StatusOnline || st.PublicURL == "" {
		return PairArtifact{}, errors.New("tailscale backend is not online")
	}
	role := strings.TrimSpace(opts.RoleHint)
	if role == "" {
		role = "peer"
	}
	return PairArtifact{
		Provider: string(BackendTSNet),
		URL:      st.PublicURL,
		RoleHint: role,
	}, nil
}

// Revoke immediately blocks subject from passing WhoIs admission.
func (b *TailscaleBackend) Revoke(_ context.Context, subject string) error {
	sub := strings.TrimSpace(subject)
	if sub == "" {
		return errors.New("subject must not be empty")
	}
	b.mu.Lock()
	b.revoked[sub] = struct{}{}
	b.mu.Unlock()
	return nil
}
