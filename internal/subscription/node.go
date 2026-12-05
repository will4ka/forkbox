// Package subscription parses subscription bodies and share links into nodes.
package subscription

// Node is one parsed proxy node: a ready sing-box outbound plus metadata.
type Node struct {
	// Tag is the outbound tag used in the generated core config. It is unique
	// among all nodes of a profile and never collides with reserved tags
	// (direct, block, group tags, subscription umbrellas).
	Tag string `json:"tag"`
	// Name is the display name as given by the source (remarks, ps, fragment).
	Name string `json:"name"`
	// Source is "sub:<id>" for subscription nodes or "manual:<name>" for nodes
	// typed into the profile.
	Source string `json:"source"`
	// Protocol is the share-link scheme / outbound type: vless, vmess,
	// shadowsocks, trojan, hysteria2, tuic, socks, http.
	Protocol string `json:"protocol"`
	// Outbound is the sing-box outbound object including "type" and "tag".
	Outbound map[string]any `json:"outbound"`
	// Raw is the original share link. It carries credentials and is never
	// serialized into API responses or logs.
	Raw string `json:"-"`
}
