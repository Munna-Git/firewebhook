package security

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// URLError is a user-facing reason why a destination URL was refused.
type URLError struct{ Reason string }

func (e *URLError) Error() string { return e.Reason }

// Resolver looks up a host's addresses. *net.Resolver satisfies it; tests
// pass a fake so they never touch real DNS.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// blockedPrefixes are address ranges a webhook must never be sent to, beyond
// what the netip helper methods already cover.
var blockedPrefixes = mustPrefixes(
	// IPv4
	"0.0.0.0/8",       // "this" network
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // carrier-grade NAT
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local, includes the cloud metadata address 169.254.169.254
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // documentation
	"192.88.99.0/24",  // 6to4 relay
	"192.168.0.0/16",  // private
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved, includes broadcast
	// IPv6
	"::/96",         // unspecified, loopback, IPv4-compatible
	"64:ff9b::/96",  // NAT64: can embed any IPv4 address
	"100::/64",      // discard-only
	"2001::/32",     // Teredo
	"2001:db8::/32", // documentation
	"2002::/16",     // 6to4: embeds an IPv4 address
	"fc00::/7",      // unique local
	"fe80::/10",     // link-local
	"fec0::/10",     // deprecated site-local
	"ff00::/8",      // multicast
)

func mustPrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}

// IsBlockedAddr reports whether a is loopback, private, link-local, multicast,
// reserved or otherwise not a public internet address. IPv4-mapped IPv6
// addresses (::ffff:10.0.0.1) are judged by the IPv4 address inside.
//
// The worker's dialer (a later batch) calls this on the address it is about
// to connect to, which is what defeats DNS rebinding.
func IsBlockedAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.Zone() != "" {
		return true
	}
	if a.IsLoopback() || a.IsPrivate() || a.IsUnspecified() || a.IsMulticast() ||
		a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// URLValidator decides whether a URL may be registered as a webhook endpoint.
type URLValidator struct {
	allowLocal bool
	resolver   Resolver
}

// NewURLValidator creates a validator. With allowLocal (development only), http
// is accepted and private addresses are allowed, so you can deliver to a
// receiver on localhost. A nil resolver uses the system resolver.
func NewURLValidator(allowLocal bool, resolver Resolver) *URLValidator {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return &URLValidator{allowLocal: allowLocal, resolver: resolver}
}

// Validate returns a *URLError describing the first problem, or nil.
func (v *URLValidator) Validate(ctx context.Context, raw string) error {
	if raw == "" {
		return &URLError{"is required"}
	}
	if len(raw) > domain.MaxURLLen {
		return &URLError{"must be at most 2048 characters"}
	}

	u, err := url.Parse(raw)
	if err != nil {
		return &URLError{"is not a valid URL"}
	}

	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if !v.allowLocal {
			return &URLError{"must use https"}
		}
	default:
		return &URLError{"must be an https URL"}
	}
	if u.User != nil {
		return &URLError{"must not contain a username or password"}
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return &URLError{"has an invalid port"}
		}
	}

	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return &URLError{"must include a host"}
	}

	if v.allowLocal {
		return nil // development: syntax checks only
	}

	// A literal IP address: judge it directly.
	if addr, err := netip.ParseAddr(host); err == nil {
		if IsBlockedAddr(addr) {
			return &URLError{"must not point to a private or reserved address"}
		}
		return nil
	}

	// Single-label names ("intranet", "localhost") and forms like 2130706433
	// are resolved through search domains or the C resolver to internal hosts.
	if !strings.Contains(host, ".") {
		return &URLError{"must be a fully qualified domain name"}
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, err := v.resolver.LookupNetIP(lookupCtx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return &URLError{"host could not be resolved"}
	}
	// Refuse if ANY address is internal: an attacker can serve a mix.
	for _, a := range addrs {
		if IsBlockedAddr(a) {
			return &URLError{"host resolves to a private or reserved address"}
		}
	}
	return nil
}
