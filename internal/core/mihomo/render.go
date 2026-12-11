package mihomo

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
	"forkbox/internal/subscription"
)

// Fixed tags of the profile contract.
const (
	autoSuffix = profile.BalancerSuffix
	tagDirect  = "DIRECT"
	tagBlock   = "REJECT"
)

const (
	defaultTestURL      = "https://www.gstatic.com/generate_204"
	groupTestInterval   = 300 // seconds, when the profile leaves the interval unset
	defaultTolerance    = 50
	defaultLoadStrategy = "round-robin"
)

type renderer struct {
	ad    adapter
	in    core.RenderInput
	p     *profile.Profile
	warns []string
	// kept lists the node tags that survived conversion; groups only
	// reference those.
	kept map[string]bool
}

// config is the mihomo YAML document. Field order is fixed by the struct.
type config struct {
	MixedPort          int              `yaml:"mixed-port,omitempty"`
	Port               int              `yaml:"port,omitempty"`
	SocksPort          int              `yaml:"socks-port,omitempty"`
	AllowLan           bool             `yaml:"allow-lan"`
	Mode               string           `yaml:"mode"`
	LogLevel           string           `yaml:"log-level"`
	IPv6               bool             `yaml:"ipv6"`
	ExternalController string           `yaml:"external-controller,omitempty"`
	Secret             string           `yaml:"secret,omitempty"`
	UnifiedDelay       bool             `yaml:"unified-delay"`
	TCPConcurrent      bool             `yaml:"tcp-concurrent"`
	GeodataMode        bool             `yaml:"geodata-mode"`
	GeoAutoUpdate      bool             `yaml:"geo-auto-update"`
	TUN                *tunConfig       `yaml:"tun,omitempty"`
	DNS                *dnsConfig       `yaml:"dns,omitempty"`
	Proxies            []map[string]any `yaml:"proxies,omitempty"`
	ProxyGroups        []proxyGroup     `yaml:"proxy-groups"`
	Rules              []string         `yaml:"rules"`
}

type tunConfig struct {
	Enable              bool     `yaml:"enable"`
	Stack               string   `yaml:"stack"`
	Device              string   `yaml:"device,omitempty"`
	MTU                 int      `yaml:"mtu,omitempty"`
	Inet4Address        []string `yaml:"inet4-address,omitempty"`
	Inet6Address        []string `yaml:"inet6-address,omitempty"`
	AutoRoute           bool     `yaml:"auto-route"`
	AutoDetectInterface bool     `yaml:"auto-detect-interface"`
	StrictRoute         bool     `yaml:"strict-route"`
	DNSHijack           []string `yaml:"dns-hijack"`
}

type dnsConfig struct {
	Enable                bool                `yaml:"enable"`
	IPv6                  bool                `yaml:"ipv6"`
	UseHosts              bool                `yaml:"use-hosts"`
	EnhancedMode          string              `yaml:"enhanced-mode"`
	DefaultNameServer     []string            `yaml:"default-nameserver,omitempty"`
	NameServer            []string            `yaml:"nameserver,omitempty"`
	ProxyServerNameServer []string            `yaml:"proxy-server-nameserver,omitempty"`
	NameServerPolicy      map[string][]string `yaml:"nameserver-policy,omitempty"`
}

type proxyGroup struct {
	Name      string   `yaml:"name"`
	Type      string   `yaml:"type"`
	Proxies   []string `yaml:"proxies"`
	URL       string   `yaml:"url,omitempty"`
	Interval  int      `yaml:"interval,omitempty"`
	Strategy  string   `yaml:"strategy,omitempty"`
	Lazy      bool     `yaml:"lazy,omitempty"`
	Tolerance int      `yaml:"tolerance,omitempty"`
}

func render(a adapter, in core.RenderInput) ([]byte, []string, error) {
	if in.Profile == nil {
		return nil, nil, errNilProfile
	}
	r := &renderer{ad: a, in: in, p: in.Profile, kept: map[string]bool{}}
	cfg, err := r.build()
	if err != nil {
		return nil, nil, err
	}
	buf, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("mihomo: marshal config: %w", err)
	}
	return buf, r.warns, nil
}

func (r *renderer) warn(format string, args ...any) {
	r.warns = append(r.warns, fmt.Sprintf(format, args...))
}

