package protocol

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// JSONRPCVersion is the value of the "jsonrpc" member of every message.
const JSONRPCVersion = "2.0"

// MaxMessageBytes bounds one line on the wire. A longer line is a protocol
// error and ends the connection; it is never truncated.
const MaxMessageBytes = 8 << 20

// MaxIDBytes bounds the JSON text of a message id, quotes included. Ids are
// repeated in answers and kept while a request is worked on, so they stay
// small; a longer one makes the message invalid.
const MaxIDBytes = 128

// Message is one line on the wire: a request, a notification or a response.
//
// A request has Method and ID. A notification has Method and no ID. A response
// has ID and exactly one of Result and Error; its ID is null only when the
// request could not be read far enough to know its ID. Each side numbers its own
// requests; a response is matched only against requests that side sent, so the
// two ID spaces never collide.
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// IsRequest reports whether m asks for a response.
func (m Message) IsRequest() bool { return m.Method != "" && len(m.ID) != 0 }

// IsNotification reports whether m is an event that takes no response.
func (m Message) IsNotification() bool { return m.Method != "" && len(m.ID) == 0 }

// IsResponse reports whether m answers a request.
func (m Message) IsResponse() bool { return m.Method == "" && len(m.ID) != 0 }

// Validate checks the envelope, not the payload.
func (m Message) Validate() error {
	if m.JSONRPC != JSONRPCVersion {
		return fmt.Errorf("jsonrpc must be %q", JSONRPCVersion)
	}
	id := bytes.TrimSpace(m.ID)
	nullID := string(id) == "null"
	if len(id) != 0 && !nullID && id[0] != '"' && (id[0] < '0' || id[0] > '9') && id[0] != '-' {
		return errors.New("id must be a string or a number")
	}
	if len(id) > MaxIDBytes {
		return fmt.Errorf("id must not be longer than %d bytes", MaxIDBytes)
	}
	if p := bytes.TrimSpace(m.Params); len(p) != 0 && p[0] != '{' {
		// JSON-RPC also allows an array; every method here takes an object.
		return errors.New("params must be an object")
	}
	switch {
	case m.Method != "":
		if nullID {
			return errors.New("a request id must be a string or a number")
		}
		if m.Result != nil || m.Error != nil {
			return errors.New("a request or notification carries no result or error")
		}
	case len(id) == 0:
		return errors.New("a message needs a method or an id")
	case (m.Result == nil) == (m.Error == nil):
		return errors.New("a response carries exactly one of result and error")
	case m.Error != nil:
		if m.Error.Code == 0 || m.Error.Message == "" {
			return errors.New("an error carries a code and a message")
		}
	case nullID:
		// Only a failure to read the request, where its id is unknown, is
		// answered with a null id.
		return errors.New("a null id is allowed only on an error response")
	}
	return nil
}

// UnmarshalJSON decodes a message and keeps track of which members were
// present, so that "error": null beside a result, which the plain decoder
// cannot tell from an absent error, is refused.
func (m *Message) UnmarshalJSON(data []byte) error {
	var wire struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
		Result  json.RawMessage `json:"result"`
		Error   json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*m = Message{JSONRPC: wire.JSONRPC, ID: wire.ID, Method: wire.Method, Params: wire.Params, Result: wire.Result}
	if wire.Error != nil {
		if string(bytes.TrimSpace(wire.Error)) == "null" {
			return errors.New("error must be an object")
		}
		m.Error = &Error{}
		if err := json.Unmarshal(wire.Error, m.Error); err != nil {
			return err
		}
	}
	return nil
}

// NewRequest builds a request. id is a string or an integer.
func NewRequest(id any, method string, params any) (Message, error) {
	rawID, err := json.Marshal(id)
	if err != nil {
		return Message{}, err
	}
	m, err := NewNotification(method, params)
	m.ID = rawID
	return m, err
}

// NewNotification builds an event.
func NewNotification(method string, params any) (Message, error) {
	raw, err := marshalPayload(params)
	return Message{JSONRPC: JSONRPCVersion, Method: method, Params: raw}, err
}

// NewResult builds the successful response to the request with the given id.
func NewResult(id json.RawMessage, result any) (Message, error) {
	raw, err := marshalPayload(result)
	if raw == nil {
		raw = json.RawMessage("{}")
	}
	return Message{JSONRPC: JSONRPCVersion, ID: id, Result: raw}, err
}

