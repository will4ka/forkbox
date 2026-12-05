// Package version carries the client version string shared by all binaries.
package version

// Version is the client release version. It is a var so that the build can
// override it with -ldflags "-X forklient/internal/version.Version=...".
var Version = "0.1.0"

// UserAgent is the HTTP User-Agent sent to subscription servers.
func UserAgent() string {
	return "forklient/" + Version + " sing-box"
}
