// Package protocol defines the wire contract between the kube-dc engine and
// its front ends: the desktop app, the terminal installer and agents.
//
// The contract is JSON-RPC 2.0 with one message per line. The same stream runs
// over a local pipe or over SSH. A front end sends requests; the engine answers
// them, reports progress as notifications (events) and asks the person in
// front of the front end to decide something with requests of its own
// (prompts).
//
// Everything on the wire is declared here as Go types and listed in Methods.
// The JSON Schema and TypeScript in schema/ are generated from them by the
// schemagen package, and a test fails when they drift. To change the protocol,
// change the types, run `make engine-protocol` in cli/ and follow the version
// rules in version.go.
//
// These types are wire copies. They deliberately do not alias the engine's
// internal types, so that refactoring the engine cannot change the wire
// without the generated files changing with it.
package protocol
