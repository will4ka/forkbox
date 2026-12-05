package profile

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Canonical returns the normalized profile as deterministic JSON, suitable for
// hashing into a build revision.
func Canonical(p *Profile) ([]byte, error) {
	c, err := clone(p)
	if err != nil {
		return nil, err
	}
	Normalize(c)
	data, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("profile: canonical: %w", err)
	}
	return data, nil
}

// Redacted returns a deep copy safe to show in API responses and logs: node and
// subscription URLs keep only scheme, host and a trailing placeholder, and
// credential-bearing DNS header values become "***".
func Redacted(p *Profile) *Profile {
	c, err := clone(p)
	if err != nil {
		return &Profile{Version: p.Version, Name: p.Name}
	}
	for i := range c.Nodes {
		c.Nodes[i].URI = redactURI(c.Nodes[i].URI)
	}
	for i := range c.Subscriptions {
		c.Subscriptions[i].URL = redactURI(c.Subscriptions[i].URL)
	}
	for i := range c.DNS.Servers {
		for k := range c.DNS.Servers[i].Headers {
			if sensitiveHeader(k) {
				c.DNS.Servers[i].Headers[k] = "***"
			}
		}
	}
	return c
}

func clone(p *Profile) (*Profile, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("profile: clone: %w", err)
	}
	var out Profile
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("profile: clone: %w", err)
	}
	return &out, nil
}

func redactURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return "redacted"
	}
	host := u.Hostname()
	if port := u.Port(); port != "" {
		host = net.JoinHostPort(host, port)
	}
	return u.Scheme + "://" + host + "/…"
}

func sensitiveHeader(key string) bool {
	k := strings.ToLower(key)
	for _, part := range []string{"authorization", "token", "key", "secret"} {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}
