package forward

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/shalb/kube-dc/cli/internal/backend"
)

// far is the backend's side of one connection, in the hands of a test.
type far struct {
	t       *testing.T
	ws      *websocket.Conn
	mu      sync.Mutex
	credit  int
	arrived *sync.Cond
	ended   bool
	gone    bool
	closed  int // the close code of the CLI
	got     bytes.Buffer
	renewed []string
	pongs   int
	quiet   bool // gives no credit back
}

func (f *far) say(m message) {
	data, _ := json.Marshal(m)
	f.write(websocket.TextMessage, data)
}

func (f *far) write(kind int, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.ws.WriteMessage(kind, data)
}

func (f *far) read() {
	for {
		kind, data, err := f.ws.ReadMessage()
		f.mu.Lock()
		if err != nil {
			f.gone = true
			var c *websocket.CloseError
			if errors.As(err, &c) {
				f.closed = c.Code
			}
			f.arrived.Broadcast()
			f.mu.Unlock()
			return
		}
		back := 0
		if kind == websocket.BinaryMessage {
			f.got.Write(data)
			if !f.quiet {
				back = len(data)
			}
		} else {
			var m message
			_ = json.Unmarshal(data, &m)
			switch m.Type {
			case "credit":
				f.credit += m.Bytes
			case "end":
				f.ended = true
			case "renew":
				f.renewed = append(f.renewed, m.Token)
			case "pong":
				f.pongs++
			}
		}
		f.arrived.Broadcast()
		f.mu.Unlock()
		if back > 0 {
			f.say(message{Type: "credit", Bytes: back})
		}
	}
}

// until waits for test, with f locked; false when the CLI has gone.
func (f *far) until(what string, test func() bool) bool {
	late := time.AfterFunc(20*time.Second, func() {
		f.t.Errorf("never: %s", what)
		_ = f.ws.Close()
	})
	defer late.Stop()
	f.mu.Lock()
	defer f.mu.Unlock()
	for !test() {
		if f.gone {
			return false
		}
		f.arrived.Wait()
	}
	return true
}

// send keeps to the credit the CLI gives.
func (f *far) send(data []byte) {
	for len(data) > 0 {
		n := 0
		if !f.until("credit", func() bool { n = min(f.credit, streamFrame, len(data)); f.credit -= n; return n > 0 }) {
			return
		}
		f.write(websocket.BinaryMessage, data[:n])
		data = data[n:]
	}
}

// bye ends in order: both sides have ended, and the CLI closes.
func (f *far) bye() {
	f.say(message{Type: "end"})
	f.until("the close", func() bool { return f.gone })
}

// echo answers with what came, once it has all come.
func echo(f *far) {
	f.say(message{Type: "connected"})
	if f.until("the end", func() bool { return f.ended }) {
		f.send(f.got.Bytes())
		f.bye()
	}
}

type cloud struct {
	*Forwarder
	serve   atomic.Pointer[func(*far)]
	refuse  func(n int64) (int, string) // before the upgrade, by request
	asked   atomic.Int64
	queries chan string
	token   atomic.Pointer[string]
	lost    atomic.Pointer[Error] // the stored sign-in
	reads   atomic.Int64          // of it
	seen    chan Status
	farEnds sync.WaitGroup
}