func (r *renderer) build() (*config, error) {
	if r.in.ClashListen != "" && r.in.ClashSecret == "" {
		return nil, fmt.Errorf("clash api listen is set but the secret is empty")
	}
	proxies, err := r.proxies()
	if err != nil {
		return nil, err
	}
	groups, err := r.groups()
	if err != nil {
		return nil, err
	}
	rules, err := r.rules()
	if err != nil {
		return nil, err
	}
	dns := r.dns()

	cfg := &config{
		AllowLan:           false,
		Mode:               "rule",
		LogLevel:           logLevel(r.p.Engine.LogLevel),
		IPv6:               true,
		ExternalController: r.in.ClashListen,
		Secret:             r.in.ClashSecret,
		UnifiedDelay:       false,
		TCPConcurrent:      true,
		// GEOSITE/GEOIP rules need the geodata reader; mihomo fetches the
		// databases itself into its -d home.
		GeodataMode:   true,
		GeoAutoUpdate: true,
		TUN:           r.tun(),
		DNS:           dns,
		Proxies:       proxies,
		ProxyGroups:   groups,
		Rules:         rules,
	}
	r.ports(cfg)
	return cfg, nil
}

// ports maps the profile listeners onto mihomo's single mixed-port plus the
// dedicated http/socks ports.
func (r *renderer) ports(cfg *config) {
	in := r.p.Inbounds
	if in.Mixed.Enabled {
		cfg.MixedPort = in.Mixed.Port
	}
	if in.HTTP.Enabled {
		if cfg.MixedPort != 0 && in.HTTP.Port == cfg.MixedPort {
			r.warn("http inbound shares the mixed port, mihomo serves it from mixed-port")
		} else {
			cfg.Port = in.HTTP.Port
		}
	}
	if in.Socks.Enabled {
		if cfg.MixedPort != 0 && in.Socks.Port == cfg.MixedPort {
			r.warn("socks inbound shares the mixed port, mihomo serves it from mixed-port")
		} else {
			cfg.SocksPort = in.Socks.Port
		}
	}
}

func logLevel(level string) string {
	if level == "" {
		return "info"
	}
	return level
}

// tun renders the TUN inbound. dns-hijack catches DNS packets that enter the
// interface only; the system resolver is never touched.
func (r *renderer) tun() *tunConfig {
	if r.p.Engine.Mode != "tun" {
		return nil
	}
	t := &tunConfig{
		Enable:              true,
		Stack:               "mixed",
		Device:              r.p.Inbounds.TUN.InterfaceName,
		MTU:                 r.p.Inbounds.TUN.MTU,
		AutoRoute:           r.p.Inbounds.TUN.AutoRoute,
		AutoDetectInterface: true,
		StrictRoute:         r.p.Inbounds.TUN.StrictRoute,
		DNSHijack:           []string{"any:53"},
	}
	for _, addr := range r.p.Inbounds.TUN.Address {
		if strings.Contains(addr, ":") {
			t.Inet6Address = append(t.Inet6Address, addr)
		} else {
			t.Inet4Address = append(t.Inet4Address, addr)
		}
	}
	return t
}

