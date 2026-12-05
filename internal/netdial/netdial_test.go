package netdial

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDefaultRouteInterface(t *testing.T) {
	iface := DefaultRouteInterface()
	if iface == "" {
		t.Skip("no default route")
	}
	if strings.ContainsAny(iface, " \t\n") {
		t.Fatalf("unexpected interface name %q", iface)
	}
}

func TestBindDialerLoopback(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("SO_BINDTODEVICE to lo requires root")
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer ts.Close()
	c := NewClient(Options{BindInterface: "lo", Timeout: 5e9})
	resp, err := c.Get(ts.URL)
	if err != nil {
		t.Fatalf("bound request via lo: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" {
		t.Fatalf("body = %q", body)
	}
}

func TestBindDialerUnknownInterface(t *testing.T) {
	dial := BindDialer("doesnotexist0")
	_, err := dial(context.Background(), "tcp", "127.0.0.1:1")
	if err == nil {
		t.Fatal("expected dial error for unknown interface")
	}
}

func TestProxyClient(t *testing.T) {
	if _, err := ProxyClient("://bad", 0); err == nil {
		t.Fatal("expected error for invalid proxy url")
	}
	if _, err := ProxyClient("socks5://", 0); err == nil {
		t.Fatal("expected error for proxy url without host")
	}
	c, err := ProxyClient("socks5://127.0.0.1:1080", 0)
	if err != nil {
		t.Fatalf("valid proxy: %v", err)
	}
	if c.Transport == nil {
		t.Fatal("transport not built")
	}
}
