package gateway

import (
	"context"

	"encoding/json"
	"fmt"
	"github.com/Aparnap2/agenrail/internal/execution"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// HTTPConnectorConfig configures one allowlisted outbound connector. The
// agent can never influence the URL, host, method, or headers: those come
// only from this config. Arguments become the JSON request body.
type HTTPConnectorConfig struct {
	ID               string
	BaseURL          string // e.g. https://api.example.com (allowlisted origin)
	Method           string // GET | POST | PUT | PATCH | DELETE
	Path             string // fixed path, may not be overridden by args
	AllowedHosts     []string
	MaxResponseBytes int64
	Timeout          time.Duration
	// AllowLoopback permits loopback/private targets (local sandbox tests
	// and explicit dev only). Production configs must leave it false.
	AllowLoopback bool
}

// HTTPConnector is an SSRF-hardened outbound provider connector.
type HTTPConnector struct {
	cfg    HTTPConnectorConfig
	client *http.Client
}

// NewHTTPConnector validates the config and builds the hardened client.
func NewHTTPConnector(cfg HTTPConnectorConfig) (*HTTPConnector, error) {
	if cfg.ID == "" || cfg.BaseURL == "" || cfg.Path == "" {
		return nil, fmt.Errorf("gateway: http connector requires id, base URL and path")
	}
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("gateway: invalid connector base URL %q", cfg.BaseURL)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, fmt.Errorf("gateway: connector scheme %q not allowed", parsed.Scheme)
	}
	if parsed.Scheme == "http" && !cfg.AllowLoopback {
		return nil, fmt.Errorf("gateway: plain-http connector requires explicit AllowLoopback opt-in")
	}
	method := strings.ToUpper(cfg.Method)
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return nil, fmt.Errorf("gateway: unsupported connector method %q", cfg.Method)
	}
	cfg.Method = method
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = 1 << 20
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if len(cfg.AllowedHosts) == 0 {
		cfg.AllowedHosts = []string{parsed.Hostname()}
	}
	allowed := map[string]bool{}
	for _, host := range cfg.AllowedHosts {
		allowed[strings.ToLower(host)] = true
	}
	dialer := &net.Dialer{Timeout: cfg.Timeout}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if !allowed[strings.ToLower(host)] {
				return nil, fmt.Errorf("gateway: host %q not in connector allowlist", host)
			}
			return dialGuarded(ctx, dialer, network, addr, cfg.AllowLoopback)
		},
		TLSHandshakeTimeout: cfg.Timeout,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("gateway: too many redirects")
			}
			if !allowed[strings.ToLower(req.URL.Hostname())] {
				return fmt.Errorf("gateway: redirect to non-allowlisted host %q", req.URL.Hostname())
			}
			if req.URL.Scheme != "https" && !(req.URL.Scheme == "http" && cfg.AllowLoopback) {
				return fmt.Errorf("gateway: redirect to disallowed scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
	return &HTTPConnector{cfg: cfg, client: client}, nil
}

// dialGuarded resolves addr, rejects non-public IPs (unless loopback opted
// in), and dials a validated IP directly (DNS-rebinding resistant).
func dialGuarded(ctx context.Context, dialer *net.Dialer, network, addr string, allowLoopback bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ipAddr := range ips {
		addrPort, ok := netip.AddrFromSlice(ipAddr.IP)
		if !ok {
			continue
		}
		if !allowLoopback && isBlockedIP(addrPort) {
			continue
		}
		target := net.JoinHostPort(ipAddr.IP.String(), port)
		conn, dialErr := dialer.DialContext(ctx, network, target)
		if dialErr == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("gateway: no allowed IP for host %q", host)
}

func isBlockedIP(ip netip.Addr) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// ID implements execution.Connector.
func (c *HTTPConnector) ID() string { return c.cfg.ID }

// Call implements execution.Connector. Arguments are the JSON body only;
// URL/method/headers are fixed by config. The idempotency key and secret
// (when present) travel as headers to the allowlisted host only.
func (c *HTTPConnector) Call(ctx context.Context, call execution.Call) (execution.Result, error) {
	target := strings.TrimSuffix(c.cfg.BaseURL, "/") + "/" + strings.TrimPrefix(c.cfg.Path, "/")
	var body io.Reader
	if len(call.Args) > 0 {
		raw, err := json.Marshal(call.Args)
		if err != nil {
			return execution.Result{}, &execution.ProviderError{Deterministic: true, Message: "gateway: marshal connector args"}
		}
		body = strings.NewReader(string(raw))
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, c.cfg.Method, target, body)
	if err != nil {
		return execution.Result{}, &execution.ProviderError{Deterministic: true, Message: "gateway: build connector request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", call.IdempotencyKey)
	if call.SecretValue != "" {
		req.Header.Set("Authorization", "Bearer "+call.SecretValue)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		// Transport failures after sending are ambiguous: the provider may
		// have processed the request.
		return execution.Result{}, &execution.ProviderError{Ambiguous: true, Message: "gateway: connector transport failure"}
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxResponseBytes+1))
	if err != nil {
		return execution.Result{}, &execution.ProviderError{Ambiguous: true, Message: "gateway: connector response read failure"}
	}
	if int64(len(raw)) > c.cfg.MaxResponseBytes {
		return execution.Result{}, &execution.ProviderError{Deterministic: true, Message: "gateway: connector response exceeds size bound"}
	}
	text := string(raw)
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		data := map[string]any{}
		if strings.TrimSpace(text) != "" {
			_ = json.Unmarshal(raw, &data)
		}
		if len(data) == 0 && strings.TrimSpace(text) != "" {
			data = map[string]any{"body": text}
		}
		return execution.Result{Summary: fmt.Sprintf("http %d from %s", resp.StatusCode, c.cfg.ID), Data: data}, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return execution.Result{}, &execution.ProviderError{Ambiguous: true, Message: fmt.Sprintf("gateway: connector returned %d (ambiguous)", resp.StatusCode)}
	default:
		return execution.Result{}, &execution.ProviderError{Deterministic: true, Message: fmt.Sprintf("gateway: connector returned %d", resp.StatusCode)}
	}
}

// Status cannot be determined for generic HTTP providers: unknown.
func (c *HTTPConnector) Status(_ context.Context, _ string) (execution.ProviderStatus, error) {
	return execution.ProviderUnknown, nil
}

var _ execution.Connector = (*HTTPConnector)(nil)
