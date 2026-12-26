package security

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

type fakeResolver map[string][]string

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	ips, ok := f[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	out := make([]netip.Addr, len(ips))
	for i, s := range ips {
		out[i] = netip.MustParseAddr(s)
	}
	return out, nil
}

func TestIsBlockedAddr(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.255.255.254", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1",
		"169.254.169.254", "0.0.0.0", "100.64.0.1", "224.0.0.1", "255.255.255.255", "240.0.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd12:3456::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", // IPv4-mapped
		"64:ff9b::7f00:1", "2002:7f00:1::1", // NAT64 / 6to4 wrapping loopback
		"fe80::1%eth0", // zone
	}
	for _, s := range blocked {
		if !IsBlockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}

	allowed := []string{"93.184.216.34", "8.8.8.8", "172.32.0.1", "1.1.1.1", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if IsBlockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
	if !IsBlockedAddr(netip.Addr{}) {
		t.Error("the zero address must be blocked")
	}
}

func TestURLValidatorStrict(t *testing.T) {
	v := NewURLValidator(false, fakeResolver{
		"hooks.example.com":  {"93.184.216.34"},
		"v6.example.com":     {"2606:4700:4700::1111"},
		"internal.corp.test": {"10.0.0.5"},
		"metadata.attacker":  {"169.254.169.254"},
		"rebind.example.com": {"93.184.216.34", "127.0.0.1"},
	})

	ok := []string{
		"https://hooks.example.com/webhook",
		"https://HOOKS.example.com./path?x=1",
		"https://hooks.example.com:8443/x",
		"https://v6.example.com/x",
		"https://93.184.216.34/x",
		"https://[2606:4700:4700::1111]/x",
	}
	for _, raw := range ok {
		if err := v.Validate(context.Background(), raw); err != nil {
			t.Errorf("%s should be accepted: %v", raw, err)
		}
	}

	bad := []string{
		"",
		"not a url",
		"ftp://hooks.example.com/x",
		"javascript:alert(1)",
		"http://hooks.example.com/x", // http is refused
		"https://",
		"https://user:pass@hooks.example.com/x",
		"https://hooks.example.com:99999/x",
		"https://localhost/x",
		"https://intranet/x",   // single label
		"https://2130706433/x", // decimal form of 127.0.0.1
		"https://127.0.0.1/x",
		"https://[::1]/x",
		"https://[::ffff:127.0.0.1]/x",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/x",
		"https://internal.corp.test/x", // DNS -> private
		"https://metadata.attacker/x",  // DNS -> metadata service
		"https://rebind.example.com/x", // DNS -> public AND loopback
		"https://unknown.example.org/x",
	}
	for _, raw := range bad {
		err := v.Validate(context.Background(), raw)
		var ue *URLError
		if !errors.As(err, &ue) {
			t.Errorf("%q should be refused with a *URLError, got %v", raw, err)
		}
	}
}

func TestURLValidatorAllowLocal(t *testing.T) {
	v := NewURLValidator(true, fakeResolver{})
	for _, raw := range []string{"http://localhost:9000/hook", "http://127.0.0.1:8080/x", "https://receiver:9000/x"} {
		if err := v.Validate(context.Background(), raw); err != nil {
			t.Errorf("%s should be accepted in local mode: %v", raw, err)
		}
	}
	// Syntax rules still apply.
	for _, raw := range []string{"ftp://localhost/x", "http://user:pw@localhost/x", "http://"} {
		if err := v.Validate(context.Background(), raw); err == nil {
			t.Errorf("%s should still be refused in local mode", raw)
		}
	}
}
