// Package netdial provides HTTP clients bound to a physical interface.
package netdial

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// DefaultRouteInterface returns the interface carrying the default route with
// the lowest metric, or "" when /proc/net/route has no default route.
func DefaultRouteInterface() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	iface := ""
	bestMetric := -1
	for i, line := range strings.Split(string(data), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[1] != "00000000" {
			continue
		}
		metric, err := strconv.Atoi(fields[6])
		if err != nil {
			continue
		}
		if bestMetric < 0 || metric < bestMetric {
			iface, bestMetric = fields[0], metric
		}
	}
	return iface
}

// BindDialer returns a dial function that binds every socket to iface with
// SO_BINDTODEVICE. Binding requires CAP_NET_RAW; a failed bind fails the dial.
func BindDialer(iface string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{
		Control: func(network, address string, c syscall.RawConn) error {
			var bindErr error
			if err := c.Control(func(fd uintptr) {
				bindErr = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, iface+"\x00")
			}); err != nil {
				return err
			}
			return bindErr
		},
	}
	return d.DialContext
}