func newCloud(t *testing.T, serve func(*far)) *cloud {
	t.Helper()
	c := &cloud{seen: make(chan Status, 1000), queries: make(chan string, 1000)}
	c.serve.Store(&serve)
	first := "token-1"
	c.token.Store(&first)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := c.asked.Add(1)
		c.queries <- r.URL.RequestURI() + " " + r.Header.Get("Authorization")
		if c.refuse != nil {
			if status, reason := c.refuse(n); status != 0 {
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(map[string]string{"reason": reason, "message": "Because of " + reason + "."})
				return
			}
		}
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c.farEnds.Add(1)
		defer c.farEnds.Done()
		defer ws.Close()
		f := &far{t: t, ws: ws, credit: streamWindow}
		f.arrived = sync.NewCond(&f.mu)
		go f.read()
		(*c.serve.Load())(f)
	}))
	t.Cleanup(srv.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	c.Forwarder = &Forwarder{Organization: "acme", Report: func(s Status) { c.seen <- s },
		Client: func(context.Context) (*backend.Client, error) {
			c.reads.Add(1)
			if e := c.lost.Load(); e != nil {
				return nil, e
			}
			b, err := backend.New("example.test", *c.token.Load(), ca, false)
			if err == nil {
				b.BaseURL = srv.URL
			}
			return b, err
		}}
	c.timing = defaultTiming
	c.timing.bye = time.Second
	return c
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

var pg = Forward{Project: "web", Kind: "service", Name: "pg-1", Port: 5432, Namespace: "acme-web", UID: "uid-1"}

// run starts the forwards and returns the first one's address.
func (c *cloud) run(t *testing.T, forwards ...Forward) (addr string, ended <-chan error, stop func()) {
	t.Helper()
	for i := range forwards {
		if forwards[i].Local == 0 {
			forwards[i].Local = freePort(t)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, forwards); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	s := c.next(t)
	if s.State != StateListening {
		t.Fatalf("got %+v", s)
	}
	for _, f := range s.Forwards {
		if !strings.HasPrefix(f.Address, "127.0.0.1:") {
			t.Fatalf("it listens on %s, for other computers too", f.Address)
		}
	}
	return s.Forwards[0].Address, done, cancel
}

func (c *cloud) next(t *testing.T) Status {
	t.Helper()
	select {
	case s := <-c.seen:
		return s
	case <-time.After(20 * time.Second):
		t.Fatal("nothing was reported")
		return Status{}
	}
}

func dial(t *testing.T, addr string) *net.TCPConn {
	t.Helper()
	conn, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	return conn.(*net.TCPConn)
}

func ask(t *testing.T, addr string, question []byte) ([]byte, error) {
	t.Helper()
	dialled, err := net.Dial("tcp4", addr)
	if err != nil {
		// Refused so soon that the reset was there before the connection.
		return nil, err
	}
	conn := dialled.(*net.TCPConn)
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	sent := make(chan error, 1)
	go func() {
		_, err := conn.Write(question)
		sent <- errors.Join(err, conn.CloseWrite())
	}()
	answer, err := io.ReadAll(conn)
	if err == nil {
		// The system tells of a reset once: to the write, when that came first.
		err = <-sent
	}
	return answer, err
}

// Many connections at once, each with more bytes than the window, and the
// answer after the question's end.
func TestManyConnectionsAtOnce(t *testing.T) {
	c := newCloud(t, echo)
	addr, ended, stop := c.run(t, pg)
	var all sync.WaitGroup
	for range 80 { // more than maxConnections
		all.Go(func() {
			question := make([]byte, 700_000)
			_, _ = rand.Read(question)
			answer, err := ask(t, addr, question)
			if err != nil || sha256.Sum256(answer) != sha256.Sum256(question) {
				t.Errorf("%d bytes came back: %v", len(answer), err)
			}
		})
	}
	all.Wait()
	if n := c.reads.Load(); n > 20 {
		t.Errorf("the stored sign-in was read %d times for 80 connections", n)
	}
	if q := <-c.queries; q != "/api/ui/v1/tunnels/acme-web?kind=service&name=pg-1&port=5432&uid=uid-1 Bearer token-1" {
		t.Fatal(q)
	}
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if s := c.next(t); s.State != StateEnded || s.Forwards[0].Address != "" {
		t.Fatalf("a connection that went well is no news: %+v", s)
	}
}

// The program sees a cut as a reset, never as the end of the answer; the port
// stays, and the next connection works.
func TestACutIsNotAnEnd(t *testing.T) {
	partial := func(f *far) { f.say(message{Type: "connected"}); f.send([]byte("half")) }
	for name, cut := range map[string]func(*far){
		"dropped":        func(f *far) { partial(f) },
		"closed in 1000": func(f *far) { partial(f); f.shut(1000) },
		"closed after their end": func(f *far) {
			partial(f)
			f.say(message{Type: "end"})
			f.shut(1011)
		},
		"failed": func(f *far) {
			partial(f)
			f.say(message{Type: "failed", Reason: "cut", Message: "Gone."})
			f.until("", func() bool { return f.gone })
		},
		"more than allowed": func(f *far) {
			partial(f)
			f.write(websocket.BinaryMessage, make([]byte, streamFrame+1))
			f.until("", func() bool { return f.gone })
		},
		"not a message": func(f *far) {
			partial(f)
			f.write(websocket.TextMessage, []byte("{"))
			f.until("", func() bool { return f.gone })
		},
		"too much credit": func(f *far) {
			partial(f)
			f.say(message{Type: "credit", Bytes: 1})
			f.until("", func() bool { return f.gone })
		},
		"bytes after the end": func(f *far) {
			partial(f)
			f.say(message{Type: "end"})
			f.write(websocket.BinaryMessage, []byte("x"))
			f.until("", func() bool { return f.gone })
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(t, cut)
			addr, _, _ := c.run(t, pg)
			conn := dial(t, addr)
			// Its own end is still open: only the tunnel ends this.
			got, err := io.ReadAll(conn)
			if name == "closed after their end" || name == "bytes after the end" {
				// The target's end may have been passed on already.
				_, _ = conn.Write([]byte("x"))
				time.Sleep(50 * time.Millisecond)
				_, err = conn.Write([]byte("x"))
			}
			if err == nil {
				t.Fatalf("%q looks whole", got)
			}
			if s := c.next(t); s.State != StateListening || s.Forwards[0].Error == nil || s.Forwards[0].Error.Code != "cut" {
				t.Fatalf("got %+v", s)
			}
			good := echo
			c.serve.Store(&good)
			if got, err := ask(t, addr, []byte("again")); err != nil || string(got) != "again" {
				t.Fatalf("%q, %v", got, err)
			}
			if s := c.next(t); s.Forwards[0].Error != nil {
				t.Fatalf("the problem is over: %+v", s.Forwards[0].Error)
			}
		})
	}
}

func (f *far) shut(code int) {
	f.write(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""))
	f.until("the close", func() bool { return f.gone })
}

