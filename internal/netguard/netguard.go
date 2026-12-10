package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// ErrBlockedAddress is returned when an outbound connection targets a forbidden IP range.
var ErrBlockedAddress = errors.New("outbound request to blocked address")

// IsLoopbackURL returns true if rawURL is an http/https URL targeting localhost or a loopback IP.
func IsLoopbackURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return ip.Unmap().IsLoopback()
}

// isLinkLocalOrMetadata returns true for cloud-metadata / link-local / unspecified addresses
// (169.254.0.0/16, fe80::/10, 0.0.0.0/8, ::/128).
func isLinkLocalOrMetadata(addr netip.Addr) bool {
	a := addr.Unmap()
	if !a.IsValid() {
		return true
	}
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsUnspecified() || a.IsMulticast() {
		return true
	}
	if a.Is4() {
		b := a.As4()
		// 0.0.0.0/8 and 169.254.0.0/16 (AWS/GCP/Azure IMDS)
		if b[0] == 0 || (b[0] == 169 && b[1] == 254) {
			return true
		}
	}
	return false
}

// isPrivateOrLocal returns true for loopback, private LAN (RFC 1918 / ULA), CGNAT, or link-local IPs.
func isPrivateOrLocal(addr netip.Addr) bool {
	a := addr.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || isLinkLocalOrMetadata(a) {
		return true
	}
	if a.Is4() {
		b := a.As4()
		// 100.64.0.0/10 (CGNAT)
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return true
		}
	}
	return false
}

var (
	sharedSafeTransport = &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return guardedDial(ctx, &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}, network, address, false)
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	sharedPublicTransport = &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return guardedDial(ctx, &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}, network, address, true)
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
)

// SafeHTTPClient returns an http.Client for self-hosted webhooks and alerts backed by a shared
// pooled http.Transport (preventing per-call FD/goroutine leaks):
//   - Disables HTTP redirects to prevent credential/payload forwarding to unexpected hosts.
//   - Blocks cloud-metadata and link-local IP ranges (169.254.0.0/16, fe80::/10).
//   - Preserves localhost and private RFC1918 LAN targets so self-hosted ERPs & local dev work smoothly.
func SafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: sharedSafeTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// PublicHTTPSClient returns a strict http.Client backed by a shared pooled http.Transport
// for downloading untrusted third-party CDN media URLs (e.g. Meta WhatsApp media URLs):
//   - Blocks loopback, private RFC1918/ULA LAN, and link-local/metadata IPs.
//   - Disables HTTP redirects.
func PublicHTTPSClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: sharedPublicTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// IsLoopbackHost returns true if host is "localhost" or a loopback IP address.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	return ip.Unmap().IsLoopback()
}

// SafeDialContext returns a DialContext function that always blocks cloud-metadata/link-local
// addresses (169.254.0.0/16, fe80::/10, 0.0.0.0/8) and, when loopbackOnly is true,
// restricts connections strictly to loopback interfaces.
func SafeDialContext(timeout time.Duration, loopbackOnly bool) func(ctx context.Context, network, address string) (net.Conn, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		return guardedDialWithMode(ctx, dialer, network, address, false, loopbackOnly)
	}
}

func guardedDial(ctx context.Context, dialer *net.Dialer, network, address string, publicOnly bool) (net.Conn, error) {
	return guardedDialWithMode(ctx, dialer, network, address, publicOnly, false)
}

func guardedDialWithMode(ctx context.Context, dialer *net.Dialer, network, address string, publicOnly, loopbackOnly bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w: no IP resolved for %s", ErrBlockedAddress, host)
	}
	var allowed []netip.Addr
	for _, ip := range ips {
		if loopbackOnly {
			if !ip.Unmap().IsLoopback() {
				return nil, fmt.Errorf("%w: compliance.local_only blocks non-loopback address %s", ErrBlockedAddress, ip.String())
			}
		} else if publicOnly {
			if isPrivateOrLocal(ip) {
				return nil, fmt.Errorf("%w: private/local address %s not allowed", ErrBlockedAddress, ip.String())
			}
		} else {
			if isLinkLocalOrMetadata(ip) {
				return nil, fmt.Errorf("%w: link-local/metadata address %s not allowed", ErrBlockedAddress, ip.String())
			}
		}
		allowed = append(allowed, ip)
	}
	var lastErr error
	for _, ip := range allowed {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

// HostMatchesSuffix returns true if host equals a suffix or is a subdomain of it.
func HostMatchesSuffix(host string, allowedSuffixes ...string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	for _, suf := range allowedSuffixes {
		s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suf), "."))
		if s == "" {
			continue
		}
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}
