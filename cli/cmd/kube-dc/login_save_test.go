package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// fakeGuard is a loginGuard whose exit records the code instead of ending the
// test process.
func fakeGuard() (*loginGuard, *[]int, *bytes.Buffer) {
	var codes []int
	var out bytes.Buffer
	g := &loginGuard{exit: func(code int) { codes = append(codes, code) }, stderr: &out}
	return g, &codes, &out
}

func TestLoginStopBeforeTheSaveExitsWithNothingStored(t *testing.T) {
	g, codes, out := fakeGuard()
	g.stop()
	if len(*codes) != 1 || (*codes)[0] != exitLoginStopped {
		t.Fatalf("exit codes %v, want [%d]", *codes, exitLoginStopped)
	}
	if !strings.Contains(out.String(), "nothing was stored") {
		t.Errorf("message %q", out.String())
	}
}

func TestLoginStopDuringTheSaveWaitsForIt(t *testing.T) {
	g, codes, out := fakeGuard()
	ran := false
	err := g.save(func() error {
		g.stop()
		if len(*codes) != 0 {
			t.Fatalf("exited during the save: %v", *codes)
		}
		ran = true
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("save: ran=%v err=%v", ran, err)
	}
	if len(*codes) != 1 || (*codes)[0] != 0 {
		t.Fatalf("exit codes %v, want [0] once the save ended", *codes)
	}
	if !strings.Contains(out.String(), "were stored") {
		t.Errorf("message %q", out.String())
	}
}

func TestLoginStopDuringAFailedSaveExits1(t *testing.T) {
	g, codes, out := fakeGuard()
	_ = g.save(func() error {
		g.stop()
		return errors.New("disk full")
	})
	if len(*codes) != 1 || (*codes)[0] != 1 {
		t.Fatalf("exit codes %v, want [1]", *codes)
	}
	if !strings.Contains(out.String(), "disk full") {
		t.Errorf("message %q", out.String())
	}
}

func TestLoginStopAfterTheSaveExits0(t *testing.T) {
	g, codes, _ := fakeGuard()
	if err := g.save(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(*codes) != 0 {
		t.Fatalf("exited without a stop: %v", *codes)
	}
	g.stop()
	if len(*codes) != 1 || (*codes)[0] != 0 {
		t.Fatalf("exit codes %v, want [0]", *codes)
	}
}
