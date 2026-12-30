// Package forward is `kube-dc tunnel`: TCP connections of this computer that
// go to a Service or a virtual machine's port in a Project, over the
// console's access tunnel.
package forward

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// The stream, the same as ui/backend/console-api/scripts/tunnel/stream.ts:
// binary frames are bytes, text frames are messages. Each side sends only as
// many bytes as the other has given credit for. `end` closes one direction;
// when both have ended, this side closes with 1000 once it has passed
// everything on.
const (
	streamWindow = 256 << 10
	streamFrame  = 64 << 10
)

// Local is the connection of a program on this computer.
type Local interface {
	io.ReadWriter
	// CloseWrite tells the program that nothing more comes.
	CloseWrite() error
	// Abort ends it so that a cut does not look like an end.
	Abort()
}

// Error is a failure with a code for programs and a sentence for people.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

var (
	errCut = &Error{Code: "cut", Message: "The connection was cut."}
	// The program has closed its connection: no failure of the tunnel.
	errLocalGone = errors.New("the local program has gone")
)

type message struct {
	Type    string `json:"type"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	Bytes   int    `json:"bytes,omitempty"`
	Token   string `json:"token,omitempty"`
}

// timing is what tests shorten.
type timing struct {
	open   time.Duration // the target has answered within this
	silent time.Duration // the backend pings every 20 seconds
	renew  time.Duration // looks for a newer token; see tokenFor
	write  time.Duration
	bye    time.Duration
}

var defaultTiming = timing{open: 2 * time.Minute, silent: 65 * time.Second, renew: 5 * time.Second, write: 30 * time.Second, bye: 5 * time.Second}

type stream struct {
	ws    *websocket.Conn
	local Local
	time  timing

	writing sync.Mutex // of ws

	mu     sync.Mutex
	change *sync.Cond
	credit int // what the backend still takes
	queue  [][]byte
	held   int // received, and no credit given back for it yet
	// The target's end has come; it was passed on; the program's was sent.
	theirEnd, passedOn, ourEnd bool
	connected                  bool
	offered                    string // the token that the backend has
	over                       bool
	err                        error
}

// carry connects local with the target that ws stands for, until both have
// ended (nil), something fails, or ctx ends. token gives a valid token of the
// same person; first is the one ws was opened with. connected is called when
// the target has answered.
func carry(ctx context.Context, ws *websocket.Conn, local Local, first string, token func(context.Context) (string, error), connected func(), tm timing) error {
	s := &stream{ws: ws, local: local, time: tm, credit: streamWindow, offered: first}
	s.change = sync.NewCond(&s.mu)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { s.fail(context.Cause(ctx)) })
	defer stop()
	starting := time.AfterFunc(tm.open, func() { s.fail(&Error{Code: "timeout", Message: "The target did not answer."}) })
	defer starting.Stop()

	ws.SetReadLimit(2 * streamFrame)
	received := make(chan struct{})
	go func() { defer close(received); s.receive() }()

	if s.wait(func() bool { return s.connected }) {
		starting.Stop()
		if connected != nil {
			connected()
		}
		go s.deliver()
		go s.send()
		go s.renew(ctx, token)
		s.wait(func() bool { return s.ourEnd && s.passedOn })
	}

	s.mu.Lock()
	err := s.err
	s.over = true
	s.change.Broadcast()
	s.mu.Unlock()
	code := websocket.CloseNormalClosure
	if err != nil {
		code = 3000
		local.Abort()
	}
	_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(tm.bye))
	if err == nil {
		// Closing at once could take the last frame back.
		select {
		case <-received:
		case <-time.After(tm.bye):
		}
	}
	_ = ws.Close()
	return err
}

// wait returns true when test holds and false when the stream has failed.
func (s *stream) wait(test func() bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for !s.over && s.err == nil && !test() {
		s.change.Wait()
	}
	return !s.over && s.err == nil
}

func (s *stream) set(change func()) {
	s.mu.Lock()
	change()
	s.change.Broadcast()
	s.mu.Unlock()
}

func (s *stream) fail(err error) {
	s.set(func() {
		if s.err == nil && !s.over {
			s.err = err
		}
	})
}

func (s *stream) write(kind int, data []byte) {
	s.writing.Lock()
	defer s.writing.Unlock()
	_ = s.ws.SetWriteDeadline(time.Now().Add(s.time.write))
	if s.ws.WriteMessage(kind, data) != nil {
		s.fail(errCut)
	}
}

func (s *stream) say(m message) {
	data, _ := json.Marshal(m)
	s.write(websocket.TextMessage, data)
}

// receive reads what the backend sends until the WebSocket ends.
func (s *stream) receive() {
	for {
		_ = s.ws.SetReadDeadline(time.Now().Add(s.time.silent))
		kind, data, err := s.ws.ReadMessage()
		if err != nil {
			s.fail(errCut)
			return
		}
		if kind == websocket.BinaryMessage {
			good := false
			s.set(func() {
				good = s.connected && !s.theirEnd && len(data) > 0 && len(data) <= streamFrame && s.held+len(data) <= streamWindow
				if good {
					s.held += len(data)
					s.queue = append(s.queue, data)
				}
			})
			if !good {
				s.fail(errCut)
				return
			}
			continue
		}
		var m message
		if json.Unmarshal(data, &m) != nil {
			s.fail(errCut)
			return
		}
		switch m.Type {
		case "connected":
			s.set(func() { s.connected = true })
		case "failed":
			s.fail(&Error{Code: m.Reason, Message: m.Message})
		case "end":
			s.set(func() { s.theirEnd = true })
		case "renew-failed":
			// It could not check the token now: offered again.
			s.set(func() { s.offered = "" })
		case "ping":
			s.say(message{Type: "pong"})
		case "credit":
			good := false
			s.set(func() {
				if good = m.Bytes > 0 && m.Bytes <= streamWindow-s.credit; good {
					s.credit += m.Bytes
				}
			})
			if !good {
				s.fail(errCut)
				return
			}
		}
	}
}

// deliver passes the target's bytes on to the program.
func (s *stream) deliver() {
	written := 0
	for s.wait(func() bool { return len(s.queue) > 0 || s.theirEnd }) {
		var next []byte
		s.set(func() {
			if len(s.queue) > 0 {
				next, s.queue = s.queue[0], s.queue[1:]
			}
		})
		if next == nil {
			// The program may have closed already.
			_ = s.local.CloseWrite()
			s.set(func() { s.passedOn = true })
			return
		}
		if _, err := s.local.Write(next); err != nil {
			s.fail(errLocalGone)
			return
		}
		if written += len(next); written >= streamWindow/4 {
			s.set(func() { s.held -= written })
			s.say(message{Type: "credit", Bytes: written})
			written = 0
		}
	}
}

// send passes the program's bytes on to the target.
func (s *stream) send() {
	buffer := make([]byte, streamFrame)
	for {
		size := 0
		if !s.wait(func() bool { size = min(s.credit, streamFrame); return size > 0 }) {
			return
		}
		n, err := s.local.Read(buffer[:size])
		if n > 0 {
			s.set(func() { s.credit -= n })
			s.write(websocket.BinaryMessage, buffer[:n])
		}
		switch {
		case errors.Is(err, io.EOF):
			s.say(message{Type: "end"})
			s.set(func() { s.ourEnd = true })
			return
		case err != nil:
			s.fail(errLocalGone)
			return
		}
	}
}

// renew hands the backend each newer token, so that the connection outlives
// the one it began with.
func (s *stream) renew(ctx context.Context, token func(context.Context) (string, error)) {
	tick := time.NewTicker(s.time.renew)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			now, err := token(ctx)
			if err != nil || now == "" {
				continue
			}
			newer := false
			s.set(func() { newer, s.offered = now != s.offered, now })
			if newer {
				s.say(message{Type: "renew", Token: now})
			}
		}
	}
}
