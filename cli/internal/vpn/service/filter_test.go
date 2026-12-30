package service

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/tun/tuntest"
)

var (
	here  = netip.MustParseAddr("172.29.0.2")
	there = netip.MustParseAddr("10.0.10.9")
)

func packet(proto byte, src, dst netip.Addr, body ...byte) []byte {
	p := make([]byte, 20, 20+len(body))
	p[0], p[8], p[9] = 0x45, 64, proto
	copy(p[12:], src.AsSlice())
	copy(p[16:], dst.AsSlice())
	p = append(p, body...)
	binary.BigEndian.PutUint16(p[2:], uint16(len(p)))
	return p
}

func udp(from, to uint16) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint16(b, from)
	binary.BigEndian.PutUint16(b[2:], to)
	return b
}

func tcp(flags byte) []byte {
	b := make([]byte, 20)
	b[12], b[13] = 0x50, flags
	return b
}

func icmp(kind byte) []byte { return append([]byte{kind}, make([]byte, 7)...) }

// fragment makes p the part of packet id that begins at offset.
func fragment(p []byte, id uint16, offset int, more bool) []byte {
	binary.BigEndian.PutUint16(p[4:], id)
	at := uint16(offset / 8)
	if more {
		at |= 0x2000
	}
	binary.BigEndian.PutUint16(p[6:], at)
	return p
}

func TestFilter(t *testing.T) {
	now := time.Now()
	f := newFilter(tuntest.NewChannelTUN().TUN(), here)
	f.now = func() time.Time { return now }
	f.out(packet(protoUDP, here, there, udp(40000, 53)...))

	for name, tc := range map[string]struct {
		packet []byte
		want   bool
	}{
		"a TCP answer":                   {packet(protoTCP, there, here, tcp(0x12)...), true},
		"TCP data":                       {packet(protoTCP, there, here, tcp(0x18)...), true},
		"a TCP reset":                    {packet(protoTCP, there, here, tcp(0x04)...), true},
		"a new TCP connection":           {packet(protoTCP, there, here, tcp(0x02)...), false},
		"a new one with more flags":      {packet(protoTCP, there, here, tcp(0xc2)...), false},
		"a cut TCP header":               {packet(protoTCP, there, here, 1, 2, 3), false},
		"a UDP answer":                   {packet(protoUDP, there, here, udp(53, 40000)...), true},
		"UDP to a port that never asked": {packet(protoUDP, there, here, udp(53, 137)...), false},
		"UDP from another port":          {packet(protoUDP, there, here, udp(54, 40000)...), false},
		"UDP from another address":       {packet(protoUDP, netip.MustParseAddr("10.0.10.10"), here, udp(53, 40000)...), false},
		"a ping's answer":                {packet(protoICMP, there, here, icmp(0)...), true},
		"packet too big":                 {packet(protoICMP, there, here, icmp(3)...), true},
		"a ping":                         {packet(protoICMP, there, here, icmp(8)...), false},
		"a redirect":                     {packet(protoICMP, there, here, icmp(5)...), false},
		"another protocol":               {packet(47, there, here, make([]byte, 20)...), false},
		"a fragment without its first":   {fragment(packet(protoUDP, there, here, 1, 2, 3), 1, 800, false), false},
		"for a network behind this one":  {packet(protoTCP, there, netip.MustParseAddr("192.168.1.5"), tcp(0x12)...), false},
		"IPv6":                           {append([]byte{0x60}, make([]byte, 60)...), false},
		"nothing":                        {nil, false},
	} {
		if got := f.allowed(tc.packet); got != tc.want {
			t.Errorf("%s: allowed = %v, want %v", name, got, tc.want)
		}
	}

	now = now.Add(udpAnswer + time.Second)
	if f.allowed(packet(protoUDP, there, here, udp(53, 40000)...)) {
		t.Error("a UDP answer is allowed long after the question")
	}
}

