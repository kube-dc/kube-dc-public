package auth

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Bytes a server sends after its answer never reach net/http's log, although
// the caller keeps the transport open: a token request is the only one on its
// connection.
func TestBytesAfterTheAnswerAreNotLogged(t *testing.T) {
	const sentinel = "UNSOLICITED-secret"
	logged := &lockedBuffer{}
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		const body = `{"access_token":"a"}`
		_, _ = fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		_ = buf.Flush()
		go func() {
			defer close(done)
			time.Sleep(100 * time.Millisecond)
			_, _ = buf.WriteString("HTTP/1.1 200 OK\r\n\r\n" + sentinel)
			_ = buf.Flush()
			time.Sleep(300 * time.Millisecond) // time for a reader to see it
			conn.Close()
		}()
	}))
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	if _, err := postToken(context.Background(), client, srv.URL, url.Values{"refresh_token": {"r"}}); err != nil {
		t.Fatal(err)
	}
	<-done
	if strings.Contains(logged.String(), "Unsolicited") || strings.Contains(logged.String(), sentinel) {
		t.Fatalf("the log got the server's extra bytes: %q", logged.String())
	}
}