func TestSilenceIsACut(t *testing.T) {
	c := newCloud(t, func(f *far) {
		f.say(message{Type: "connected"})
		for range 4 { // longer than the limit, and alive
			time.Sleep(200 * time.Millisecond)
			f.say(message{Type: "ping"})
		}
		if !f.until("pongs", func() bool { return f.pongs == 4 }) {
			t.Error("ended while the backend still pinged")
		}
		f.until("the CLI to give up", func() bool { return f.gone })
	})
	c.timing.silent = 500 * time.Millisecond
	addr, _, _ := c.run(t, pg)
	if _, err := io.ReadAll(dial(t, addr)); err == nil {
		t.Fatal("looks like an end")
	}
}

func TestATargetThatDoesNotAnswer(t *testing.T) {
	c := newCloud(t, func(f *far) { f.until("", func() bool { return f.gone }) })
	c.timing.open = 200 * time.Millisecond
	addr, _, _ := c.run(t, pg)
	if _, err := io.ReadAll(dial(t, addr)); err == nil {
		t.Fatal("looks like an end")
	}
	if e := c.next(t).Forwards[0].Error; e == nil || e.Code != "timeout" {
		t.Fatalf("got %+v", e)
	}
}

// A program that closes hard ends the connection on the far side, and is no
// problem of the forward.
func TestTheProgramGoesAway(t *testing.T) {
	gone := make(chan int, 1)
	c := newCloud(t, func(f *far) {
		f.say(message{Type: "connected"})
		f.until("the CLI to go", func() bool { return f.gone })
		gone <- f.closed
	})
	addr, ended, stop := c.run(t, pg)
	conn := dial(t, addr)
	_, _ = conn.Write([]byte("x"))
	time.Sleep(200 * time.Millisecond)
	_ = conn.SetLinger(0)
	_ = conn.Close()
	if code := <-gone; code == 1000 || code == 0 {
		t.Fatalf("the target was told with %d", code)
	}
	stop()
	<-ended
	if s := c.next(t); s.State != StateEnded || s.Forwards[0].Error != nil {
		t.Fatalf("got %+v", s)
	}
}

