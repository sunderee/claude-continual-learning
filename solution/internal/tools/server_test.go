package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// reply is a JSON-RPC response as the client sees it. Unknown members are
// refused when decoding, so a stray field fails the test.
type reply struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Result  jsontext.Value `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// session runs a Server on in-memory pipes, the way Claude Code runs the
// tool server, and speaks to it one line at a time.
type session struct {
	t      *testing.T
	stdin  *io.PipeWriter
	lines  chan string
	served chan error
	log    *syncBuffer
}

// syncBuffer is a bytes.Buffer that the server's log can write to while the
// test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func start(t *testing.T, tools []Tool) *session {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &session{t: t, stdin: inW, lines: make(chan string, 16), served: make(chan error, 1), log: &syncBuffer{}}
	server := &Server{Name: "continual-learning", Version: "1.2.3", Tools: tools, Log: slog.New(slog.NewTextHandler(s.log, nil))}
	go func() {
		err := server.Serve(context.Background(), inR, outW)
		_ = outW.Close() // a pipe's Close never fails
		s.served <- err
	}()
	go func() {
		r := bufio.NewReader(outR)
		for {
			line, err := r.ReadString('\n')
			if line != "" {
				s.lines <- line
			}
			if err != nil {
				close(s.lines)
				return
			}
		}
	}()
	t.Cleanup(func() { _ = inW.Close() })
	return s
}

func (s *session) send(line string) {
	s.t.Helper()
	if _, err := io.WriteString(s.stdin, line+"\n"); err != nil {
		s.t.Fatalf("writing to the server: %v", err)
	}
}

// receive returns the next line the server wrote, decoded.
func (s *session) receive() reply {
	s.t.Helper()
	select {
	case line, ok := <-s.lines:
		if !ok {
			s.t.Fatal("the server closed its output")
		}
		if !strings.HasSuffix(line, "\n") || strings.Count(line, "\n") != 1 {
			s.t.Fatalf("the server wrote %q, not one line", line)
		}
		var r reply
		if err := json.Unmarshal([]byte(line), &r, json.RejectUnknownMembers(true)); err != nil {
			s.t.Fatalf("the server wrote %q: %v", line, err)
		}
		if r.JSONRPC != "2.0" {
			s.t.Errorf("jsonrpc = %q in %s", r.JSONRPC, line)
		}
		if (r.Result == nil) == (r.Error == nil) {
			s.t.Errorf("want exactly one of result and error in %s", line)
		}
		return r
	case <-time.After(5 * time.Second):
		s.t.Fatal("no answer from the server within 5 seconds")
		return reply{}
	}
}

// call sends a request with a numeric id and returns its reply.
func (s *session) call(id int, method, params string) reply {
	s.t.Helper()
	line := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q`, id, method)
	if params != "" {
		line += `,"params":` + params
	}
	s.send(line + "}")
	r := s.receive()
	if string(r.ID) != fmt.Sprint(id) {
		s.t.Fatalf("reply to id %d has id %s", id, r.ID)
	}
	return r
}

// alive checks that the server still answers, and that nothing it wrote
// since the last receive is waiting ahead of the answer.
func (s *session) alive() {
	s.t.Helper()
	if r := s.call(999, "ping", ""); r.Error != nil || string(r.Result) != "{}" {
		s.t.Fatalf("ping got %+v", r)
	}
}

// close ends the session as Claude Code does, by closing stdin, and returns
// what Serve returned.
func (s *session) close() error {
	s.t.Helper()
	_ = s.stdin.Close()
	select {
	case err := <-s.served:
		return err
	case <-time.After(5 * time.Second):
		s.t.Fatal("Serve did not return after stdin closed")
		return nil
	}
}

func decode[T any](t *testing.T, v jsontext.Value) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(v, &out); err != nil {
		t.Fatalf("decoding %s: %v", v, err)
	}
	return out
}

const initialize = `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"claude-code","version":"2.1.336"}}`

