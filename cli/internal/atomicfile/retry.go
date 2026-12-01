package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// sharingWindow is how long a replace or a read on Windows keeps retrying
// while another program has the file open: the last attempt comes this long
// after the first. Two seconds is the figure the Go toolchain uses for the same
// failures (cmd/internal/robustio). Readers such as kubectl and the credential
// plugin keep the file open for microseconds to milliseconds, so the window
// matters only under heavy reading, where a few attempts in a row can each
// find the file open (V12 W2).
const sharingWindow = 2 * time.Second

// maxSharingWait caps the wait between two attempts. The waits start at 1 ms
// and double, so a reader that lets go at once costs almost nothing; after
// that the attempts keep coming every 25 ms until the window ends, which gives
// about 85 chances in the 2 seconds instead of the handful that doubling all
// the way would leave.
const maxSharingWait = 25 * time.Millisecond

// clock is the time source of retry; tests replace it.
type clock struct {
	now   func() time.Time
	sleep func(time.Duration)
}

var realClock = clock{now: time.Now, sleep: time.Sleep}

// retry runs op until it succeeds, fails with an error that transient does not
// accept, or an attempt that started when window had passed since the first
// one fails too. The waits start at 1 ms and double up to maxWait; the last one
// is cut short, so the last attempt starts at or after the end of the window,
// never before; the window does not bound how long one attempt itself takes.
// An attempt that is itself slow and runs past the end of the window (V12 saw
// a single rename take tens of seconds on a slow disk) is followed by one more,
// at once. It returns op's last error, the number of attempts, and whether
// retry stopped because the window ran out.
func retry(op func() error, transient func(error) bool, window, maxWait time.Duration, c clock) (err error, attempts int, gaveUp bool) {
	var deadline time.Time
	wait := time.Millisecond
	for {
		started := c.now()
		if attempts == 0 {
			deadline = started.Add(window)
		}
		err = op()
		attempts++
		if err == nil || !transient(err) {
			return err, attempts, false
		}
		if !started.Before(deadline) {
			return err, attempts, true
		}
		if left := deadline.Sub(c.now()); left > 0 {
			c.sleep(min(wait, left))
		}
		wait = min(2*wait, maxWait)
	}
}

// ErrInUse is matched, with errors.Is, by the error of a Write, Replace or
// ReadFile that gave up because another program kept the file open for the
// whole retry window. Only Windows returns it: elsewhere an open file never
// blocks a replace or a read.
var ErrInUse = errors.New("the file is in use by another program")

// InUseError is the error of a Write, Replace or ReadFile on Windows that gave
// up because another program kept the file open. For a write, the file at
// Path is the previous one, unchanged, and the temporary file has been
// removed unless that removal failed as well.
type InUseError struct {
	// Op is "replace" or "read".
	Op   string
	Path string
	// Waited is how long the attempts went on, and Attempts how many there
	// were.
	Waited   time.Duration
	Attempts int
	// Err is the system's last error, ERROR_ACCESS_DENIED or
	// ERROR_SHARING_VIOLATION.
	Err error
}

func (e *InUseError) Error() string {
	if e.Op == "replace" {
		return fmt.Sprintf("%s is in use by another program and could not be replaced within %s (%v); the file was left as it was, try again",
			e.Path, e.Waited, systemError(e.Err))
	}
	return fmt.Sprintf("%s is in use by another program and could not be read within %s (%v); try again",
		e.Path, e.Waited, systemError(e.Err))
}

// Unwrap lets errors.Is find both ErrInUse and the system's error.
func (e *InUseError) Unwrap() []error { return []error{ErrInUse, e.Err} }

// GaveUpError is the error of a Write or Replace on Windows whose retry window
// ran out with ERROR_ACCESS_DENIED when it cannot be told whether another
// program has the file open or the system refuses to replace it. As for
// InUseError, the file at Path is the previous one, unchanged.
type GaveUpError struct {
	Path     string
	Waited   time.Duration
	Attempts int
	// Err is the system's last error.
	Err error
}

func (e *GaveUpError) Error() string {
	return fmt.Sprintf("%s could not be replaced within %s (%v); another program may have it open; the file was left as it was, try again",
		e.Path, e.Waited, systemError(e.Err))
}

func (e *GaveUpError) Unwrap() error { return e.Err }

// systemError is the system's own error inside err, without the operation and
// paths that os adds: for a rename those name the temporary file, which is
// gone by the time anyone reads the message.
func systemError(err error) error {
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
