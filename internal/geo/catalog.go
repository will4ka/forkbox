// Package geo holds the embedded geo catalog (countries and service
// categories) and the downloader of sing-box SRS rule-sets.
package geo

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

//go:embed catalog.json
var catalogJSON []byte

// Kind tells what a catalog item matches.
type Kind string

const (
	// KindDomains matches domains.
	KindDomains Kind = "domains"
	// KindIPs matches destination IP addresses.
	KindIPs Kind = "ips"
)

// Item is one downloadable rule-set in the catalog.
type Item struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Kind   Kind   `json:"kind"`
	Source string `json:"source"` // "geosite" | "geoip" | "tld"
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
	TLD    string `json:"tld,omitempty"`
	Approx bool   `json:"approx,omitempty"`
}

// Country is a country entry: domains and IPs rule-sets.
type Country struct {
	Code    string `json:"code"`
	Title   string `json:"title"`
	TitleEn string `json:"title_en"`
	TLD     string `json:"tld"`
	Domains Item   `json:"domains"`
	IPs     Item   `json:"ips"`
}

// Category is a service/block category. Group is "block" or "services".
type Category struct {
	Item
	Title string `json:"title"`
	Group string `json:"group"`
}

// Catalog is the embedded list of countries and categories.
type Catalog struct {
	Countries  []Country  `json:"countries"`
	Categories []Category `json:"categories"`

	once  sync.Once
	items map[string]Item
}

// Load parses the embedded catalog.
func Load() (*Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(catalogJSON, &c); err != nil {
		return nil, fmt.Errorf("geo: parse catalog: %w", err)
	}
	if len(c.Countries) == 0 {
		return nil, fmt.Errorf("geo: catalog has no countries")
	}
	c.index()
	return &c, nil
}

func (c *Catalog) index() {
	c.once.Do(func() {
		c.items = make(map[string]Item, len(c.Countries)*2+len(c.Categories))
		for _, co := range c.Countries {
			c.items[co.Domains.ID] = co.Domains
			c.items[co.IPs.ID] = co.IPs
		}
		for _, cat := range c.Categories {
			it := cat.Item
			if it.Title == "" {
				it.Title = cat.Title
			}
			c.items[cat.ID] = it
		}
	})
}

// Item returns the catalog item with the given id.
func (c *Catalog) Item(id string) (Item, bool) {
	if c == nil {
		return Item{}, false
	}
	c.index()
	it, ok := c.items[id]
	return it, ok
}

// Country returns the country entry for a two-letter code (case-insensitive).
func (c *Catalog) Country(code string) (Country, bool) {
	if c == nil {
		return Country{}, false
	}
	code = strings.ToLower(strings.TrimSpace(code))
	for _, co := range c.Countries {
		if co.Code == code {
			return co, true
		}
	}
	return Country{}, false
}

// TLDFor returns the country-code TLD (without a dot) of a country.
func (c *Catalog) TLDFor(code string) (string, error) {
	co, ok := c.Country(code)
	if !ok {
		return "", fmt.Errorf("geo: unknown country %q", code)
	}
	if co.TLD == "" {
		return "", fmt.Errorf("geo: country %q has no TLD", code)
	}
	return co.TLD, nil
}

// URL returns the download URL of an item.
func (c *Catalog) URL(id string) (string, bool) {
	it, ok := c.Item(id)
	if !ok || it.URL == "" {
		return "", false
	}
	return it.URL, true
}