func TestInitialize(t *testing.T) {
	tests := []struct {
		name, params, wantVersion string
	}{
		{"the version Claude Code sends", initialize, "2025-11-25"},
		{"a newer version is echoed", `{"protocolVersion":"2026-11-01","capabilities":{},"clientInfo":{"name":"x","version":"1"}}`, "2026-11-01"},
		{"no version given", `{"capabilities":{}}`, DefaultProtocolVersion},
		{"no params", "", DefaultProtocolVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := start(t, Catalog())
			r := s.call(1, "initialize", tt.params)
			if r.Error != nil {
				t.Fatalf("error %+v", r.Error)
			}
			got := decode[struct {
				ProtocolVersion string `json:"protocolVersion"`
				Capabilities    struct {
					Tools *struct{} `json:"tools"`
				} `json:"capabilities"`
				ServerInfo struct {
					Name    string `json:"name"`
					Version string `json:"version"`
				} `json:"serverInfo"`
			}](t, r.Result)
			if got.ProtocolVersion != tt.wantVersion {
				t.Errorf("protocolVersion = %q, want %q", got.ProtocolVersion, tt.wantVersion)
			}
			if got.Capabilities.Tools == nil {
				t.Error("capabilities has no tools")
			}
			if got.ServerInfo.Name != "continual-learning" || got.ServerInfo.Version != "1.2.3" {
				t.Errorf("serverInfo = %+v", got.ServerInfo)
			}
		})
	}
	t.Run("a version that is not a string", func(t *testing.T) {
		s := start(t, Catalog())
		if r := s.call(1, "initialize", `{"protocolVersion":20250618}`); r.Error == nil || r.Error.Code != codeInvalidParams {
			t.Errorf("got %+v, want error %d", r, codeInvalidParams)
		}
		s.alive()
	})
}

// listed is a tool as tools/list describes it.
type listed struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema jsontext.Value `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint    bool  `json:"readOnlyHint"`
		DestructiveHint *bool `json:"destructiveHint"`
		OpenWorldHint   *bool `json:"openWorldHint"`
	} `json:"annotations"`
}

// TestToolsList is a client's view of the catalog: five tools, each with a
// description and an input schema.
func TestToolsList(t *testing.T) {
	s := start(t, Catalog())
	s.call(1, "initialize", initialize)
	s.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	r := s.call(2, "tools/list", "")
	if r.Error != nil {
		t.Fatalf("error %+v", r.Error)
	}
	got := decode[struct {
		Tools []listed `json:"tools"`
	}](t, r.Result).Tools

	var names []string
	for _, tool := range got {
		names = append(names, tool.Name)
		if len(tool.Description) < 40 {
			t.Errorf("%s: description %q is too short to guide Claude", tool.Name, tool.Description)
		}
		if len(tool.Description) > 4096 {
			t.Errorf("%s: description has %d characters; Claude Code cuts it at 4,096", tool.Name, len(tool.Description))
		}
		schema := decode[struct {
			Type                 string                    `json:"type"`
			Properties           map[string]jsontext.Value `json:"properties"`
			Required             []string                  `json:"required"`
			AdditionalProperties *bool                     `json:"additionalProperties"`
		}](t, tool.InputSchema)
		if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
			t.Errorf("%s: schema %s, want an object that allows no other properties", tool.Name, tool.InputSchema)
		}
		for _, req := range schema.Required {
			if _, ok := schema.Properties[req]; !ok {
				t.Errorf("%s: required %q is not a property", tool.Name, req)
			}
		}
		for prop, def := range schema.Properties {
			if d := decode[struct {
				Description string `json:"description"`
			}](t, def); d.Description == "" {
				t.Errorf("%s: property %q has no description", tool.Name, prop)
			}
		}
		// Both hints default to true in MCP, so they must be given.
		if a := tool.Annotations; a.DestructiveHint == nil || *a.DestructiveHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s: want destructiveHint and openWorldHint given as false; no tool destroys anything or reaches outside the project", tool.Name)
		}
	}
	want := []string{"remember", "end", "recall", "guard", "audit"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Errorf("tools = %q, want %q", names, want)
	}
	for _, tool := range got {
		readOnly := tool.Name == "recall" || tool.Name == "audit"
		if tool.Annotations.ReadOnlyHint != readOnly {
			t.Errorf("%s: readOnlyHint = %v, want %v", tool.Name, tool.Annotations.ReadOnlyHint, readOnly)
		}
	}
	if err := s.close(); err != nil {
		t.Errorf("Serve returned %v at the end of input", err)
	}
}

// toolResult is the result of tools/call.
type toolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func (r toolResult) text() string {
	var b strings.Builder
	for _, c := range r.Content {
		b.WriteString(c.Text)
	}
	return b.String()
}

func TestStubToolsSayTheyAreNotBuilt(t *testing.T) {
	s := start(t, Catalog())
	for i, tt := range []struct{ tool, args string }{
		{"audit", `{}`},
	} {
		r := s.call(i, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, tt.tool, tt.args))
		if r.Error != nil {
			t.Fatalf("%s: error %+v", tt.tool, r.Error)
		}
		got := decode[toolResult](t, r.Result)
		if !got.IsError || !strings.Contains(got.text(), tt.tool) || !strings.Contains(got.text(), "not built yet") {
			t.Errorf("%s: result %+v, want an error result saying the tool is not built yet", tt.tool, got)
		}
	}
	if log := s.log.String(); log != "" {
		t.Errorf("log = %q, want nothing", log)
	}
}

// TestToolsWithoutAProject: remember, recall and end, served with no
// project folder, return an error result that says so.
func TestToolsWithoutAProject(t *testing.T) {
	s := start(t, Catalog())
	for i, tt := range []struct{ tool, args string }{
		{"remember", `{"kind":"rule","statement":"Use pnpm.","why":"The lockfile is pnpm's.","applies_to":"everywhere"}`},
		{"recall", `{"query":"pnpm"}`},
		{"end", `{"id":"L-k7q2m9","reason":"The branch was merged."}`},
		{"guard", `{"id":"L-k7q2m9","mode":"block"}`},
	} {
		r := s.call(i, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, tt.tool, tt.args))
		if r.Error != nil {
			t.Fatalf("%s: error %+v", tt.tool, r.Error)
		}
		if got := decode[toolResult](t, r.Result); !got.IsError || !strings.Contains(got.text(), "no project folder") {
			t.Errorf("%s: result %+v, want an error result about the project folder", tt.tool, got)
		}
	}
}

// TestToolsWithARelativeProject: a project folder that is not an absolute
// path is named in the error, not taken for none.
func TestToolsWithARelativeProject(t *testing.T) {
	for _, tool := range ForProject("proj", nil) {
		if tool.Name != "recall" {
			continue
		}
		_, err := tool.Call(t.Context(), []byte(`{"query":"pnpm"}`))
		if err == nil || !strings.Contains(err.Error(), `"proj"`) || !strings.Contains(err.Error(), "not an absolute path") {
			t.Errorf("recall with a relative project folder: %v", err)
		}
	}
}

func TestPingAndNotifications(t *testing.T) {
	s := start(t, Catalog())
	for _, n := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":3}}`,
		`{"jsonrpc":"2.0","method":"no/such/notification"}`,
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":7,"result":{}}`,
		`{"jsonrpc":"2.0","id":8,"error":{"code":1,"message":"x"}}`,
		``,
		`   `,
	} {
		s.send(n)
	}
	// The ping's answer must be the next line: nothing above gets a reply.
	s.alive()
	if log := s.log.String(); log != "" {
		t.Errorf("log = %q, want nothing", log)
	}
}

