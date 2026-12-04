package tools

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"strings"
)

// DefaultProtocolVersion is the MCP version the server reports when the
// client names none, the one Claude Code 2.1.336 asks for. Otherwise it
// reports the client's: the four methods it answers have not changed
// between versions.
const DefaultProtocolVersion = "2025-11-25"

// Limits on what the server reads.
const (
	// MaxMessage is the size of the largest message the server reads. A
	// longer line is read to its end and answered with an error.
	MaxMessage = 4 << 20

	// MaxArguments is the size of the largest arguments a tool accepts.
	MaxArguments = 64 << 10
)

// JSON-RPC 2.0 error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// Log messages.
const (
	refusedMessage = "tool server refused a request"
	panicMessage   = "tool panicked"
)

// errInternal is what Claude is told when a tool panics.
var errInternal = errors.New("internal error: the tool failed; the details are in .claude/continual-learning/errors.log")

// null is the id of an answer to a message whose id cannot be read.
var null = jsontext.Value("null")

// A Tool is one tool Claude can call.
type Tool struct {
	Name        string
	Description string // for Claude: what the tool does and when to use it
	InputSchema string // a JSON Schema for the arguments, as JSON text
	ReadOnly    bool   // the tool changes nothing
	Idempotent  bool   // a repeat call with the same arguments changes nothing more

	// Call runs the tool with arguments that are a JSON object. The text it
	// returns goes to Claude; so does an error, marked as one.
	Call func(ctx context.Context, arguments jsontext.Value) (string, error)
}

// A Server serves tools to one client.
type Server struct {
	Name    string // reported to the client
	Version string
	Tools   []Tool

	// Log receives a line for each request the server refuses and each tool
	// that panics. A nil Log discards them.
	Log *slog.Logger
}

// Serve reads messages from in and writes the answers to out, one message
// at a time, until in ends. It returns nil at the end of in, and an error
// when the tools are misconfigured, when reading or writing fails, or when
// ctx is done. ctx is also passed to every tool call.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	c, err := s.newConn()
	if err != nil {
		return err
	}
	r := bufio.NewReaderSize(in, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, tooLong, err := readLine(r)
		if answer := c.handle(ctx, line, tooLong); answer != nil {
			if _, err := out.Write(answer); err != nil {
				return fmt.Errorf("tools: writing an answer: %w", err)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tools: reading a message: %w", err)
		}
	}
}

// readLine reads one line and returns it without its newline. A line
// longer than MaxMessage is read to its end and dropped, holding no more
// than MaxMessage of it in memory: tooLong is true and line is nil. A
// carriage return before the newline stays; JSON reads it as whitespace.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		chunk = bytes.TrimSuffix(chunk, []byte("\n"))
		if !tooLong {
			if len(line)+len(chunk) > MaxMessage {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, tooLong, err
		}
	}
}

// conn is the state of one session: the tools by name, the tools/list
// answer, built once, and the log.
type conn struct {
	server  *Server
	tools   map[string]*Tool
	listing []byte
	log     *slog.Logger
}

type annotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type listedTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema jsontext.Value `json:"inputSchema"`
	Annotations annotations    `json:"annotations"`
}

func (s *Server) newConn() (*conn, error) {
	c := &conn{
		server: s,
		tools:  make(map[string]*Tool, len(s.Tools)),
		log:    cmp.Or(s.Log, slog.New(slog.DiscardHandler)),
	}
	listed := make([]listedTool, 0, len(s.Tools))
	for i := range s.Tools {
		t := &s.Tools[i]
		if t.Name == "" || t.Call == nil {
			return nil, fmt.Errorf("tools: tool %d has no name or no handler", i)
		}
		if _, dup := c.tools[t.Name]; dup {
			return nil, fmt.Errorf("tools: two tools are named %q", t.Name)
		}
		schema := jsontext.Value(t.InputSchema)
		if !schema.IsValid() || schema.Kind() != '{' {
			return nil, fmt.Errorf("tools: the input schema of %s is not a JSON object", t.Name)
		}
		c.tools[t.Name] = t
		// Every tool works inside the project and keeps what it replaces:
		// an ended learning stays in the ledger, and the ledger is in git.
		listed = append(listed, listedTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
			Annotations: annotations{ReadOnlyHint: t.ReadOnly, IdempotentHint: t.Idempotent},
		})
	}
	listing, err := json.Marshal(struct {
		Tools []listedTool `json:"tools"`
	}{listed})
	if err != nil {
		return nil, fmt.Errorf("tools: listing the tools: %w", err)
	}
	c.listing = listing
	return c, nil
}

