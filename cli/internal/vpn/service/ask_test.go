package service

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestAsk(t *testing.T) {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	codes := map[byte]byte{'n': 3, 's': 2, 'r': 5} // by the name's first letter
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			if code, ok := codes[b[13]]; ok {
				b[2], b[3] = 0x81, 0x80|code
				// The question only, without what follows it.
				end := 12
				for b[end] != 0 {
					end += int(b[end]) + 1
				}
				b[10], b[11] = 0, 0
				_, _ = c.WriteTo(b[:min(n, end+5)], from)
			}
		}
	}()
	server := netip.MustParseAddrPort(c.LocalAddr().String())
	for name, answered := range map[string]bool{"none.svc": true, "servfail.svc": true, "refused.svc": true, "ignored.svc": false} {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		if err := ask(ctx, &net.Dialer{}, server, name); (err == nil) != answered {
			t.Errorf("%s: %v", name, err)
		}
		cancel()
	}
}