func TestIDsAreEchoedExactly(t *testing.T) {
	s := start(t, Catalog())
	for _, id := range []string{`0`, `-1`, `9007199254740993`, `"a"`, `""`, `"é\n\"x\""`, `"L-k7q2m9"`} {
		s.send(`{"jsonrpc":"2.0","id":` + id + `,"method":"ping"}`)
		if r := s.receive(); string(r.ID) != id || r.Error != nil {
			t.Errorf("ping with id %s: reply %+v", id, r)
		}
	}
}

// TestBadMessages: each bad message gets the right error, and the server
// stays up for the next one.
func TestBadMessages(t *testing.T) {
	tests := []struct {
		name, line string
		code       int
		id         string // the id the error must carry
	}{
		{"not JSON", `{"jsonrpc":`, codeParseError, "null"},
		{"invalid UTF-8", "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"p\xffng\"}", codeParseError, "null"},
		{"a duplicate member", `{"jsonrpc":"2.0","id":1,"id":2,"method":"ping"}`, codeParseError, "null"},
		{"trailing garbage", `{"jsonrpc":"2.0","id":1,"method":"ping"} x`, codeParseError, "null"},
		{"a batch", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, codeInvalidRequest, "null"},
		{"a string", `"ping"`, codeInvalidRequest, "null"},
		{"no jsonrpc member", `{"id":1,"method":"ping"}`, codeInvalidRequest, "1"},
		{"jsonrpc 1.0", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, codeInvalidRequest, "1"},
		{"a null id", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, codeInvalidRequest, "null"},
		{"an object id", `{"jsonrpc":"2.0","id":{"a":1},"method":"ping"}`, codeInvalidRequest, "null"},
		{"a fractional id", `{"jsonrpc":"2.0","id":1.5,"method":"ping"}`, codeInvalidRequest, "null"},
		{"no method", `{"jsonrpc":"2.0","id":1}`, codeInvalidRequest, "1"},
		{"a method that is not a string", `{"jsonrpc":"2.0","id":1,"method":5}`, codeInvalidRequest, "1"},
		{"too deep to parse", `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"a":` + strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000) + `}}`, codeParseError, "null"},
		{"an unknown method", `{"jsonrpc":"2.0","id":"x","method":"resources/list"}`, codeMethodNotFound, `"x"`},
		{"params that are not an object", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[1]}`, codeInvalidParams, "1"},
		{"params that are a list", `{"jsonrpc":"2.0","id":1,"method":"ping","params":[]}`, codeInvalidParams, "1"},
		{"params that are a string", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":"2025-11-25"}`, codeInvalidParams, "1"},
		{"a call with no name", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`, codeInvalidParams, "1"},
		{"an unknown tool", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"forget","arguments":{}}}`, codeInvalidParams, "1"},
		{"another server's tool name", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mcp__plugin_continual-learning_learnings__remember"}}`, codeInvalidParams, "1"},
		{"a tool name in other case", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"Remember"}}`, codeInvalidParams, "1"},
		{"a message over the limit", `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"` + strings.Repeat("a", MaxMessage) + `"}}`, codeInvalidRequest, "null"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := start(t, Catalog())
			s.send(tt.line)
			r := s.receive()
			if r.Error == nil || r.Error.Code != tt.code {
				t.Errorf("reply %+v, want error %d", r, tt.code)
			}
			if string(r.ID) != tt.id {
				t.Errorf("reply id %s, want %s", r.ID, tt.id)
			}
			s.alive()
			// A client that sends what the server cannot answer is worth a
			// line in errors.log: Claude Code may have changed.
			if log := s.log.String(); strings.Count(log, "\n") != 1 || !strings.Contains(log, fmt.Sprintf("code=%d", tt.code)) {
				t.Errorf("log = %q, want one line with code=%d", log, tt.code)
			}
		})
	}
}

// TestBadArguments: arguments Claude got wrong come back as an error result,
// which Claude reads and can correct, not as a protocol error.
func TestBadArguments(t *testing.T) {
	tests := []struct{ name, args, want string }{
		{"a list", `[1,2]`, "object"},
		{"a string", `"pnpm"`, "object"},
		{"null", `null`, "object"},
		{"1 MB", `{"query":"` + strings.Repeat("a", 1<<20) + `"}`, "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := start(t, Catalog())
			r := s.call(1, "tools/call", `{"name":"recall","arguments":`+tt.args+`}`)
			if r.Error != nil {
				t.Fatalf("protocol error %+v, want an error result", r.Error)
			}
			if got := decode[toolResult](t, r.Result); !got.IsError || !strings.Contains(got.text(), tt.want) {
				t.Errorf("result %+v, want an error result mentioning %q", got, tt.want)
			}
			s.alive()
			if log := s.log.String(); log != "" {
				t.Errorf("log = %q, want nothing: Claude reads the error and corrects its call", log)
			}
		})
	}
}

// TestToolFailures: a tool that fails or panics gives an error result, and
// a panic is logged once.
func TestToolFailures(t *testing.T) {
	tools := []Tool{
		{Name: "fails", Description: "Fails.", InputSchema: `{"type":"object","additionalProperties":false}`,
			Call: func(context.Context, jsontext.Value) (string, error) {
				return "", errors.New("the ledger has a line it cannot read")
			}},
		{Name: "panics", Description: "Panics.", InputSchema: `{"type":"object","additionalProperties":false}`,
			Call: func(context.Context, jsontext.Value) (string, error) { panic("boom") }},
		{Name: "works", Description: "Works.", InputSchema: `{"type":"object","additionalProperties":false}`,
			Call: func(_ context.Context, args jsontext.Value) (string, error) { return "got " + string(args), nil }},
	}
	s := start(t, tools)
	for i, tt := range []struct {
		tool, args string
		isError    bool
		want       string
	}{
		{"fails", `{}`, true, "cannot read"},
		{"panics", `{}`, true, "internal error"},
		{"works", `{"a":1}`, false, `got {"a":1}`},
		{"works", ``, false, `got {}`},
	} {
		params := fmt.Sprintf(`{"name":%q}`, tt.tool)
		if tt.args != "" {
			params = fmt.Sprintf(`{"name":%q,"arguments":%s}`, tt.tool, tt.args)
		}
		r := s.call(i, "tools/call", params)
		if r.Error != nil {
			t.Fatalf("%s: protocol error %+v", tt.tool, r.Error)
		}
		if got := decode[toolResult](t, r.Result); got.IsError != tt.isError || !strings.Contains(got.text(), tt.want) {
			t.Errorf("%s: result %+v, want isError %v and %q", tt.tool, got, tt.isError, tt.want)
		}
	}
	s.alive()
	if log := s.log.String(); strings.Count(log, "\n") != 1 || !strings.Contains(log, panicMessage) || !strings.Contains(log, "boom") || !strings.Contains(log, "tool=panics") {
		t.Errorf("log = %q, want one line about the panic", log)
	}
}

func TestLinesMayEndInCRLF(t *testing.T) {
	s := start(t, Catalog())
	s.send(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\r")
	if r := s.receive(); r.Error != nil {
		t.Errorf("reply %+v", r)
	}
}

// failingWriter is a stdout whose reader has gone.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestServeReturnsWhenItCannotWrite(t *testing.T) {
	s := &Server{Tools: Catalog()}
	err := s.Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), failingWriter{})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("Serve = %v, want the write error", err)
	}
}

func TestServeEndsAtEndOfInput(t *testing.T) {
	var out bytes.Buffer
	s := &Server{Tools: Catalog()}
	// The last line has no newline; it is still answered.
	if err := s.Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), &out); err != nil {
		t.Errorf("Serve = %v", err)
	}
	if out.String() != `{"jsonrpc":"2.0","id":1,"result":{}}`+"\n" {
		t.Errorf("output = %q", out.String())
	}
}

// FuzzServe sends anything as one message. The server never panics, never
// answers more than once, and every answer is one JSON-RPC response line.
func FuzzServe(f *testing.F) {
	for _, seed := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":` + initialize + `}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"recall","arguments":{"query":"x"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"a","method":"ping"}`,
		`[1]`, `{`, `null`, "\xff",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, message string) {
		var out, logged bytes.Buffer
		s := &Server{Tools: Catalog(), Log: slog.New(slog.NewTextHandler(&logged, nil))}
		if err := s.Serve(context.Background(), strings.NewReader(message), &out); err != nil {
			t.Fatalf("Serve = %v", err)
		}
		if strings.Contains(logged.String(), panicMessage) {
			t.Fatalf("a tool panicked: %s", logged.String())
		}
		lines := strings.Count(message, "\n") + 1
		answers := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		if out.Len() == 0 {
			return
		}
		if len(answers) > lines {
			t.Fatalf("%d answers to %d lines", len(answers), lines)
		}
		for _, a := range answers {
			var r reply
			if err := json.Unmarshal([]byte(a), &r, json.RejectUnknownMembers(true)); err != nil || r.JSONRPC != "2.0" || (r.Result == nil) == (r.Error == nil) {
				t.Fatalf("answer %q is not a JSON-RPC response (%v)", a, err)
			}
		}
	})
}

