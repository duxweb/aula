package aula

import (
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestValidatePublicURLAndBlockedIPs(t *testing.T) {
	blocked := []string{
		"file:///etc/passwd",
		"ftp://example.com/file.txt",
		"http://localhost/admin",
		"http://sub.localhost./admin",
		"http://127.0.0.1:8080/",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/",
		"http://100.64.0.1/",
		"http://172.16.0.1/",
		"http://192.168.1.1/",
		"http://198.18.0.1/",
		"http://[::1]/",
		"http://[fc00::1]/",
		"http://[fe80::1]/",
		"http://service.internal/api",
		"http://printer.local/",
	}
	for _, raw := range blocked {
		if _, err := ValidatePublicURL(raw); err == nil {
			t.Errorf("expected %q to be blocked", raw)
		}
	}

	allowed := []string{
		"https://example.com/docs",
		"http://93.184.216.34/index.html",
	}
	for _, raw := range allowed {
		if _, err := ValidatePublicURL(raw); err != nil {
			t.Errorf("expected %q to be allowed, got %v", raw, err)
		}
	}

	if !IsBlockedIP(netip.MustParseAddr("::ffff:127.0.0.1")) {
		t.Error("expected IPv4-mapped loopback IPv6 to be blocked")
	}
	if IsBlockedIP(netip.MustParseAddr("1.1.1.1")) {
		t.Error("expected public IP 1.1.1.1 to be allowed")
	}
}

func TestSafeHTTPClientSingletonAndHeaderStripping(t *testing.T) {
	c1 := NewSafeHTTPClient(10*time.Second, 3)
	c2 := SafeHTTPClient()
	if c1.Transport != c2.Transport {
		t.Fatal("expected NewSafeHTTPClient and SafeHTTPClient to share singleton SafeHTTPTransport")
	}
	h := http.Header{
		"Authorization": []string{"Bearer secret"},
		"Cookie":        []string{"sid=1"},
		"X-Api-Key":     []string{"key"},
		"Accept":        []string{"application/json"},
	}
	StripSensitiveHeaders(h)
	for _, k := range []string{"Authorization", "Cookie", "X-Api-Key"} {
		if h.Get(k) != "" {
			t.Errorf("expected sensitive header %q to be stripped", k)
		}
	}
	if h.Get("Accept") != "application/json" {
		t.Error("expected non-sensitive header Accept to remain")
	}
}
