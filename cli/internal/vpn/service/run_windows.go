package service

import (
	"context"
	"errors"
	"log"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

// Run is the service, as Windows starts it with the computer. It waits for
// callers and has no tunnel until one asks.
func Run(ctx context.Context) error {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		return errors.New("the VPN service is started by the system, not by hand")
	}
	h := &host{ctx: ctx, log: log.New(eventWriter{}, "", 0)}
	return svc.Run(serviceName, h)
}

// eventWriter writes each line to Windows' event log (Application).
type eventWriter struct{}

func (eventWriter) Write(b []byte) (int, error) {
	l, err := eventlog.Open(serviceName)
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return len(b), l.Info(1, strings.TrimSpace(string(b)))
}

type host struct {
	ctx context.Context
	log *log.Logger
}

func (h *host) Execute(_ []string, asked <-chan svc.ChangeRequest, say chan<- svc.Status) (bool, uint32) {
	// Windows starts the service again after any other end than a stop.
	failed := func(err error) (bool, uint32) {
		h.log.Printf("the service ends: %v", err)
		return false, uint32(windows.ERROR_SERVICE_SPECIFIC_ERROR)
	}
	say <- svc.Status{State: svc.StartPending}
	// What an unclean end left behind goes before anybody can ask.
	if left, err := removeRules(); err != nil {
		return failed(err)
	} else if left {
		h.log.Printf("removed the name rules of a connection that did not end")
	}
	ln, err := listen()
	if err != nil {
		return failed(err)
	}
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- (&Server{System: windowsSystem{}, Log: h.log}).Serve(ctx, ln) }()
	say <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-ended:
			if err == nil {
				err = errors.New("nothing asked it to")
			}
			return failed(err)
		case r := <-asked:
			switch r.Cmd {
			case svc.Interrogate:
				say <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				say <- svc.Status{State: svc.StopPending, WaitHint: 15000}
				cancel()
				<-ended
				return false, 0
			}
		}
	}
}
