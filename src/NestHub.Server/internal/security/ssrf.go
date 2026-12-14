package security

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

var (
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
	testNet1Prefix  = netip.MustParsePrefix("192.0.2.0/24")
	testNet2Prefix  = netip.MustParsePrefix("198.51.100.0/24")
	testNet3Prefix  = netip.MustParsePrefix("203.0.113.0/24")
	ietfProtoPrefix = netip.MustParsePrefix("192.0.0.0/24")
	docV6Prefix     = netip.MustParsePrefix("2001:db8::/32")
	sixToFourPrefix = netip.MustParsePrefix("2002::/16")
	teredoPrefix    = netip.MustParsePrefix("2001::/32")
)

// IsPublicIP returns true only if ip is a globally routable public IPv4 or IPv6 address.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return IsPublicAddr(addr)
}

// IsPublicAddr returns true only if addr is globally routable (rejects loopback, private, link-local,
// CGNAT 100.64.0.0/10, multicast, unspecified, ULA, IPv4-mapped private IPv6, etc.).
func IsPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return false
	}

	if addr.Is4() {
		b := addr.As4()
		if b[0] == 0 || b[0] >= 240 { // 0.0.0.0/8, 240.0.0.0/4, broadcast
			return false
		}
		if cgnatPrefix.Contains(addr) ||
			benchmarkPrefix.Contains(addr) ||
			testNet1Prefix.Contains(addr) ||
			testNet2Prefix.Contains(addr) ||
			testNet3Prefix.Contains(addr) ||
			ietfProtoPrefix.Contains(addr) {
			return false
		}
		return true
	}

	// IPv6 additional reserved blocks
	if docV6Prefix.Contains(addr) || sixToFourPrefix.Contains(addr) || teredoPrefix.Contains(addr) {
		return false
	}
	return addr.IsGlobalUnicast()
}

// ValidatePublicHTTPURL checks that raw is a valid http/https URL without embedded userinfo
// and without an obviously local/private hostname or literal IP.
func ValidatePublicHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("invalid url")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("unsupported url scheme")
	}
	if u.User != nil {
		return nil, errors.New("embedded credentials not allowed")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, errors.New("missing host")
	}
	lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
	if lowerHost == "localhost" ||
		strings.HasSuffix(lowerHost, ".localhost") ||
		strings.HasSuffix(lowerHost, ".local") ||
		strings.HasSuffix(lowerHost, ".internal") {
		return nil, errors.New("private host not allowed")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !IsPublicAddr(addr) {
			return nil, errors.New("non-public ip address not allowed")
		}
	}
	return u, nil
}

var ErrNonPublic = errors.New("host resolved to non-public ip")

// SafeDialContext resolves host via DNS and ensures every resolved IP is public before dialing
// the verified IP directly (preventing DNS rebinding).
func SafeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{}
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
			if !IsPublicAddr(parsed) {
				return nil, ErrNonPublic
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(parsed.Unmap().String(), port))
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("dns resolution failed")
		}
		var allowed []netip.Addr
		for _, ip := range ips {
			if !IsPublicAddr(ip) {
				return nil, ErrNonPublic
			}
			allowed = append(allowed, ip.Unmap())
		}
		var lastErr error
		for _, ip := range allowed {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}