// TestServeRefusesBadTools: a catalog mistake stops the server before it
// answers anything, rather than showing Claude a broken tool.
func TestServeRefusesBadTools(t *testing.T) {
	call := func(context.Context, jsontext.Value) (string, error) { return "", nil }
	schema := `{"type":"object","additionalProperties":false}`
	tests := []struct {
		name  string
		tools []Tool
	}{
		{"two tools with one name", []Tool{{Name: "a", InputSchema: schema, Call: call}, {Name: "a", InputSchema: schema, Call: call}}},
		{"a tool with no name", []Tool{{InputSchema: schema, Call: call}}},
		{"a tool with no handler", []Tool{{Name: "a", InputSchema: schema}}},
		{"a schema that is not JSON", []Tool{{Name: "a", InputSchema: `{"type":`, Call: call}}},
		{"a schema that is not an object", []Tool{{Name: "a", InputSchema: `"object"`, Call: call}}},
		{"no schema", []Tool{{Name: "a", Call: call}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			s := &Server{Tools: tt.tools}
			if err := s.Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out); err == nil {
				t.Error("Serve = nil, want an error")
			}
			if out.Len() > 0 {
				t.Errorf("the server answered %q", out.String())
			}
		})
	}
}

func TestServeStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	s := &Server{Tools: Catalog()}
	if err := s.Serve(ctx, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out); !errors.Is(err, context.Canceled) {
		t.Errorf("Serve = %v, want context.Canceled", err)
	}
}