// The filter tells WireGuard that every packet was taken, also a dropped one.
func TestFilterWrite(t *testing.T) {
	c := tuntest.NewChannelTUN()
	f := newFilter(c.TUN(), here)
	bad, good := packet(protoTCP, there, here, tcp(0x02)...), packet(protoTCP, there, here, tcp(0x12)...)
	pad := func(p []byte) []byte { return append(make([]byte, 16), p...) }
	got := make(chan []byte, 2)
	go func() { got <- <-c.Inbound }()
	n, err := f.Write([][]byte{pad(bad), pad(good), pad(bad)}, 16)
	if n != 3 || err != nil {
		t.Fatalf("wrote %d, %v", n, err)
	}
	if p := <-got; p[20+13] != 0x12 {
		t.Fatalf("the wrong packet came through: %v", p)
	}
}

func TestFilterForgets(t *testing.T) {
	now := time.Now()
	f := newFilter(tuntest.NewChannelTUN().TUN(), here)
	f.now = func() time.Time { return now }
	for i := range maxAsked + 10 {
		now = now.Add(time.Millisecond)
		f.out(packet(protoUDP, here, there, udp(uint16(i+1), 53)...))
	}
	if len(f.asked) != maxAsked {
		t.Fatalf("keeps %d conversations", len(f.asked))
	}
	if f.allowed(packet(protoUDP, there, here, udp(53, 1)...)) || !f.allowed(packet(protoUDP, there, here, udp(53, maxAsked+10)...)) {
		t.Fatal("the oldest conversation goes first")
	}
	// Used again, the oldest is the newest.
	f.out(packet(protoUDP, here, there, udp(11, 53)...))
	f.out(packet(protoUDP, here, there, udp(5, 53)...))
	if !f.allowed(packet(protoUDP, there, here, udp(53, 11)...)) || f.allowed(packet(protoUDP, there, here, udp(53, 12)...)) || f.order.Len() != maxAsked {
		t.Fatal("not the one that was silent for longest went")
	}
}

func TestFilterFragments(t *testing.T) {
	now := time.Now()
	f := newFilter(tuntest.NewChannelTUN().TUN(), here)
	f.now = func() time.Time { return now }
	f.out(packet(protoUDP, here, there, udp(40000, 53)...))
	first := func(id uint16) bool {
		return f.allowed(fragment(packet(protoUDP, there, here, append(udp(53, 40000), make([]byte, 1220)...)...), id, 0, true))
	}
	later := func(id uint16, offset int, more bool) bool {
		return f.allowed(fragment(packet(protoUDP, there, here, make([]byte, 1232)...), id, offset, more))
	}
	if !first(1) || !later(1, 1232, true) || !later(1, 2464, false) {
		t.Fatal("an answer in fragments does not come through")
	}
	if len(f.parts) != 0 || f.held != 0 {
		t.Fatalf("a whole packet is kept: %d, %d bytes", len(f.parts), f.held)
	}
	if later(1, 1232, true) {
		t.Error("a fragment after the whole packet")
	}
	if !first(6) || !later(6, 2464, false) || later(6, 2464, false) || !later(6, 1232, true) {
		t.Error("a repeated fragment ends the packet too early")
	}
	if !first(7) || !later(7, 1848, true) || later(7, 1232, true) || later(7, 2464, true) || first(7) {
		t.Error("fragments in the place of others, or a second first one")
	}
	if !first(8) || !later(8, 2464, false) || later(8, 3696, true) || later(8, 3696, false) {
		t.Error("fragments behind the last one")
	}
	if !first(2) || later(2, 8, true) {
		t.Error("a fragment may not replace the first one, which was looked at")
	}
	if f.allowed(fragment(packet(protoUDP, there, here, append(udp(53, 137), make([]byte, 100)...)...), 3, 0, true)) || later(3, 112, false) {
		t.Error("fragments of what nobody asked for")
	}
	for id := uint16(10); first(id); id++ {
		if id > 10+maxParts {
			t.Fatal("no end of unfinished packets")
		}
	}
	if f.held > maxHeld {
		t.Errorf("%d bytes wait", f.held)
	}
	now = now.Add(partsWait + time.Second)
	if later(2, 1232, false) || !first(5000) || len(f.parts) != 1 {
		t.Errorf("unfinished packets stay: %d", len(f.parts))
	}
}
