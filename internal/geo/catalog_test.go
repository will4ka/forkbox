package geo

import "testing"

func TestLoad(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Countries) == 0 || len(c.Categories) == 0 {
		t.Fatalf("empty catalog: %d countries, %d categories", len(c.Countries), len(c.Categories))
	}
	ru, ok := c.Country("ru")
	if !ok {
		t.Fatal("no ru country")
	}
	if ru.IPs.ID != "geoip-ru" {
		t.Errorf("ru IPs id = %q, want geoip-ru", ru.IPs.ID)
	}
	if ru.Domains.Source != "geosite" || ru.Domains.ID != "geosite-category-ru" {
		t.Errorf("ru domains = %+v", ru.Domains)
	}
	for _, co := range c.Countries {
		if co.IPs.ID == "" || co.IPs.URL == "" {
			t.Errorf("country %q has no IP rule-set", co.Code)
		}
		if co.Title == "" || co.TLD == "" {
			t.Errorf("country %q has no title or tld", co.Code)
		}
		if co.Domains.Source == "tld" && !co.Domains.Approx {
			t.Errorf("country %q: tld domains must be approximate", co.Code)
		}
	}
	seen := map[string]bool{}
	for _, cat := range c.Categories {
		if seen[cat.ID] {
			t.Errorf("duplicate category id %q", cat.ID)
		}
		seen[cat.ID] = true
		if it, ok := c.Item(cat.ID); !ok || it.Title == "" {
			t.Errorf("category %q not indexed", cat.ID)
		}
		if cat.Group != "block" && cat.Group != "services" {
			t.Errorf("category %q bad group %q", cat.ID, cat.Group)
		}
	}
	tld, err := c.TLDFor("ru")
	if err != nil || tld != "ru" {
		t.Errorf("TLDFor(ru) = %q, %v", tld, err)
	}
	if _, err := c.TLDFor("zz"); err == nil {
		t.Error("TLDFor(zz) should fail")
	}
	if _, ok := c.URL("geoip-ru"); !ok {
		t.Error("no URL for geoip-ru")
	}
	if _, ok := c.Item("geosite-telegram"); !ok {
		t.Error("no item geosite-telegram")
	}
}