// dns maps the profile servers onto mihomo's resolver lists: bootstrap
// resolvers for looking up nameserver hostnames, direct resolvers as the main
// nameserver, and nameserver-policy for the rules that pick another server.
// fake-ip stays off so answers stay real addresses.
func (r *renderer) dns() *dnsConfig {
	// IPv6: false — direct answers must not hand out AAAA records: the host
	// may have no IPv6 route, and proxied v6 gains nothing over v4.
	d := &dnsConfig{Enable: true, IPv6: false, UseHosts: true, EnhancedMode: "redir-host"}
	seen := map[string]bool{}
	for _, s := range r.p.DNS.Servers {
		ref, ok := r.dnsRef(s)
		if !ok {
			continue
		}
		if s.Detour == "" {
			if !seen[ref] {
				seen[ref] = true
				d.NameServer = append(d.NameServer, ref)
			}
			if isPlainIP(s.Server) {
				boot := s.Server
				if s.ServerPort != 0 && s.ServerPort != 53 {
					boot = net.JoinHostPort(s.Server, strconv.Itoa(s.ServerPort))
				}
				d.DefaultNameServer = appendUnique(d.DefaultNameServer, boot)
			}
		} else {
			// A resolver behind the proxy is reachable only through that
			// outbound; mihomo writes that as a "#group" detour suffix.
			if !seen[ref] {
				seen[ref] = true
				d.NameServer = append(d.NameServer, ref)
			}
		}
	}
	if len(d.DefaultNameServer) == 0 {
		d.DefaultNameServer = []string{"223.5.5.5", "119.29.29.29"}
	}
	// Resolving proxy server hostnames must never loop through the proxy.
	d.ProxyServerNameServer = append(d.ProxyServerNameServer, d.DefaultNameServer...)

	policy := map[string][]string{}
	for _, rule := range r.p.DNS.Rules {
		tag := r.dnsServerRef(rule.Server)
		if tag == "" {
			continue
		}
		for _, suffix := range rule.DomainSuffix {
			key := "+." + strings.TrimPrefix(strings.TrimSpace(suffix), "+.")
			policy[key] = appendUnique(policy[key], tag)
		}
		for _, id := range rule.RuleSet {
			key, ok := r.policyRuleSet(id)
			if !ok {
				continue
			}
			policy[key] = appendUnique(policy[key], tag)
		}
		if len(rule.DomainKeyword) > 0 {
			r.warn("dns rule keyword %s: mihomo nameserver-policy has no keyword matcher, skipped", strings.Join(rule.DomainKeyword, ","))
		}
	}
	if len(policy) > 0 {
		d.NameServerPolicy = policy
	}
	return d
}

// dnsRef renders one profile DNS server as a mihomo nameserver entry, with a
// "#detour" suffix when the profile sends it through an outbound.
func (r *renderer) dnsRef(s profile.DNSServer) (string, bool) {
	if s.Tag == "" {
		r.warn("dns server without a tag: skipped")
		return "", false
	}
	port := s.ServerPort
	typ := s.Type
	if typ == "" {
		typ = "udp"
	}
	var ref string
	switch typ {
	case "udp":
		ref = hostPort53(s.Server, port)
	case "tcp":
		if port == 0 {
			port = 53
		}
		ref = "tcp://" + net.JoinHostPort(s.Server, strconv.Itoa(port))
	case "tls":
		if port == 0 {
			port = 853
		}
		ref = "tls://" + net.JoinHostPort(s.Server, strconv.Itoa(port))
	case "quic":
		if port == 0 {
			port = 853
		}
		ref = "quic://" + net.JoinHostPort(s.Server, strconv.Itoa(port))
	case "h3":
		if port == 0 {
			port = 443
		}
		ref = "h3://" + net.JoinHostPort(s.Server, strconv.Itoa(port))
	case "https":
		if port == 0 {
			port = 443
		}
		ref = "https://" + net.JoinHostPort(s.Server, strconv.Itoa(port))
		if s.Path != "" && s.Path != "/" {
			ref += s.Path
		}
	default:
		r.warn("dns server %s: type %s is not supported by mihomo, skipped", s.Tag, typ)
		return "", false
	}
	if s.Detour != "" {
		ref += "#" + s.Detour
	}
	return ref, true
}

// dnsServerRef resolves a DNS rule server tag to a mihomo nameserver entry.
func (r *renderer) dnsServerRef(tag string) string {
	if tag == "" {
		return ""
	}
	for _, s := range r.p.DNS.Servers {
		if s.Tag == tag {
			ref, _ := r.dnsRef(s)
			return ref
		}
	}
	r.warn("dns rule references unknown server %s", tag)
	return ""
}

// policyRuleSet maps a rule-set id to a mihomo nameserver-policy key.
func (r *renderer) policyRuleSet(id string) (string, bool) {
	switch {
	case strings.HasPrefix(id, "geosite-"):
		return "geosite:" + strings.TrimPrefix(id, "geosite-"), true
	case strings.HasPrefix(id, "geoip-"):
		r.warn("dns rule-set %s: mihomo nameserver-policy cannot match an IP rule-set", id)
		return "", false
	case strings.HasPrefix(id, "tld-"):
		r.warn("dns rule-set %s: mihomo has no TLD rule-set", id)
		return "", false
	}
	r.warn("dns rule-set %s: no mihomo equivalent, skipped", id)
	return "", false
}

func isPlainIP(s string) bool { return net.ParseIP(s) != nil }

