// Package server is the engine's side of the engine protocol: it speaks the
// messages package protocol defines over one stream and hands the work to a
// Backend.
//
// One Serve call is one connection. The server sends engine.hello, answers
// engine.initialize, engine.cancel and engine.shutdown itself, and passes
// every other request to the Session the Backend opened for the connection.
// A Session reaches the front end through a Frontend: it emits events and asks
// prompts.
//
// What the server guarantees, so that a Backend does not have to:
//
//   - Nothing but protocol messages is written to the output, one per line.
//     Diagnostics go to Options.Log.
//   - Requests run concurrently, each in its own goroutine. A slow request
//     does not hold up another one, a prompt answer or engine.cancel. Two
//     requests therefore finish in any order: a front end that needs one call
//     to see the effect of another waits for the first answer. A Session must
//     be safe for concurrent use.
//   - Events carry a sequence number that starts at 1 and increases by one,
//     in the order they are written, and the time they were sent in UTC. An
//     event a handler emitted is on the wire before that handler's answer.
//   - Every outgoing value is copied and put into wire form first: a required
//     array that is nil is sent as [], times are in UTC, and an integer too
//     large for a JavaScript number or a value outside its enum is refused.
//   - Params are checked against the method's type before the Session sees
//     them: a missing or null required member, a wrong type or an unknown
//     enum value is answered with invalidParams. What is decoded is exactly
//     what was checked.
//   - A panic in a Session method is answered with an internal error and the
//     connection goes on. The value of the panic is never printed or sent.
//   - A connection is bounded: requests in flight, prompts waiting, output
//     waiting to be written, the length of an id, and the time its end may
//     take. A front end that floods the engine or stops reading costs it
//     neither memory nor a stuck process.
//   - The goroutine that reads never waits for the front end to read. Its own
//     answers have room of their own and are written first, so a
//     cancellation, the answer to a prompt and a shutdown always get through.
//
// The server opens no listener of any kind. It reads and writes the two
// streams it is given.
package server
