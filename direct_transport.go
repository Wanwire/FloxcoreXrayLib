package libxraygo

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// XrayCoreDirectResolver lets the host app resolve names on the network under
// the VPN. Without it, a name that a direct connection dials resolves through
// the VPN, so the lookup loops into the TUN device.
type XrayCoreDirectResolver interface {
	// ResolveDirect returns the addresses of host, separated by commas, or an
	// empty string when the name does not resolve. Called on an arbitrary Go
	// thread.
	ResolveDirect(host string) string
}

var (
	directResolverMutex sync.Mutex
	directResolver      XrayCoreDirectResolver
)

// RegisterDirectResolver installs r as the resolver of the names that the
// default HTTP transport dials. Pass nil to resolve with the system resolver
// again.
func RegisterDirectResolver(r XrayCoreDirectResolver) {
	directResolverMutex.Lock()
	directResolver = r
	directResolverMutex.Unlock()
}

// xray-core sends some requests that are not proxied with the default HTTP
// transport, such as the connectivity check of the burst observatory. Like
// every connection of the iOS network extension, they must bypass the VPN:
// a connectivity check through the VPN fails whenever the selected outbound
// is broken, so the observatory takes the outbound's failure for a network
// failure and keeps the outbound.
func init() {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialDirect
	http.DefaultTransport = transport
}

// dialDirect dials with the protected socket and resolves the name with the
// direct resolver. Without a socket protector and a direct resolver it dials
// like the default HTTP transport.
func dialDirect(ctx context.Context, network, address string) (net.Conn, error) {
	// The dialer of the default HTTP transport, with the socket protector
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   protectSocket,
	}

	directResolverMutex.Lock()
	resolver := directResolver
	directResolverMutex.Unlock()

	host, port, err := net.SplitHostPort(address)
	if err != nil || resolver == nil || net.ParseIP(host) != nil {
		return dialer.DialContext(ctx, network, address)
	}

	addresses := resolver.ResolveDirect(host)
	if addresses == "" {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return dialAddresses(ctx, dialer, network, strings.Split(addresses, ","), port)
}

// The delay of the Go dialer before it tries the next address
const fallbackDelay = 300 * time.Millisecond

type dialResult struct {
	conn net.Conn
	err  error
}

// dialAddresses starts a dial to the next address when the dials that run
// have failed or have not connected within fallbackDelay, so an unreachable
// address does not hold up the others. It returns the first connection.
func dialAddresses(ctx context.Context, dialer *net.Dialer, network string, ips []string, port string) (net.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make(chan dialResult, len(ips))
	next := time.NewTimer(0)
	defer next.Stop()
	started, failed := 0, 0
	var firstErr error
	for {
		select {
		case <-next.C:
			address := net.JoinHostPort(ips[started], port)
			started++
			go func() {
				conn, err := dialer.DialContext(ctx, network, address)
				results <- dialResult{conn, err}
			}()
			if started < len(ips) {
				next.Reset(fallbackDelay)
			}
		case result := <-results:
			if result.err == nil {
				// Close the connections of the dials that still run
				go func(running int) {
					for ; running > 0; running-- {
						if late := <-results; late.conn != nil {
							late.conn.Close()
						}
					}
				}(started - failed - 1)
				return result.conn, nil
			}
			failed++
			if firstErr == nil {
				firstErr = result.err
			}
			if failed == len(ips) {
				return nil, firstErr
			}
			if failed == started {
				next.Reset(0)
			}
		}
	}
}