func hostPort53(host string, port int) string {
	if port == 0 || port == 53 {
		if isPlainIP(host) {
			return host
		}
		return net.JoinHostPort(host, "53")
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// groups renders a select group per profile group plus its auto subgroup.
// Folded subscriptions become umbrella groups first, like the sing-box family.
func (r *renderer) groups() ([]proxyGroup, error) {
	var out []proxyGroup
	subs := r.subscriptionIndex()
	nodeTags := r.nodeIndex()
	groups := r.groupIndex()

	for i := range r.p.Subscriptions {
		sub := &r.p.Subscriptions[i]
		if sub.Fold != "group" || sub.Disabled {
			continue
		}
		members := r.supported(nodeSourceTags(r.in.Nodes, "sub:"+sub.ID))
		if len(members) == 0 {
			return nil, fmt.Errorf("subscription %s has no supported nodes", sub.ID)
		}
		if r.usedTag(sub.ID) {
			return nil, fmt.Errorf("subscription %q: tag collides with another proxy", sub.ID)
		}
		pair, err := r.groupPair(sub.ID, profile.Fastest, profile.TestOptions{}, profile.BalancerOptions{}, members)
		if err != nil {
			return nil, err
		}
		out = append(out, pair...)
	}

	for i := range r.p.Groups {
		g := &r.p.Groups[i]
		if strings.TrimSpace(g.Tag) == "" {
			return nil, fmt.Errorf("group %d: empty tag", i)
		}
		var members []string
		// An omitted members list means every node of the profile.
		if len(g.Members) == 0 {
			for _, n := range r.in.Nodes {
				if !profile.MemberDisabled(r.p, n.Source) {
					members = append(members, n.Tag)
				}
			}
		}
		for _, m := range g.Members {
			if profile.MemberDisabled(r.p, m) {
				continue
			}
			expanded, err := r.memberTags(m, subs, nodeTags, groups)
			if err != nil {
				return nil, fmt.Errorf("group %q: %w", g.Tag, err)
			}
			members = append(members, r.supported(expanded)...)
		}
		if len(members) == 0 {
			return nil, fmt.Errorf("group %q has no supported members", g.Tag)
		}
		pair, err := r.groupPair(g.Tag, g.Strategy, g.Test, g.Balancer, members)
		if err != nil {
			return nil, err
		}
		out = append(out, pair...)
	}
	return out, nil
}

// testInterval is the probe interval of a group in the seconds mihomo wants:
// the one from the profile, the default otherwise.
func testInterval(d profile.Duration) int {
	if secs := int(time.Duration(d) / time.Second); secs > 0 {
		return secs
	}
	return groupTestInterval
}

// groupPair builds the select group and its balancing subgroup.
func (r *renderer) groupPair(tag string, strategy profile.Strategy, test profile.TestOptions, bal profile.BalancerOptions, members []string) ([]proxyGroup, error) {
	if r.ad.caps.Supports(strategy) == core.Unsupported {
		return nil, fmt.Errorf("strategy %s is not supported by core %s", strategy, r.ad.name)
	}
	auto := tag + autoSuffix
	sel := proxyGroup{Name: tag, Type: "select", Proxies: append([]string{auto}, members...)}
	g := proxyGroup{
		Name:    auto,
		Proxies: members,
		URL:     test.URL,
	}
	if g.URL == "" {
		g.URL = defaultTestURL
	}
	g.Interval = testInterval(test.Interval)
	switch strategy {
	case profile.Fastest:
		g.Type = "url-test"
		g.Tolerance = test.Tolerance
		if g.Tolerance <= 0 {
			g.Tolerance = defaultTolerance
		}
	case profile.Failover:
		g.Type = "fallback"
	case profile.RoundRobin, profile.Sticky:
		g.Type = "load-balance"
		g.Lazy = true
		g.Strategy = defaultLoadStrategy
		if strategy == profile.Sticky {
			g.Strategy = "consistent-hashing"
		}
		if bal.Pool > 0 {
			r.warn("group %s: mihomo load-balance has no pool setting, ignored", tag)
		}
	default:
		return nil, fmt.Errorf("strategy %q is not supported by core %s", strategy, r.ad.name)
	}
	return []proxyGroup{sel, g}, nil
}

// supported keeps only node tags that were converted for this core.
func (r *renderer) supported(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if r.kept[t] {
			out = append(out, t)
		}
	}
	return out
}

// usedTag reports whether a tag is already taken by a node or a group.
func (r *renderer) usedTag(tag string) bool {
	if r.kept[tag] {
		return true
	}
	for _, g := range r.p.Groups {
		if g.Tag == tag {
			return true
		}
	}
	return false
}

func (r *renderer) memberTags(member string, subs map[string]*profile.Subscription, nodeTags map[string]string, groups map[string]bool) ([]string, error) {
	switch {
	case strings.HasPrefix(member, "sub:"):
		id := strings.TrimPrefix(member, "sub:")
		sub, ok := subs[id]
		if !ok {
			return nil, fmt.Errorf("group member %q: unknown subscription", member)
		}
		if sub.Fold == "group" {
			return []string{id}, nil
		}
		tags := nodeSourceTags(r.in.Nodes, member)
		if len(tags) == 0 {
			return nil, fmt.Errorf("group member %q: subscription has no nodes", member)
		}
		return tags, nil
	case strings.HasPrefix(member, "manual:"):
		tag, ok := nodeTags[member]
		if !ok {
			return nil, fmt.Errorf("group member %q: unknown manual node", member)
		}
		return []string{tag}, nil
	default:
		if !groups[member] {
			return nil, fmt.Errorf("group member %q: unknown group", member)
		}
		return []string{member}, nil
	}
}

func (r *renderer) nodeIndex() map[string]string {
	idx := make(map[string]string, len(r.in.Nodes))
	for _, n := range r.in.Nodes {
		if !strings.HasPrefix(n.Source, "sub:") && n.Source != "" {
			idx[n.Source] = n.Tag
		}
	}
	return idx
}

func (r *renderer) subscriptionIndex() map[string]*profile.Subscription {
	idx := make(map[string]*profile.Subscription, len(r.p.Subscriptions))
	for i := range r.p.Subscriptions {
		sub := &r.p.Subscriptions[i]
		idx[sub.ID] = sub
	}
	return idx
}

func (r *renderer) groupIndex() map[string]bool {
	idx := make(map[string]bool, len(r.p.Groups)+len(r.p.Subscriptions))
	for _, g := range r.p.Groups {
		idx[g.Tag] = true
	}
	for _, s := range r.p.Subscriptions {
		if s.Fold == "group" && !s.Disabled {
			idx[s.ID] = true
		}
	}
	return idx
}

func nodeSourceTags(nodes []subscription.Node, source string) []string {
	var tags []string
	for _, n := range nodes {
		if n.Source == source {
			tags = append(tags, n.Tag)
		}
	}
	return tags
}

// rules translates the profile routing rules in order, plus the final MATCH.
func (r *renderer) rules() ([]string, error) {
	comp, err := compileRules(r.p)
	if err != nil {
		return nil, err
	}
	var out []string
	resolve := false
	for _, rule := range comp {
		if rule["action"] == "resolve" {
			resolve = true
			continue
		}
		line, ok, err := r.ruleLine(rule, resolve)
		if err != nil {
			return nil, err
		}
		resolve = false
		if ok {
			out = append(out, line)
		}
	}
	final := r.p.Routing.Final
	switch final {
	case "":
		out = append(out, "MATCH,"+tagDirect)
	case routing.Block:
		out = append(out, "MATCH,"+tagBlock)
	case routing.Direct:
		out = append(out, "MATCH,"+tagDirect)
	default:
		if !r.groupIndex()[string(final)] {
			return nil, fmt.Errorf("routing final: unknown outbound %q", final)
		}
		out = append(out, "MATCH,"+string(final))
	}
	return out, nil
}

// ruleLine renders one compiled rule as a mihomo rule line. Values of one
// matcher field are ORed (sing-box list semantics), different fields are ANDed.
// Matchers mihomo cannot express are skipped with a warning.
func (r *renderer) ruleLine(rule map[string]any, resolve bool) (string, bool, error) {
	target, err := r.ruleTarget(rule)
	if err != nil {
		return "", false, err
	}
	var groups [][]string
	addGroup := func(exprs []string) {
		if len(exprs) > 0 {
			groups = append(groups, exprs)
		}
	}
	var exprs []string
	for _, v := range strList(rule["domain_suffix"]) {
		exprs = append(exprs, "DOMAIN-SUFFIX,"+v)
	}
	addGroup(exprs)
	exprs = nil
	for _, v := range strList(rule["domain_keyword"]) {
		exprs = append(exprs, "DOMAIN-KEYWORD,"+v)
	}
	addGroup(exprs)
	exprs = nil
	for _, v := range strList(rule["domain_regex"]) {
		exprs = append(exprs, "DOMAIN-REGEX,"+v)
	}
	addGroup(exprs)
	exprs = nil
	for _, id := range strList(rule["rule_set"]) {
		if expr, ok := r.ruleSetExpr(id); ok {
			exprs = append(exprs, expr)
		}
	}
	addGroup(exprs)
	exprs = nil
	for _, v := range strList(rule["process_name"]) {
		exprs = append(exprs, "PROCESS-NAME,"+v)
	}
	addGroup(exprs)
	exprs = nil
	for _, v := range strList(rule["process_path"]) {
		exprs = append(exprs, "PROCESS-PATH,"+v)
	}
	addGroup(exprs)
	exprs = nil
	for _, v := range strList(rule["process_path_regex"]) {
		exprs = append(exprs, "PROCESS-PATH-REGEX,"+v)
	}
	addGroup(exprs)
	exprs = nil
	noResolve := !resolve
	for _, v := range strList(rule["ip_cidr"]) {
		typ := "IP-CIDR"
		if strings.Contains(v, ":") {
			typ = "IP-CIDR6"
		}
		expr := typ + "," + v
		if noResolve {
			expr += ",no-resolve"
		}
		exprs = append(exprs, expr)
	}
	addGroup(exprs)
	exprs = nil
	if rule["ip_is_private"] == true {
		expr := "GEOIP,LAN"
		if noResolve {
			expr += ",no-resolve"
		}
		exprs = append(exprs, expr)
	}
	addGroup(exprs)
	if len(strList(rule["protocol"])) > 0 {
		r.warn("rule matcher protocol %s: mihomo cannot match sniffed protocols in rules, skipped", strings.Join(strList(rule["protocol"]), ","))
	}
	switch len(groups) {
	case 0:
		r.warn("rule has no matcher mihomo can express, skipped")
		return "", false, nil
	case 1:
		return orGroup(groups[0]) + "," + target, true, nil
	}
	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		parts = append(parts, "("+orGroup(g)+")")
	}
	return "AND,(" + strings.Join(parts, ",") + ")," + target, true, nil
}

