package server

import (
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// TestClient hands the scripted front end of harness_test.go to tests in the
// external package server_test, which can import backends that themselves
// import this package. Every line the engine writes is still checked to be
// exactly one protocol message.
type TestClient struct{ c *client }

// ConnectForTest starts a Server for backend on a pair of pipes.
func ConnectForTest(t *testing.T, backend Backend) *TestClient {
	return &TestClient{c: connect(t, backend)}
}

// Open reads engine.hello and completes engine.initialize.
func (tc *TestClient) Open(prompts bool) protocol.InitializeResult { return tc.c.open(prompts) }

// Call sends a request and decodes its successful answer into into.
func (tc *TestClient) Call(id any, method string, params, into any) {
	tc.c.t.Helper()
	tc.c.call(id, method, params)
	tc.c.result(tc.c.next(), id, into)
}

// Fail sends a request and returns its error, which must have code.
func (tc *TestClient) Fail(id any, method string, params any, code protocol.ErrorCode) *protocol.Error {
	tc.c.t.Helper()
	tc.c.call(id, method, params)
	return tc.c.failure(tc.c.next(), id, code)
}

// Shutdown ends the connection with engine.shutdown and returns what Serve
// returned.
func (tc *TestClient) Shutdown(id any) error {
	tc.c.t.Helper()
	tc.Call(id, protocol.MethodShutdown, protocol.ShutdownParams{}, nil)
	return tc.c.ended()
}

// Transcript is every line the engine wrote that the test has read.
func (tc *TestClient) Transcript() []string { return tc.c.transcript }

// Log is what the engine wrote to its diagnostic log so far.
func (tc *TestClient) Log() string { return tc.c.diag.String() }
