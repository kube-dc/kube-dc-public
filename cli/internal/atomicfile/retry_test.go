package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeClock moves only when retry sleeps, and records when each attempt ran.
type fakeClock struct {
	t        time.Time
	attempts []time.Duration
	start    time.Time
}

func newFakeClock() *fakeClock {
	start := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	return &fakeClock{t: start, start: start}
}

func (f *fakeClock) clock() clock {
	return clock{now: func() time.Time { return f.t }, sleep: func(d time.Duration) { f.t = f.t.Add(d) }}
}

// attempt records an attempt. A loop that stopped sleeping would never move
// the fake clock; it fails instead of hanging.
func (f *fakeClock) attempt() {
	f.attempts = append(f.attempts, f.t.Sub(f.start))
	if len(f.attempts) > 1000 {
		panic("more than 1000 attempts: the retry does not advance the clock")
	}
}

var errBusy = errors.New("busy")

func isBusy(err error) bool { return errors.Is(err, errBusy) }

// The retry window is what the code and the docs say: the last attempt comes
// sharingWindow (2 s) after the first. V12 found the old loop, whose waits
// doubled until the next one would pass the deadline, stopping about 1 s after
// the first attempt. The waits start at 1 ms, double up to maxSharingWait and
// then stay there, so no gap is longer than 25 ms.
func TestRetryLastAttemptIsAtTheEndOfTheWindow(t *testing.T) {
	if sharingWindow != 2*time.Second || maxSharingWait != 25*time.Millisecond {
		t.Fatalf("window %s and longest wait %s; the docs and the ledger say 2s and 25ms", sharingWindow, maxSharingWait)
	}
	f := newFakeClock()
	err, attempts, gaveUp := retry(func() error { f.attempt(); return errBusy }, isBusy, sharingWindow, maxSharingWait, f.clock())
	if !errors.Is(err, errBusy) || !gaveUp || attempts != len(f.attempts) {
		t.Fatalf("err %v gaveUp %v, want the last error and gaveUp", err, gaveUp)
	}
	// 1+2+4+8+16 = 31 ms, then 78 waits of 25 ms to 1,981 ms, the last cut to
	// 19 ms.
	n := len(f.attempts)
	if n != 85 {
		t.Fatalf("%d attempts, want 85", n)
	}
	if f.attempts[0] != 0 || f.attempts[n-1] != sharingWindow {
		t.Fatalf("attempts from %s to %s, want 0 to %s", f.attempts[0], f.attempts[n-1], sharingWindow)
	}
	want := []time.Duration{1, 2, 4, 8, 16, 25, 25}
	for i, w := range want {
		if gap := f.attempts[i+1] - f.attempts[i]; gap != w*time.Millisecond {
			t.Errorf("wait %d is %s, want %s", i+1, gap, w*time.Millisecond)
		}
	}
	for i := 1; i < n; i++ {
		if gap := f.attempts[i] - f.attempts[i-1]; gap <= 0 || gap > maxSharingWait {
			t.Errorf("wait %d is %s, want more than 0 and at most %s", i, gap, maxSharingWait)
		}
	}
}

// A file that frees up late in the window is still replaced: here at 1.9 s,
// which the old loop never reached.
func TestRetrySucceedsLateInTheWindow(t *testing.T) {
	f := newFakeClock()
	err, _, gaveUp := retry(func() error {
		f.attempt()
		if f.t.Sub(f.start) < 1900*time.Millisecond {
			return errBusy
		}
		return nil
	}, isBusy, sharingWindow, maxSharingWait, f.clock())
	if err != nil || gaveUp {
		t.Fatalf("err %v gaveUp %v, want success", err, gaveUp)
	}
	if last := f.attempts[len(f.attempts)-1]; last < 1900*time.Millisecond || last > 1925*time.Millisecond {
		t.Errorf("succeeded at %s, want within 25ms of 1.9s", last)
	}
}

