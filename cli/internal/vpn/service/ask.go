package service

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

// Ask puts a name to a name server through the interface link, and nowhere
// else. It returns nil when the server answered, whatever it said.
func Ask(ctx context.Context, link string, server netip.Addr, name string) error {
	return ask(ctx, &net.Dialer{Control: through(link)}, netip.AddrPortFrom(server, 53), name)
}

func ask(ctx context.Context, d *net.Dialer, server netip.AddrPort, name string) error {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, server.String())
	}}
	_, err := r.LookupNetIP(ctx, "ip4", name+".")
	var dns *net.DNSError
	if errors.As(err, &dns) && (dns.IsNotFound || dns.Err == "server misbehaving") {
		// The second is Go's word for a refusal.
		return nil
	}
	return err
}
