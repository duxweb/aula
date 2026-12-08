package aula

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestDialValidatedIPsDualStackFallback(t *testing.T) {
	v6 := netip.MustParseAddr("2606:4700:4700::1111")
	v4 := netip.MustParseAddr("1.1.1.1")
	loopback := netip.MustParseAddr("127.0.0.1")

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	// First IP fails, second IP succeeds -> returns second connection.
	var dialed []string
	conn, err := dialValidatedIPs(context.Background(), func(_ context.Context, _ string, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		if len(dialed) == 1 {
			return nil, errors.New("ipv6 unreachable")
		}
		return c1, nil
	}, "tcp", "443", []netip.Addr{v6, v4})
	if err != nil {
		t.Fatalf("dialValidatedIPs err = %v, want nil", err)
	}
	if conn != c1 {
		t.Fatalf("unexpected conn returned")
	}
	if len(dialed) != 2 {
		t.Fatalf("dialed = %v, want 2 attempts", dialed)
	}

	// All IPs fail -> returns last error.
	errFirst := errors.New("first err")
	errSecond := errors.New("second err")
	call := 0
	_, err = dialValidatedIPs(context.Background(), func(_ context.Context, _ string, _ string) (net.Conn, error) {
		call++
		if call == 1 {
			return nil, errFirst
		}
		return nil, errSecond
	}, "tcp", "443", []netip.Addr{v6, v4})
	if !errors.Is(err, errSecond) {
		t.Fatalf("err = %v, want %v", err, errSecond)
	}

	// Any blocked IP in the resolved set rejects before dialing.
	dialCount := 0
	_, err = dialValidatedIPs(context.Background(), func(_ context.Context, _ string, _ string) (net.Conn, error) {
		dialCount++
		return c1, nil
	}, "tcp", "443", []netip.Addr{v4, loopback})
	if err == nil || dialCount != 0 {
		t.Fatalf("expected blocked IP rejection with 0 dials, got err=%v dials=%d", err, dialCount)
	}
}