// The CLI sends no more than it has credit for, and takes no more from the
// program meanwhile.
func TestAFullWindowHoldsTheProgram(t *testing.T) {
	full := make(chan int, 1)
	c := newCloud(t, func(f *far) {
		f.quiet = true
		f.say(message{Type: "connected"})
		f.until("a full window", func() bool { return f.got.Len() >= streamWindow })
		time.Sleep(200 * time.Millisecond)
		f.mu.Lock()
		full <- f.got.Len()
		f.quiet = false
		f.mu.Unlock()
		f.say(message{Type: "credit", Bytes: streamWindow})
		f.until("the end", func() bool { return f.ended })
		f.bye()
	})
	addr, _, _ := c.run(t, pg)
	if _, err := ask(t, addr, make([]byte, 3*streamWindow)); err != nil {
		t.Fatal(err)
	}
	if n := <-full; n != streamWindow {
		t.Fatalf("%d bytes were sent", n)
	}
}

func TestBusyIsAskedAgainAndOtherRefusalsAreNot(t *testing.T) {
	c := newCloud(t, echo)
	c.refuse = func(n int64) (int, string) {
		if n <= 2 {
			return 429, "busy"
		}
		return 0, ""
	}
	addr, _, _ := c.run(t, pg)
	if got, err := ask(t, addr, []byte("hello")); err != nil || string(got) != "hello" || c.asked.Load() != 3 {
		t.Fatalf("%q, %v after %d", got, err, c.asked.Load())
	}
	c = newCloud(t, echo)
	c.refuse = func(n int64) (int, string) { return 429, "too-many" }
	addr, _, _ = c.run(t, pg)
	if _, err := ask(t, addr, []byte("hello")); err == nil {
		t.Fatal("looks like an end")
	}
	if e := c.next(t).Forwards[0].Error; e == nil || *e != (Error{"too-many", "Because of too-many."}) || c.asked.Load() != 1 {
		t.Fatalf("got %+v after %d", e, c.asked.Load())
	}
}

// A connection outlives the token it began with.
func TestTheTokenIsRenewed(t *testing.T) {
	c := newCloud(t, func(f *far) {
		f.say(message{Type: "connected"})
		f.until("a new token", func() bool { return len(f.renewed) > 0 })
		f.send([]byte(strings.Join(f.renewed, " ")))
		f.until("the end", func() bool { return f.ended })
		f.bye()
	})
	c.timing.renew = 50 * time.Millisecond
	c.clientFor = time.Nanosecond
	addr, _, _ := c.run(t, pg)
	conn := dial(t, addr)
	time.Sleep(300 * time.Millisecond) // the same token is not sent
	second := "token-2"
	c.token.Store(&second)
	got := make([]byte, 7)
	if _, err := io.ReadFull(conn, got); err != nil || string(got) != "token-2" {
		t.Fatalf("%q, %v", got, err)
	}
}