// message holds the members of a JSON-RPC message, each as raw JSON so
// that any value can be checked and reported.
type message struct {
	JSONRPC jsontext.Value `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Method  jsontext.Value `json:"method"`
	Params  jsontext.Value `json:"params"`
	Result  jsontext.Value `json:"result"`
	Error   jsontext.Value `json:"error"`
}

// handle returns the answer to one line, ending in a newline, or nil when
// the line gets none.
func (c *conn) handle(ctx context.Context, line []byte, tooLong bool) []byte {
	if tooLong {
		return c.refuse(null, codeInvalidRequest, fmt.Sprintf("the message is larger than %d bytes", MaxMessage))
	}
	if len(bytes.TrimSpace(line)) == 0 {
		return nil
	}
	var raw jsontext.Value
	if err := json.Unmarshal(line, &raw); err != nil {
		return c.refuse(null, codeParseError, "the message is not valid JSON", "err", err)
	}
	if raw.Kind() != '{' {
		return c.refuse(null, codeInvalidRequest, "the message is not a JSON object")
	}
	var m message
	if err := json.Unmarshal(raw, &m); err != nil {
		return c.refuse(null, codeInvalidRequest, "the message cannot be read", "err", err)
	}
	switch {
	case m.Method == nil && (m.Result != nil || m.Error != nil):
		return nil // a response: the server sends no requests, so it expects none
	case m.ID == nil:
		return nil // a notification: none needs acting on, and none gets an answer
	case !validID(m.ID):
		return c.refuse(null, codeInvalidRequest, "the id must be a string or an integer")
	}
	var version, method string
	if json.Unmarshal(m.JSONRPC, &version) != nil || version != "2.0" {
		return c.refuse(m.ID, codeInvalidRequest, `jsonrpc must be "2.0"`)
	}
	if m.Method.Kind() != '"' || json.Unmarshal(m.Method, &method) != nil {
		return c.refuse(m.ID, codeInvalidRequest, "the method must be a string")
	}
	params := m.Params
	if params.Kind() == 'n' {
		params = nil
	}
	if params != nil && params.Kind() != '{' {
		return c.refuse(m.ID, codeInvalidParams, "params must be an object")
	}
	switch method {
	case "initialize":
		return c.initialize(m.ID, params)
	case "ping":
		return answer(m.ID, "result", []byte("{}"))
	case "tools/list":
		return answer(m.ID, "result", c.listing)
	case "tools/call":
		return c.call(ctx, m.ID, params)
	case "server/discover":
		// Claude Code asks this first, for MCP 2026-07-28, and falls back to
		// initialize when the method is not found. That answer is expected,
		// so it is not logged.
		return errorAnswer(m.ID, codeMethodNotFound, "the method is not supported")
	}
	return c.refuse(m.ID, codeMethodNotFound, "the method is not supported", "method", clip(method))
}

// validID reports whether id is a string or an integer, the two kinds MCP
// allows.
func validID(id jsontext.Value) bool {
	switch id.Kind() {
	case '"':
		return true
	case '0':
		return !bytes.ContainsAny(id, ".eE")
	}
	return false
}

func (c *conn) initialize(id, params jsontext.Value) []byte {
	var p struct {
		ProtocolVersion jsontext.Value `json:"protocolVersion"`
	}
	if params != nil {
		_ = json.Unmarshal(params, &p) // an object, read member by member as raw JSON: it cannot fail
	}
	version := DefaultProtocolVersion
	switch p.ProtocolVersion.Kind() {
	case 0, 'n':
	case '"':
		var v string
		_ = json.Unmarshal(p.ProtocolVersion, &v)
		version = cmp.Or(v, version)
	default:
		return c.refuse(id, codeInvalidParams, "protocolVersion must be a string")
	}
	type info struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	return c.result(id, struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools struct{} `json:"tools"`
		} `json:"capabilities"`
		ServerInfo info `json:"serverInfo"`
	}{ProtocolVersion: version, ServerInfo: info{c.server.Name, c.server.Version}})
}

func (c *conn) call(ctx context.Context, id, params jsontext.Value) []byte {
	var p struct {
		Name      jsontext.Value `json:"name"`
		Arguments jsontext.Value `json:"arguments"`
	}
	if params != nil {
		_ = json.Unmarshal(params, &p) // as in initialize, it cannot fail
	}
	var name string
	if p.Name.Kind() != '"' || json.Unmarshal(p.Name, &name) != nil {
		return c.refuse(id, codeInvalidParams, "the name of the tool must be a string")
	}
	tool, ok := c.tools[name]
	if !ok {
		return c.refuse(id, codeInvalidParams, "there is no tool by that name", "tool", clip(name))
	}
	args := p.Arguments
	switch {
	case args == nil:
		args = jsontext.Value("{}")
	case len(args) > MaxArguments:
		return c.toolResult(id, fmt.Sprintf("the arguments are larger than %d KiB", MaxArguments>>10), true)
	case args.Kind() != '{':
		return c.toolResult(id, "the arguments must be a JSON object", true)
	}
	text, err := c.run(ctx, tool, args)
	if err != nil {
		return c.toolResult(id, err.Error(), true)
	}
	return c.toolResult(id, text, false)
}

// run calls the tool and turns a panic into errInternal and a log line.
func (c *conn) run(ctx context.Context, tool *Tool, args jsontext.Value) (text string, err error) {
	defer func() {
		if v := recover(); v != nil {
			c.log.Error(panicMessage, "tool", tool.Name, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			text, err = "", errInternal
		}
	}()
	return tool.Call(ctx, args)
}

func (c *conn) toolResult(id jsontext.Value, text string, isError bool) []byte {
	type content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	return c.result(id, struct {
		Content []content `json:"content"`
		IsError bool      `json:"isError,omitzero"`
	}{[]content{{"text", strings.ToValidUTF8(text, "�")}}, isError})
}

// result returns an answer whose result is v.
func (c *conn) result(id jsontext.Value, v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return c.refuse(id, codeInternalError, "the answer could not be encoded", "err", err)
	}
	return answer(id, "result", data)
}

// refuse logs a request the server will not carry out and returns its
// error answer.
func (c *conn) refuse(id jsontext.Value, code int, reason string, attrs ...any) []byte {
	c.log.Error(refusedMessage, append([]any{"code", code, "reason", reason}, attrs...)...)
	return errorAnswer(id, code, reason)
}

// errorAnswer returns a JSON-RPC error response line.
func errorAnswer(id jsontext.Value, code int, reason string) []byte {
	data, err := json.Marshal(struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}{code, reason})
	if err != nil {
		panic(err) // an int and a valid string always encode
	}
	return answer(id, "error", data)
}

// answer returns a JSON-RPC response line. The envelope is written by hand
// so that id goes back exactly as the client sent it: encoding/json/v2
// would rewrite escapes such as é inside a string.
func answer(id jsontext.Value, member string, value []byte) []byte {
	b := make([]byte, 0, len(`{"jsonrpc":"2.0","id":,"":}`)+len(id)+len(member)+len(value)+1)
	b = append(b, `{"jsonrpc":"2.0","id":`...)
	b = append(b, id...)
	b = append(b, `,"`...)
	b = append(b, member...)
	b = append(b, `":`...)
	b = append(b, value...)
	return append(b, "}\n"...)
}

// clip shortens text from a client to what is worth a log line.
func clip(s string) string {
	const limit = 64
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "") + "…"
}
