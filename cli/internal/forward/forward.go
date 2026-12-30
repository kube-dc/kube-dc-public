package forward

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"github.com/shalb/kube-dc/cli/internal/backend"
)

// Codes besides those of the backend, which come as they are.
const (
	CodeSignIn      = "SignInNeeded"
	CodeUnreachable = "Unreachable"
	CodePort        = "PortInUse"
	CodeNoListen    = "CannotListen"
)

// The states of a command.
const (
	StateListening = "listening"
	StateEnded     = "ended"
	StateFailed    = "failed"
)

const (
	APIVersion = "tunnel.kube-dc.com/v1"
	Kind       = "Tunnel"
)

// Status is one line of the JSON output: the whole picture, each time it
// changes.
type Status struct {
	APIVersion   string    `json:"apiVersion"`
	Kind         string    `json:"kind"`
	State        string    `json:"state"`
	Organization string    `json:"organization"`
	Forwards     []Forward `json:"forwards"`
	Error        *Error    `json:"error,omitempty"`
}

// Forward is one local port and what it leads to.
type Forward struct {
	Project string `json:"project"`
	Kind    string `json:"kind"` // service or vm
	Name    string `json:"name"`
	Port    int    `json:"port"`
	// Address is where programs of this computer connect.
	Address string `json:"address,omitempty"`
	// Error is why the last connection was not opened or was cut. The port
	// stays, and the next connection may work.
	Error *Error `json:"error,omitempty"`

	Namespace string `json:"-"`
	UID       string `json:"-"`
	Local     int    `json:"-"`
}

func (f *Forward) String() string {
	if f.Name == "" {
		return "the Project " + f.Project
	}
	kind := "svc"
	if f.Kind == "vm" {
		kind = "vm"
	}
	return f.Project + "/" + kind + "/" + f.Name
}

// Forwarder keeps the forwards of one command.
type Forwarder struct {
	Organization string
	// Client has a token that is valid now. An *Error with CodeSignIn means
	// that there will be none, and ends the command.
	Client func(ctx context.Context) (*backend.Client, error)
	// Report is called with every change, one call at a time.
	Report func(Status)

	timing    timing
	clientFor time.Duration // the connections share a token this long

	mu       sync.Mutex
	client   *backend.Client
	clientAt time.Time
	status   Status
}

const (
	// More connections wait in the queue of the operating system. The
	// backend's own limit for a person is lower.
	maxConnections = 64
	// A browser opens many connections at once, more than the backend lets
	// begin in a second. Nothing has been sent yet, so asking again is safe.
	busyFor = 15 * time.Second
	// The connections share a token this long. A stored sign-in is renewed when
	// it has less than 30 seconds left, and the backend ends a connection with
	// the token it has: this and timing.renew together leave 20 of them.
	tokenFor = 5 * time.Second
)

func (f *Forwarder) current(ctx context.Context) (*backend.Client, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.client != nil && time.Since(f.clientAt) < cmp.Or(f.clientFor, tokenFor) {
		return f.client, nil
	}
	c, err := f.Client(ctx)
	if err != nil {
		return nil, err
	}
	f.client, f.clientAt = c, time.Now()
	return c, nil
}

// connect carries one connection of a program to t.
func (f *Forwarder) connect(ctx context.Context, t *Forward, local Local, connected func()) error {
	tm := cmp.Or(f.timing, defaultTiming)
	target := backend.TunnelTarget{Kind: t.Kind, Name: t.Name, UID: t.UID, Port: t.Port}
	started := time.Now()
	var ws *websocket.Conn
	var c *backend.Client
	for {
		var err error
		if c, err = f.current(ctx); err != nil {
			local.Abort()
			return f.why(ctx, err)
		}
		opening, cancel := context.WithTimeout(ctx, tm.write)
		ws, err = c.OpenTunnel(opening, t.Namespace, target)
		cancel()
		if err == nil {
			break
		}
		var refused *backend.TunnelRefused
		if errors.As(err, &refused) && refused.Reason == "busy" && time.Since(started) < busyFor {
			select {
			case <-ctx.Done():
			case <-time.After(300 * time.Millisecond):
				continue
			}
		}
		local.Abort()
		return f.why(ctx, err)
	}
	return f.why(ctx, carry(ctx, ws, local, c.AccessToken, func(ctx context.Context) (string, error) {
		c, err := f.current(ctx)
		if err != nil {
			return "", err
		}
		return c.AccessToken, nil
	}, connected, tm))
}

// why is err for people and programs, or nil when nothing went wrong.
func (f *Forwarder) why(ctx context.Context, err error) error {
	var said *Error
	var refused *backend.TunnelRefused
	switch {
	case err == nil, ctx.Err() != nil, errors.Is(err, errLocalGone):
		return nil
	case errors.As(err, &said):
		return said
	case errors.As(err, &refused):
		return &Error{Code: refused.Reason, Message: refused.Message}
	}
	return &Error{Code: CodeUnreachable, Message: fmt.Sprintf("The cloud cannot be reached: %v", err)}
}