// A token is renewed with 30 seconds left, by another connection at worst.
func TestARenewedTokenComesInTime(t *testing.T) {
	if late := defaultTiming.renew + tokenFor; late > 10*time.Second {
		t.Fatalf("a newer token can be offered %s after it is there", late)
	}
	c := newCloud(t, func(f *far) {
		f.say(message{Type: "connected"})
		f.until("a new token", func() bool { return len(f.renewed) == 1 })
		f.say(message{Type: "renew-failed"})
		f.until("the token again", func() bool { return len(f.renewed) == 2 })
		f.say(message{Type: "renewed"})
		time.Sleep(200 * time.Millisecond)
		f.send([]byte(strings.Join(f.renewed, " ")))
		f.until("the end", func() bool { return f.ended })
		f.bye()
	})
	c.timing.renew = 20 * time.Millisecond
	c.clientFor = time.Nanosecond
	addr, _, _ := c.run(t, pg)
	conn := dial(t, addr)
	<-c.queries // it is opened with the first one
	second := "token-2"
	c.token.Store(&second)
	_ = conn.CloseWrite()
	if got, err := io.ReadAll(conn); err != nil || string(got) != "token-2 token-2" {
		t.Fatalf("%q, %v", got, err)
	}
}

// The command's process, for the next test.
func TestKilledCommand(t *testing.T) {
	if os.Getenv("FORWARD_KILLED") == "" {
		t.Skip("run by TestAKilledCommandIsNotAnEnd")
	}
	c := newCloud(t, func(f *far) {
		f.say(message{Type: "connected"})
		f.send([]byte("half"))
		f.until("", func() bool { return f.gone })
	})
	addr, _, _ := c.run(t, pg)
	fmt.Println("address " + addr)
	time.Sleep(time.Minute)
}

func TestAKilledCommandIsNotAnEnd(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestKilledCommand$", "-test.v")
	cmd.Env = append(os.Environ(), "FORWARD_KILLED=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	lines, addr := bufio.NewScanner(out), ""
	for addr == "" && lines.Scan() {
		addr, _ = strings.CutPrefix(lines.Text(), "address ")
		if addr == lines.Text() {
			addr = ""
		}
	}
	conn := dial(t, addr)
	if _, err := io.ReadFull(conn, make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Process.Kill()
	if got, err := io.ReadAll(conn); err == nil {
		t.Fatalf("%q looks whole", got)
	}
}

func TestALostSignInEndsTheCommand(t *testing.T) {
	c := newCloud(t, echo)
	addr, ended, _ := c.run(t, pg)
	c.lost.Store(&Error{CodeSignIn, "Sign in again."})
	if _, err := ask(t, addr, nil); err == nil {
		t.Fatal("looks like an end")
	}
	var said *Error
	if err := <-ended; !errors.As(err, &said) || said.Code != CodeSignIn {
		t.Fatalf("got %v", err)
	}
	if s := c.next(t); s.State != StateFailed || s.Error == nil || s.Error.Code != CodeSignIn || s.Forwards[0].Address != "" {
		t.Fatalf("got %+v", s)
	}
}

func TestAPortInUseIsNamed(t *testing.T) {
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	c := newCloud(t, echo)
	first, second := pg, pg
	first.Local, second.Local = freePort(t), taken.Addr().(*net.TCPAddr).Port
	var said *Error
	if err := c.Run(t.Context(), []Forward{first, second}); !errors.As(err, &said) || said.Code != CodePort || !strings.Contains(said.Message, "web/svc/pg-1") {
		t.Fatalf("got %v", err)
	}
	// Nothing is left open.
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: first.Local})
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
}

type sink struct {
	bytes.Buffer
	closed bool
}

func (s *sink) Close() error { s.closed = true; return nil }

func TestPipe(t *testing.T) {
	c := newCloud(t, echo)
	question := make([]byte, 600_000)
	_, _ = rand.Read(question)
	var out sink
	if err := c.Pipe(t.Context(), pg, bytes.NewReader(question), &out); err != nil || !out.closed || !bytes.Equal(out.Bytes(), question) {
		t.Fatalf("%d bytes, closed %v: %v", out.Len(), out.closed, err)
	}
	// Standard input stays open when a connection is cut.
	c = newCloud(t, func(f *far) { f.say(message{Type: "connected"}) })
	in, keep := io.Pipe()
	defer keep.Close()
	var said *Error
	if err := c.Pipe(t.Context(), pg, in, &out); !errors.As(err, &said) || said.Code != "cut" {
		t.Fatalf("got %v", err)
	}
}
