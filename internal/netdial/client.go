package netdial

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

const defaultTimeout = 30 * time.Second

// Options configure NewClient.
type Options struct {
	// BindInterface, when non-empty, binds all dials to this interface.
	BindInterface string
	// Timeout bounds the whole request; zero means 30s.
	Timeout time.Duration
}

// NewClient returns an HTTP client. With BindInterface set its dials bypass
// the tunnel by binding to the physical interface.
func NewClient(o Options) *http.Client {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	tr := &http.Transport{}
	if o.BindInterface != "" {
		tr.DialContext = BindDialer(o.BindInterface)
	} else {
		d := &net.Dialer{Timeout: timeout}
		tr.DialContext = d.DialContext
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

// ProxyClient returns an HTTP client that sends all requests through proxyURL
// (socks5, socks5h, http and https are supported by net/http).
func ProxyClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("netdial: invalid proxy url: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, errors.New("netdial: invalid proxy url: missing scheme or host")
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	tr := &http.Transport{Proxy: http.ProxyURL(u)}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}