// Pipe carries one connection between t and a pair of streams, such as the
// standard ones.
func (f *Forwarder) Pipe(ctx context.Context, t Forward, in io.Reader, out io.WriteCloser) error {
	return f.connect(ctx, &t, pipe{in, out}, nil)
}

type pipe struct {
	io.Reader
	io.WriteCloser
}

func (p pipe) CloseWrite() error { return p.Close() }
func (p pipe) Abort()            {}

// tcp is a program's connection. It ends with a reset until the target's own
// end has been passed on: also when this process is killed.
type tcp struct{ *net.TCPConn }

func newTCP(c *net.TCPConn) tcp {
	_ = c.SetLinger(0)
	return tcp{c}
}

func (c tcp) CloseWrite() error {
	_ = c.SetLinger(-1)
	return c.TCPConn.CloseWrite()
}

func (c tcp) Abort() {
	_ = c.SetLinger(0)
	_ = c.Close()
}

// Run listens on every forward's port, on the loopback address only, until
// ctx ends (nil) or the command cannot go on (*Error).
func (f *Forwarder) Run(ctx context.Context, forwards []Forward) error {
	f.status = Status{APIVersion: APIVersion, Kind: Kind, Organization: f.Organization, Forwards: slices.Clone(forwards)}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	listeners := make([]*net.TCPListener, 0, len(forwards))
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	for i := range f.status.Forwards {
		t := &f.status.Forwards[i]
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: t.Local})
		if err != nil {
			return f.end(cannotListen(t, err))
		}
		listeners = append(listeners, l)
		t.Address = l.Addr().String()
	}
	f.report(func() { f.status.State = StateListening })

	stop := context.AfterFunc(ctx, func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	})
	defer stop()
	slots := make(chan struct{}, maxConnections+len(listeners)) // each listener waits with one
	var running sync.WaitGroup
	for i, l := range listeners {
		t := forwards[i]
		running.Go(func() {
			for {
				slots <- struct{}{}
				local, err := l.AcceptTCP()
				if err != nil {
					<-slots
					if ctx.Err() != nil {
						return
					}
					// Too many open files, for one: it may pass.
					select {
					case <-ctx.Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
					continue
				}
				running.Go(func() {
					defer func() { <-slots }()
					defer func() { _ = local.Close() }()
					err := f.connect(ctx, &t, newTCP(local), func() { f.failed(i, nil) })
					var said *Error
					if !errors.As(err, &said) {
						return
					}
					if said.Code == CodeSignIn {
						cancel(said)
						return
					}
					f.failed(i, said)
				})
			}
		})
	}
	<-ctx.Done()
	running.Wait()
	var said *Error
	if errors.As(context.Cause(ctx), &said) {
		return f.end(said)
	}
	f.report(func() {
		f.status.State = StateEnded
		f.closed()
	})
	return nil
}

func (f *Forwarder) end(err *Error) error {
	f.report(func() {
		f.status.State, f.status.Error = StateFailed, err
		f.closed()
	})
	return err
}

func (f *Forwarder) closed() {
	for i := range f.status.Forwards {
		f.status.Forwards[i].Address, f.status.Forwards[i].Error = "", nil
	}
}

func (f *Forwarder) report(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
	now := f.status
	now.Forwards = slices.Clone(now.Forwards)
	f.Report(now)
}

// failed says how a forward's last connection went, when that is news.
func (f *Forwarder) failed(i int, err *Error) {
	f.mu.Lock()
	was := f.status.Forwards[i].Error
	f.mu.Unlock()
	if was == nil && err == nil {
		return
	}
	f.report(func() { f.status.Forwards[i].Error = err })
}

func cannotListen(t *Forward, err error) *Error {
	port := strconv.Itoa(t.Local)
	switch {
	case errors.Is(err, syscall.EADDRINUSE), errors.Is(err, portTaken):
		return &Error{Code: CodePort, Message: fmt.Sprintf("Port %s of this computer is in use. Choose another one for %s, for example %d:%d.", port, t, other(t.Local), t.Port)}
	case errors.Is(err, syscall.EACCES):
		return &Error{Code: CodeNoListen, Message: fmt.Sprintf("This computer does not let you use port %s. Choose another one for %s, for example %d:%d.", port, t, other(t.Local), t.Port)}
	}
	return &Error{Code: CodeNoListen, Message: fmt.Sprintf("Cannot listen on port %s of this computer: %v", port, err)}
}

// other is a port to suggest.
func other(port int) int {
	if port < 1024 {
		return 8000 + port
	}
	if port < 55000 {
		return port + 10000
	}
	return port - 10000
}
