package aula

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	safeHTTPBlockedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT (RFC 6598)
		netip.MustParsePrefix("127.0.0.0/8"),     // Loopback
		netip.MustParsePrefix("169.254.0.0/16"),  // Link-local / cloud metadata
		netip.MustParsePrefix("172.16.0.0/12"),   // Private
		netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
		netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
		netip.MustParsePrefix("192.168.0.0/16"),  // Private
		netip.MustParsePrefix("198.18.0.0/15"),   // Benchmark
		netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
		netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
		netip.MustParsePrefix("224.0.0.0/4"),     // Multicast
		netip.MustParsePrefix("240.0.0.0/4"),     // Reserved / broadcast
		netip.MustParsePrefix("::/128"),          // Unspecified
		netip.MustParsePrefix("::1/128"),         // Loopback
		netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 well-known prefix
		netip.MustParsePrefix("100::/64"),        // Discard-only
		netip.MustParsePrefix("2001:db8::/32"),   // Documentation
		netip.MustParsePrefix("fc00::/7"),        // Unique local
		netip.MustParsePrefix("fe80::/10"),       // Link-local
		netip.MustParsePrefix("ff00::/8"),        // Multicast
	}

	safeHTTPTransportOnce sync.Once
	safeHTTPTransportInst *http.Transport
	safeHTTPClientOnce    sync.Once
	safeHTTPClientInst    *http.Client
)

// IsBlockedIP reports whether addr belongs to a loopback, private, link-local,
// CGNAT, multicast, unspecified, or reserved range that outbound SSRF-safe clients must block.
func IsBlockedIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, prefix := range safeHTTPBlockedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ValidatePublicURL verifies rawURL uses http/https and targets a non-local, non-private host.
func ValidatePublicURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("only http and https URLs are allowed")
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if host == "" {
		return nil, errors.New("url host is required")
	}
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return nil, errors.New("private or local hosts are not allowed")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if IsBlockedIP(addr) {
			return nil, errors.New("private or loopback IP addresses are not allowed")
		}
	}
	return u, nil
}

// SafeHTTPTransport returns the shared singleton SSRF-hardened *http.Transport.
// It resolves DNS once per connection, rejects any blocked IP, and dials the validated IP
// directly to prevent DNS rebinding and avoid per-request Transport/FD leaks.
func SafeHTTPTransport() *http.Transport {
	safeHTTPTransportOnce.Do(func() {
		dialer := &net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		safeHTTPTransportInst = &http.Transport{
			Proxy:                 nil,
			MaxIdleConns:          64,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil {
					return nil, err
				}
				return dialValidatedIPs(ctx, dialer.DialContext, network, port, ips)
			},
		}
	})
	return safeHTTPTransportInst
}

func dialValidatedIPs(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), network, port string, ips []netip.Addr) (net.Conn, error) {
	if len(ips) == 0 {
		return nil, errors.New("host resolved to no IP addresses")
	}
	for _, ip := range ips {
		if IsBlockedIP(ip) {
			return nil, errors.New("target resolved to a blocked private or loopback IP")
		}
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// NewSafeHTTPClient creates an *http.Client backed by the shared SafeHTTPTransport
// with SSRF redirect validation and cross-origin sensitive header stripping.
func NewSafeHTTPClient(timeout time.Duration, maxRedirects int) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if maxRedirects <= 0 {
		maxRedirects = 5
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: SafeHTTPTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if _, err := ValidatePublicURL(req.URL.String()); err != nil {
				return err
			}
			if len(via) > 0 && !sameURLOrigin(via[0].URL, req.URL) {
				StripSensitiveHeaders(req.Header)
			}
			return nil
		},
	}
}

// SafeHTTPClient returns a shared default SSRF-safe *http.Client (15s timeout, max 5 redirects).
func SafeHTTPClient() *http.Client {
	safeHTTPClientOnce.Do(func() {
		safeHTTPClientInst = NewSafeHTTPClient(15*time.Second, 5)
	})
	return safeHTTPClientInst
}

// StripSensitiveHeaders removes auth/credential headers when crossing HTTP origins.
func StripSensitiveHeaders(h http.Header) {
	if h == nil {
		return
	}
	for _, key := range []string{"Authorization", "Cookie", "Proxy-Authorization", "X-Api-Key"} {
		h.Del(key)
	}
}

func sameURLOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