// orGroup renders one matcher field: a bare expression for a single value,
// an OR payload otherwise.
func orGroup(exprs []string) string {
	if len(exprs) == 1 {
		return exprs[0]
	}
	var b strings.Builder
	b.WriteString("OR,(")
	for i, e := range exprs {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("(" + e + ")")
	}
	b.WriteString(")")
	return b.String()
}

// ruleTarget maps a compiled rule to a mihomo outbound or policy.
func (r *renderer) ruleTarget(rule map[string]any) (string, error) {
	if rule["action"] == "reject" {
		return tagBlock, nil
	}
	out, _ := rule["outbound"].(string)
	switch out {
	case "", string(routing.Direct):
		return tagDirect, nil
	case string(routing.Block):
		return tagBlock, nil
	}
	if !r.groupIndex()[out] && !r.kept[out] {
		return "", fmt.Errorf("routing rule targets unknown outbound %q", out)
	}
	return out, nil
}

// ruleSetExpr maps a geo catalog rule-set id to a mihomo rule expression.
// GEOIP/GEOSITE entries come from the geodata databases (geodata-mode).
func (r *renderer) ruleSetExpr(id string) (string, bool) {
	switch {
	case strings.HasPrefix(id, "geoip-"):
		return "GEOIP," + strings.ToUpper(strings.TrimPrefix(id, "geoip-")), true
	case strings.HasPrefix(id, "geosite-"):
		return "GEOSITE," + strings.TrimPrefix(id, "geosite-"), true
	case strings.HasPrefix(id, "tld-"):
		r.warn("rule-set %s: mihomo has no TLD rule-set, skipped", id)
		return "", false
	}
	r.warn("rule-set %s: no mihomo equivalent, skipped", id)
	return "", false
}

func strList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out
	}
	return nil
}