// TestClaudeCodeSession replays what Claude Code 2.1.336 sent the tool
// server in a real session, in testdata/claude-code-session.jsonl. It first
// asks for server/discover, from MCP 2026-07-28, and on "method not found"
// falls back to initialize with 2025-11-25. That answer is expected, so it
// is not logged.
func TestClaudeCodeSession(t *testing.T) {
	data, err := os.ReadFile("testdata/claude-code-session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var out, logged bytes.Buffer
	s := &Server{Name: "continual-learning", Version: "1.2.3", Tools: ForProject(t.TempDir(), nil), Log: slog.New(slog.NewTextHandler(&logged, nil))}
	if err := s.Serve(context.Background(), bytes.NewReader(data), &out); err != nil {
		t.Fatalf("Serve = %v", err)
	}
	var answers []reply
	for line := range strings.Lines(out.String()) {
		var r reply
		if err := json.Unmarshal([]byte(line), &r, json.RejectUnknownMembers(true)); err != nil {
			t.Fatalf("the server wrote %q: %v", line, err)
		}
		answers = append(answers, r)
	}
	if len(answers) != 4 {
		t.Fatalf("%d answers, want 4:\n%s", len(answers), out.String())
	}
	if r := answers[0]; string(r.ID) != `"server-discover-probe-1"` || r.Error == nil || r.Error.Code != codeMethodNotFound {
		t.Errorf("server/discover: %+v, want method not found", r)
	}
	if got := decode[struct {
		ProtocolVersion string `json:"protocolVersion"`
	}](t, answers[1].Result); string(answers[1].ID) != "0" || got.ProtocolVersion != "2025-11-25" {
		t.Errorf("initialize: id %s, version %q", answers[1].ID, got.ProtocolVersion)
	}
	if got := decode[struct {
		Tools []listed `json:"tools"`
	}](t, answers[2].Result); string(answers[2].ID) != "1" || len(got.Tools) != 5 {
		t.Errorf("tools/list: id %s, %d tools", answers[2].ID, len(got.Tools))
	}
	if got := decode[toolResult](t, answers[3].Result); string(answers[3].ID) != "2" || got.IsError || !strings.Contains(got.text(), "No learning matches") {
		t.Errorf("tools/call: id %s, %+v", answers[3].ID, got)
	}
	if logged.Len() > 0 {
		t.Errorf("log = %q, want nothing", logged.String())
	}
}

// endless is a reader of n bytes of 'a' and then a newline, made up as it
// is read, so that the test itself holds none of it.
type endless struct{ n int }

func (e *endless) Read(p []byte) (int, error) {
	if e.n < 0 {
		return 0, io.EOF
	}
	if e.n == 0 {
		p[0] = '\n'
		e.n--
		return 1, nil
	}
	k := min(len(p), e.n)
	for i := range k {
		p[i] = 'a'
	}
	e.n -= k
	return k, nil
}

// TestLongLineIsNotHeld: a line of 64 MiB is answered with an error while
// the server holds at most MaxMessage of it, and the next message is
// answered as usual.
func TestLongLineIsNotHeld(t *testing.T) {
	var out bytes.Buffer
	s := &Server{Tools: Catalog()}
	in := io.MultiReader(&endless{n: 64 << 20}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := s.Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("Serve = %v", err)
	}
	runtime.ReadMemStats(&after)
	// Growing a slice to MaxMessage in steps allocates about five times
	// MaxMessage in all; holding the whole line would take hundreds of MiB.
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 8*MaxMessage {
		t.Errorf("the server allocated %d MiB reading a 64 MiB line; want at most %d MiB", allocated>>20, 8*MaxMessage>>20)
	}
	want := `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"the message is larger than 4194304 bytes"}}` + "\n" +
		`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"
	if out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}
