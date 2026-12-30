package service

import (
	"container/list"
	"encoding/binary"
	"net/netip"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/tun"
)

// filter is the tunnel's interface with a rule on what may come in: answers
// to what this computer sent, and nothing it did not ask for. A gateway of
// Kube-DC sends nothing else, but the service cannot know that the peer is
// one: it has only the caller's word.
//
// It works on whole packets between WireGuard and the interface, so it is
// the same on every system and needs no firewall.
type filter struct {
	tun.Device
	address netip.Addr
	now     func() time.Time

	mu sync.Mutex
	// asked has the UDP conversations this computer began, the one it last
	// sent something in at the back.
	asked map[conversation]*list.Element
	order *list.List // of *asking
	// parts has the packets that come in fragments and are not whole yet,
	// and held the bytes of them that were let through.
	parts map[fragmented]*pieces
	held  int
}

// conversation is one of this computer's UDP ports and who it wrote to.
type conversation struct {
	port uint16
	with netip.AddrPort
}

type asking struct {
	conversation
	last time.Time
}

// fragmented names the packet a fragment is of.
type fragmented struct {
	from  netip.Addr
	id    uint16
	proto byte
}

type pieces struct {
	since time.Time
	// ranges are the bytes that came, [from, to), none twice.
	ranges [][2]int
	got    int
	whole  int // bytes of the packet, once the last fragment came
}

const (
	protoICMP = 1
	protoTCP  = 6
	protoUDP  = 17
	// udpAnswer is how long after the last packet out an answer may come.
	udpAnswer = 3 * time.Minute
	maxAsked  = 16384
	// What waits for its missing fragments, at most. The system has one
	// place for those of all networks, of 4 MiB on Linux.
	maxParts  = 256
	maxHeld   = 1 << 20
	partsWait = 30 * time.Second
	maxRanges = 256 // fragments of one packet
)

func newFilter(d tun.Device, address netip.Addr) *filter {
	return &filter{Device: d, address: address, now: time.Now,
		asked: map[conversation]*list.Element{}, order: list.New(), parts: map[fragmented]*pieces{}}
}

// Read takes packets of this computer on their way out.
func (f *filter) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	n, err := f.Device.Read(bufs, sizes, offset)
	for i := range n {
		f.out(bufs[i][offset : offset+sizes[i]])
	}
	return n, err
}

// Write takes packets of the tunnel on their way in.
func (f *filter) Write(bufs [][]byte, offset int) (int, error) {
	// A new list: WireGuard keeps its own for the buffers' reuse.
	in := make([][]byte, 0, len(bufs))
	for _, b := range bufs {
		if f.allowed(b[offset:]) {
			in = append(in, b)
		}
	}
	if len(in) > 0 {
		if _, err := f.Device.Write(in, offset); err != nil {
			return 0, err
		}
	}
	return len(bufs), nil
}

// ip4 is what the filter looks at in a packet.
type ip4 struct {
	proto    byte
	src, dst netip.Addr
	id       uint16
	// offset is where body belongs in the whole packet, and more whether
	// another fragment follows. A packet in one piece has neither.
	offset int
	more   bool
	body   []byte
}

func ipv4(p []byte) (ip4, bool) {
	if len(p) < 20 || p[0]>>4 != 4 {
		return ip4{}, false
	}
	head := int(p[0]&0x0f) * 4
	if head < 20 || len(p) < head {
		return ip4{}, false
	}
	part := binary.BigEndian.Uint16(p[6:8])
	return ip4{proto: p[9], src: netip.AddrFrom4([4]byte(p[12:16])), dst: netip.AddrFrom4([4]byte(p[16:20])),
		id: binary.BigEndian.Uint16(p[4:6]), offset: int(part&0x1fff) * 8, more: part&0x2000 != 0, body: p[head:]}, true
}

func (f *filter) out(b []byte) {
	p, ok := ipv4(b)
	if !ok || p.proto != protoUDP || p.offset > 0 || len(p.body) < 8 {
		return
	}
	to := conversation{binary.BigEndian.Uint16(p.body), netip.AddrPortFrom(p.dst, binary.BigEndian.Uint16(p.body[2:]))}
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	if e, known := f.asked[to]; known {
		e.Value.(*asking).last = now
		f.order.MoveToBack(e)
		return
	}
	if len(f.asked) >= maxAsked {
		delete(f.asked, f.order.Remove(f.order.Front()).(*asking).conversation)
	}
	f.asked[to] = f.order.PushBack(&asking{to, now})
}

func (f *filter) allowed(b []byte) bool {
	p, ok := ipv4(b)
	if !ok || p.dst != f.address {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if p.offset > 0 {
		return f.later(p)
	}
	return f.answers(p) && (!p.more || f.begin(p))
}

// answers: this computer asked for the packet, or for the one this is the
// first fragment of.
func (f *filter) answers(p ip4) bool {
	switch p.proto {
	case protoTCP:
		const syn, ack = 0x02, 0x10
		return len(p.body) >= 20 && p.body[13]&(syn|ack) != syn
	case protoUDP:
		if len(p.body) < 8 {
			return false
		}
		e, asked := f.asked[conversation{binary.BigEndian.Uint16(p.body[2:]), netip.AddrPortFrom(p.src, binary.BigEndian.Uint16(p.body))}]
		return asked && f.now().Sub(e.Value.(*asking).last) <= udpAnswer
	case protoICMP:
		// Answers to a ping, and what routers report. No requests.
		return len(p.body) >= 8 && (p.body[0] == 0 || p.body[0] == 3 || p.body[0] == 11)
	}
	return false
}

// begin notes an allowed first fragment, so that the later ones may follow.
func (f *filter) begin(p ip4) bool {
	now, is := f.now(), fragmented{p.src, p.id, p.proto}
	if v := f.parts[is]; v != nil {
		if now.Sub(v.since) <= partsWait {
			return false
		}
		f.whole(is)
	}
	if len(f.parts) >= maxParts || f.held+len(p.body) > maxHeld {
		for k, v := range f.parts {
			if now.Sub(v.since) > partsWait {
				f.whole(k)
			}
		}
	}
	if len(f.parts) >= maxParts || f.held+len(p.body) > maxHeld {
		return false
	}
	f.parts[is] = &pieces{since: now, ranges: [][2]int{{0, len(p.body)}}, got: len(p.body)}
	f.held += len(p.body)
	return true
}

// later: a later fragment has no ports. It is let through after its first
// one, and never in the place of bytes that came before: so the packet is
// whole exactly when the bytes add up.
func (f *filter) later(p ip4) bool {
	is := fragmented{p.src, p.id, p.proto}
	v := f.parts[is]
	if v == nil || f.now().Sub(v.since) > partsWait || len(p.body) == 0 || len(v.ranges) >= maxRanges || f.held+len(p.body) > maxHeld {
		return false
	}
	from, to := p.offset, p.offset+len(p.body)
	for _, r := range v.ranges {
		if from < r[1] && r[0] < to || !p.more && r[1] > to {
			return false
		}
	}
	if v.whole > 0 && (to > v.whole || !p.more) {
		return false
	}
	v.ranges = append(v.ranges, [2]int{from, to})
	v.got += len(p.body)
	f.held += len(p.body)
	if !p.more {
		v.whole = to
	}
	if v.whole > 0 && v.got >= v.whole {
		f.whole(is)
	}
	return true
}

// whole forgets a packet that has all its fragments, or never will.
func (f *filter) whole(is fragmented) {
	if v := f.parts[is]; v != nil {
		f.held -= v.got
		delete(f.parts, is)
	}
}