// NewError builds the failed response to the request with the given id. A nil
// id answers a request whose id could not be read.
func NewError(id json.RawMessage, e *Error) Message {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return Message{JSONRPC: JSONRPCVersion, ID: id, Error: e}
}

func marshalPayload(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}

// Encoder writes messages, one per line. It is safe for concurrent use, so
// events and responses can come from different goroutines without interleaving.
type Encoder struct {
	mu sync.Mutex
	w  io.Writer
}

// NewEncoder returns an Encoder that writes to w.
func NewEncoder(w io.Writer) *Encoder { return &Encoder{w: w} }

// Encode writes m as one line.
func (e *Encoder) Encode(m Message) error {
	if err := m.Validate(); err != nil {
		return err
	}
	// json.Marshal escapes U+2028, U+2029 and control characters inside
	// strings, so the encoded message never contains a raw line break.
	line, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(line) > MaxMessageBytes {
		return fmt.Errorf("message of %d bytes exceeds the %d byte limit", len(line), MaxMessageBytes)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err = e.w.Write(append(line, '\n'))
	return err
}

// ErrMessageTooLong means the peer sent a line longer than MaxMessageBytes.
var ErrMessageTooLong = errors.New("protocol: message exceeds the size limit")

// Decoder reads messages, one per line.
type Decoder struct{ r *bufio.Reader }

// NewDecoder returns a Decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder { return &Decoder{r: bufio.NewReaderSize(r, 64<<10)} }

// Decode reads the next message. It returns io.EOF when the stream ends
// between messages, and skips empty lines.
func (d *Decoder) Decode() (Message, error) {
	for {
		line, err := d.readLine()
		if err != nil {
			return Message{}, err
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m Message
		if err := json.Unmarshal(line, &m); err != nil {
			code := CodeInvalidRequest
			if !json.Valid(line) {
				code = CodeParseError
			}
			return Message{}, &DecodeError{Code: code, ID: requestID(line), Err: fmt.Errorf("malformed message: %w", err)}
		}
		if err := m.Validate(); err != nil {
			return Message{}, &DecodeError{Code: CodeInvalidRequest, ID: requestID(line), Err: err}
		}
		return m, nil
	}
}

// DecodeError is what Decode returns for a line that was read whole but is not
// a message. The stream is still in step: the next Decode reads the next line,
// so the reader can answer with an error and carry on.
type DecodeError struct {
	// Code is CodeParseError when the line is not JSON and CodeInvalidRequest
	// when it is JSON but not a valid message.
	Code ErrorCode
	// ID is the id to answer with: the line's own id when the line is
	// recognisably a request, nil otherwise. A line without a method is not
	// answered by its id, because that id would belong to the reader's own
	// requests, and neither is a line whose id is longer than MaxIDBytes.
	ID json.RawMessage
	// Err says what is wrong with the line. It describes the shape of the
	// line, not its content.
	Err error
}

func (e *DecodeError) Error() string { return "protocol: " + e.Err.Error() }

func (e *DecodeError) Unwrap() error { return e.Err }

// requestID returns the id of a line that could not be decoded, when the line
// has a method and an id of an allowed kind.
func requestID(line []byte) json.RawMessage {
	var probe struct {
		ID     json.RawMessage `json:"id"`
		Method json.RawMessage `json:"method"`
	}
	if json.Unmarshal(line, &probe) != nil {
		return nil
	}
	if method := bytes.TrimSpace(probe.Method); len(method) < 3 || method[0] != '"' {
		return nil
	}
	id := bytes.TrimSpace(probe.ID)
	if len(id) == 0 || len(id) > MaxIDBytes || (id[0] != '"' && id[0] != '-' && (id[0] < '0' || id[0] > '9')) {
		return nil
	}
	return id
}

func (d *Decoder) readLine() ([]byte, error) {
	var line []byte
	for {
		chunk, err := d.r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > MaxMessageBytes+1 {
			return nil, ErrMessageTooLong
		}
		switch {
		case err == nil:
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(bytes.TrimSpace(line)) != 0:
			return nil, io.ErrUnexpectedEOF
		default:
			return nil, err
		}
	}
}