// An attempt that itself runs past the end of the window is followed by one
// more at once: the last attempt starts no earlier than the window's end.
func TestRetryAfterASlowAttemptTriesOnceMore(t *testing.T) {
	f := newFakeClock()
	err, _, gaveUp := retry(func() error {
		f.attempt()
		if len(f.attempts) == 3 {
			f.t = f.t.Add(30 * time.Second) // a rename that stalls
		}
		return errBusy
	}, isBusy, sharingWindow, maxSharingWait, f.clock())
	if !gaveUp || !errors.Is(err, errBusy) {
		t.Fatalf("err %v gaveUp %v", err, gaveUp)
	}
	if len(f.attempts) != 4 {
		t.Fatalf("%d attempts (%v), want 4: three, the third slow, then one more", len(f.attempts), f.attempts)
	}
	if gap := f.attempts[3] - f.attempts[2]; gap != 30*time.Second {
		t.Errorf("the attempt after the slow one came %s after it started, want at once (30s)", gap)
	}

	f = newFakeClock()
	err, _, gaveUp = retry(func() error {
		f.attempt()
		if len(f.attempts) == 2 {
			f.t = f.t.Add(30 * time.Second)
			return errBusy
		}
		if len(f.attempts) == 3 {
			return nil
		}
		return errBusy
	}, isBusy, sharingWindow, maxSharingWait, f.clock())
	if err != nil || gaveUp || len(f.attempts) != 3 {
		t.Fatalf("err %v gaveUp %v attempts %d, want success on the attempt after the slow one", err, gaveUp, len(f.attempts))
	}
}

// Only the errors transient accepts are retried; the rest return at once.
func TestRetryReturnsOtherErrorsAtOnce(t *testing.T) {
	f := newFakeClock()
	other := errors.New("no such file")
	err, _, gaveUp := retry(func() error { f.attempt(); return other }, isBusy, sharingWindow, maxSharingWait, f.clock())
	if err != other || gaveUp || len(f.attempts) != 1 {
		t.Fatalf("err %v gaveUp %v attempts %d, want the error after one attempt", err, gaveUp, len(f.attempts))
	}
	err, _, gaveUp = retry(func() error { f.attempt(); return nil }, isBusy, sharingWindow, maxSharingWait, f.clock())
	if err != nil || gaveUp || len(f.attempts) != 2 {
		t.Fatalf("err %v gaveUp %v, want success after one attempt", err, gaveUp)
	}
}

// On the real clock the last attempt comes no earlier than the window's end.
func TestRetryRealClockStopsAtTheWindow(t *testing.T) {
	const window = 200 * time.Millisecond
	start := time.Now()
	var last time.Duration
	_, _, gaveUp := retry(func() error { last = time.Since(start); return errBusy }, isBusy, window, maxSharingWait, realClock)
	if !gaveUp {
		t.Fatal("did not give up")
	}
	// No upper bound: the scheduler decides; the fake-clock tests pin the
	// schedule.
	if last < window {
		t.Errorf("last attempt after %s, before the %s window", last, window)
	}
}

// The message a person sees when a replace gives up names the file, says it
// is in use and was left as it was, and does not name the temporary file,
// which is gone by then.
func TestInUseErrorMessage(t *testing.T) {
	sys := errors.New("Access is denied.")
	e := &InUseError{Op: "replace", Path: `C:\Users\me\.kube\config`, Waited: 2 * time.Second,
		Err: &os.LinkError{Op: "rename", Old: `C:\Users\me\.kube\config.123.tmp`, New: `C:\Users\me\.kube\config`, Err: sys}}
	want := `C:\Users\me\.kube\config is in use by another program and could not be replaced within 2s (Access is denied.); the file was left as it was, try again`
	if e.Error() != want {
		t.Errorf("message\n%s\nwant\n%s", e.Error(), want)
	}
	if strings.Contains(e.Error(), ".tmp") {
		t.Error("the message names the temporary file")
	}
	if !errors.Is(e, ErrInUse) || !errors.Is(e, sys) {
		t.Error("errors.Is must find ErrInUse and the system's error")
	}
	g := &GaveUpError{Path: "config", Waited: 2 * time.Second, Err: e.Err}
	if want := "config could not be replaced within 2s (Access is denied.); another program may have it open; the file was left as it was, try again"; g.Error() != want {
		t.Errorf("message\n%s\nwant\n%s", g.Error(), want)
	}
	if errors.Is(g, ErrInUse) || !errors.Is(g, sys) {
		t.Error("a GaveUpError must not match ErrInUse and must keep the system's error")
	}
	r := &InUseError{Op: "read", Path: "config", Waited: 2100 * time.Millisecond, Err: &fs.PathError{Op: "open", Path: "config", Err: sys}}
	if want := "config is in use by another program and could not be read within 2.1s (Access is denied.); try again"; r.Error() != want {
		t.Errorf("message\n%s\nwant\n%s", r.Error(), want)
	}
}
