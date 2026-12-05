package profile

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"forklient/internal/routing"
)

var nameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

var (
	validModes = map[Mode]bool{ModeTUN: true, ModeProxy: true}
	validLogs  = map[string]bool{
		"": true, "trace": true, "debug": true, "info": true,
		"warn": true, "error": true, "fatal": true, "panic": true,
	}
	validDNSTypes = map[string]bool{
		"udp": true, "tcp": true, "https": true, "tls": true, "quic": true,
		"h3": true, "local": true, "fakeip": true, "hosts": true, "dhcp": true,
	}
	validStrategies = map[Strategy]bool{
		Fastest: true, RoundRobin: true, Sticky: true, Failover: true,
	}
	validFolds    = map[string]bool{"": true, "group": true}
	validGeoKinds = map[string]bool{"domains": true, "ips": true}
)

// ValidateName reports whether name is a valid profile or subscription id.
func ValidateName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("invalid name %q: must match %s", name, nameRe)
	}
	return nil
}

// Validate checks the schema rules this build can verify without a core and
// joins all violations into one error.
func Validate(p *Profile) error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if p.Version != SchemaVersion {
		add("version: unsupported profile version %d", p.Version)
	}
	if err := ValidateName(p.Name); err != nil {
		add("name: %v", err)
	}
	if p.Core == "" {
		add("core: must not be empty")
	}
	if !validModes[p.Engine.Mode] {
		add("engine.mode: unknown mode %q", p.Engine.Mode)
	}
	if !validLogs[p.Engine.LogLevel] {
		add("engine.log_level: unknown level %q", p.Engine.LogLevel)
	}
	if p.Engine.Mode == ModeTUN && !p.Inbounds.TUN.Enabled {
		add("engine.mode: tun mode requires the tun inbound")
	}
	if p.Engine.Mode == ModeProxy && p.Inbounds.TUN.Enabled {
		add("engine.mode: proxy mode must not enable tun")
	}
	if p.Engine.Mode == ModeProxy &&
		!p.Inbounds.Mixed.Enabled && !p.Inbounds.HTTP.Enabled && !p.Inbounds.Socks.Enabled {
		add("engine.mode: proxy mode requires one of mixed, http, socks")
	}

	ports := map[int]string{}
	for _, in := range []struct {
		name string
		in   PortInbound
	}{
		{"inbounds.mixed", p.Inbounds.Mixed},
		{"inbounds.http", p.Inbounds.HTTP},
		{"inbounds.socks", p.Inbounds.Socks},
	} {
		if !in.in.Enabled {
			continue
		}
		if in.in.Port < 1 || in.in.Port > 65535 {
			add("%s.port: %d out of range", in.name, in.in.Port)
			continue
		}
		if prev, ok := ports[in.in.Port]; ok {
			add("%s.port: %d already used by %s", in.name, in.in.Port, prev)
			continue
		}
		ports[in.in.Port] = in.name
	}
	for i, a := range p.Inbounds.TUN.Address {
		if _, _, err := net.ParseCIDR(a); err != nil {
			add("inbounds.tun.address[%d]: %v", i, err)
		}
	}

	groupByTag := map[string]int{}
	for i := range p.Groups {
		tag := p.Groups[i].Tag
		if _, dup := groupByTag[tag]; tag != "" && !dup {
			groupByTag[tag] = i
		}
	}

	dnsTags := map[string]bool{}
	for i := range p.DNS.Servers {
		s := &p.DNS.Servers[i]
		prefix := fmt.Sprintf("dns.servers[%d]", i)
		if s.Tag == "" {
			add("%s.tag: must not be empty", prefix)
		} else if dnsTags[s.Tag] {
			add("%s.tag: duplicate tag %q", prefix, s.Tag)
		}
		dnsTags[s.Tag] = s.Tag != ""
		if !validDNSTypes[s.Type] {
			add("%s.type: unknown type %q", prefix, s.Type)
		}
		if s.Server == "" && s.Type != "local" {
			add("%s.server: must not be empty", prefix)
		}
		if s.Detour != "" && s.Detour != string(routing.Direct) {
			if _, ok := groupByTag[s.Detour]; !ok {
				add("%s.detour: unknown outbound %q", prefix, s.Detour)
			}
		}
	}
	for i := range p.DNS.Servers {
		s := &p.DNS.Servers[i]
		if s.DomainResolver != "" && !dnsTags[s.DomainResolver] {
			add("dns.servers[%d].domain_resolver: unknown dns server %q", i, s.DomainResolver)
		}
	}
	for i := range p.DNS.Rules {
		if r := &p.DNS.Rules[i]; !dnsTags[r.Server] {
			add("dns.rules[%d].server: unknown dns server %q", i, r.Server)
		}
	}

	for i := range p.Groups {
		g := &p.Groups[i]
		prefix := fmt.Sprintf("groups[%d]", i)
		if g.Tag == "" {
			add("%s.tag: must not be empty", prefix)
		} else {
			if first := groupByTag[g.Tag]; first != i {
				add("%s.tag: duplicate tag %q", prefix, g.Tag)
			}
			if g.Tag == string(routing.Direct) || g.Tag == string(routing.Block) {
				add("%s.tag: %q is reserved", prefix, g.Tag)
			}
			if dnsTags[g.Tag] {
				add("%s.tag: %q collides with a dns server tag", prefix, g.Tag)
			}
		}
		if !validStrategies[g.Strategy] {
			add("%s.strategy: unknown strategy %q", prefix, g.Strategy)
		}
	}

	subIDs := map[string]bool{}
	for i := range p.Subscriptions {
		if id := p.Subscriptions[i].ID; id != "" {
			if subIDs[id] {
				add("subscriptions[%d].id: duplicate id %q", i, id)
			}
			subIDs[id] = true
		}
	}
	nodeNames := map[string]bool{}
	for i := range p.Nodes {
		name := p.Nodes[i].Name
		if name == "" {
			add("nodes[%d].name: must not be empty", i)
			continue
		}
		if nodeNames[name] {
			add("nodes[%d].name: duplicate name %q", i, name)
		}
		nodeNames[name] = true
	}

	for i := range p.Groups {
		g := &p.Groups[i]
		prefix := fmt.Sprintf("groups[%d]", i)
		for j, m := range g.Members {
			mp := fmt.Sprintf("%s.members[%d]", prefix, j)
			switch {
			case strings.HasPrefix(m, "sub:"):
				if id := strings.TrimPrefix(m, "sub:"); !subIDs[id] {
					add("%s: unknown subscription %q", mp, id)
				}
			case strings.HasPrefix(m, "manual:"):
				if name := strings.TrimPrefix(m, "manual:"); !nodeNames[name] {
					add("%s: unknown node %q", mp, name)
				}
			case m == g.Tag:
				add("%s: group %q references itself", mp, m)
			default:
				if _, ok := groupByTag[m]; !ok {
					add("%s: unknown group %q", mp, m)
				}
			}
		}
	}
	errs = append(errs, checkCycles(p, groupByTag)...)

	for i := range p.Subscriptions {
		s := &p.Subscriptions[i]
		prefix := fmt.Sprintf("subscriptions[%d]", i)
		if s.ID == "" {
			add("%s.id: must not be empty", prefix)
		} else if err := ValidateName(s.ID); err != nil {
			add("%s.id: %v", prefix, err)
		}
		if !validFolds[s.Fold] {
			add("%s.fold: must be empty or \"group\"", prefix)
		}
		checkURL(prefix+".url", s.URL, add)
		for j, re := range s.Filter.Include {
			if _, err := regexp.Compile(re); err != nil {
				add("%s.filter.include[%d]: %v", prefix, j, err)
			}
		}
		for j, re := range s.Filter.Exclude {
			if _, err := regexp.Compile(re); err != nil {
				add("%s.filter.exclude[%d]: %v", prefix, j, err)
			}
		}
		if s.Fold == "group" && s.ID != "" {
			if _, clash := groupByTag[s.ID]; clash {
				add("%s.id: %q collides with a group tag", prefix, s.ID)
			}
		}
	}

	for i := range p.RuleSets {
		rs := &p.RuleSets[i]
		prefix := fmt.Sprintf("rule_sets[%d]", i)
		if rs.ID == "" {
			add("%s.id: must not be empty", prefix)
		}
		if strings.Contains(rs.ID, "/") {
			add("%s.id: must not contain \"/\"", prefix)
		}
		checkURL(prefix+".url", rs.URL, add)
		for j := 0; j < i; j++ {
			if rs.ID != "" && rs.ID == p.RuleSets[j].ID {
				add("%s.id: duplicate id %q", prefix, rs.ID)
			}
		}
	}

	checkTarget := func(prefix string, t routing.Target) {
		if t == routing.Direct || t == routing.Block {
			return
		}
		if _, ok := groupByTag[string(t)]; !ok {
			add("%s: unknown target %q", prefix, t)
		}
	}
	checkTarget("routing.final", p.Routing.Final)

	ruleIDs := map[string]bool{}
	for i := range p.Routing.Rules {
		r := &p.Routing.Rules[i]
		prefix := fmt.Sprintf("routing.rules[%d]", i)
		if r.ID == "" {
			add("%s.id: must not be empty", prefix)
		} else if ruleIDs[r.ID] {
			add("%s.id: duplicate id %q", prefix, r.ID)
		}
		ruleIDs[r.ID] = true
		checkTarget(prefix+".target", r.Target)
		if r.Geo != nil {
			if r.Geo.Code == "" {
				add("%s.geo.code: must not be empty", prefix)
			}
			if len(r.Geo.Kinds) == 0 {
				add("%s.geo.kinds: must not be empty", prefix)
			}
			for j, k := range r.Geo.Kinds {
				if !validGeoKinds[k] {
					add("%s.geo.kinds[%d]: unknown kind %q", prefix, j, k)
				}
			}
		}
		for j, re := range r.DomainRegex {
			if _, err := regexp.Compile(re); err != nil {
				add("%s.domain_regex[%d]: %v", prefix, j, err)
			}
		}
		for j, c := range r.IPCIDR {
			if _, _, err := net.ParseCIDR(c); err != nil {
				add("%s.ip_cidr[%d]: %v", prefix, j, err)
			}
		}
		for j, id := range r.RuleSet {
			if strings.Contains(id, "/") || strings.Contains(id, "..") {
				add("%s.rule_set[%d]: id %q must not contain \"/\" or \"..\"", prefix, j, id)
			}
		}
	}

	if len(errs) == 0 {
		return nil
	}
	return errors.Join(errs...)
}

// checkCycles rejects nested-group membership loops.
func checkCycles(p *Profile, groupByTag map[string]int) []error {
	const (
		white = iota
		gray
		black
	)
	color := make([]int, len(p.Groups))
	var errs []error
	var visit func(i int)
	visit = func(i int) {
		color[i] = gray
		for _, m := range p.Groups[i].Members {
			if m == "" || strings.HasPrefix(m, "sub:") || strings.HasPrefix(m, "manual:") {
				continue
			}
			j, ok := groupByTag[m]
			if !ok {
				continue
			}
			switch color[j] {
			case gray:
				errs = append(errs, fmt.Errorf(
					"groups[%d].members: cycle through group %q", i, m))
			case white:
				visit(j)
			}
		}
		color[i] = black
	}
	for i := range p.Groups {
		if color[i] == white {
			visit(i)
		}
	}
	return errs
}

func checkURL(prefix, raw string, add func(string, ...any)) {
	u, err := url.Parse(raw)
	if err != nil {
		add("%s: %v", prefix, err)
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		add("%s: scheme must be http or https", prefix)
		return
	}
	if u.Host == "" {
		add("%s: host must not be empty", prefix)
	}
}
