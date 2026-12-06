package main

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	initializeRequest = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"claude-code","version":"2.1.336"}}}`
	initialized       = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	listRequest       = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	callRequest       = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recall","arguments":{"query":"pnpm"}}}`
)

// response is one line the tool server wrote.
type response struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Result  struct {
		ProtocolVersion string `json:"protocolVersion"`
		Tools           []struct {
			Name string `json:"name"`
		} `json:"tools"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func parseResponse(t *testing.T, line string) response {
	t.Helper()
	var r response
	if err := json.Unmarshal([]byte(line), &r); err != nil {
		t.Fatalf("the server wrote %q: %v", line, err)
	}
	if r.JSONRPC != "2.0" || r.Error != nil {
		t.Fatalf("the server wrote %q, want a result", line)
	}
	return r
}

// checkSession checks the answers to initializeRequest, listRequest and
// callRequest, in that order.
func checkSession(t *testing.T, lines []string) {
	t.Helper()
	if len(lines) != 3 {
		t.Fatalf("%d answers %q, want 3", len(lines), lines)
	}
	if r := parseResponse(t, lines[0]); string(r.ID) != "0" || r.Result.ProtocolVersion != "2025-11-25" {
		t.Errorf("initialize: %s", lines[0])
	}
	r := parseResponse(t, lines[1])
	var names []string
	for _, tool := range r.Result.Tools {
		names = append(names, tool.Name)
	}
	if string(r.ID) != "1" || fmt.Sprint(names) != "[remember end recall guard audit]" {
		t.Errorf("tools/list: id %s, tools %q", r.ID, names)
	}
	if r := parseResponse(t, lines[2]); string(r.ID) != "2" || r.Result.IsError || !strings.Contains(lines[2], "No learning matches") {
		t.Errorf("tools/call: %s, want recall's empty result", lines[2])
	}
}

func TestRunMCP(t *testing.T) {
	project := t.TempDir()
	input := strings.Join([]string{initializeRequest, initialized, listRequest, callRequest}, "\n") + "\n"
	var stdout, stderr bytes.Buffer
	code := run([]string{"mcp"}, strings.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
	if code != 0 || stderr.Len() > 0 {
		t.Fatalf("exit %d, stderr %q; want 0 and nothing", code, stderr.String())
	}
	checkSession(t, strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n"))
	if log := errorLog(t, project); log != "" {
		t.Errorf("errors.log = %q, want none", log)
	}
}

func TestRunMCPLogsAWriteFailure(t *testing.T) {
	project := t.TempDir()
	var stderr bytes.Buffer
	code := run([]string{"mcp"}, strings.NewReader(listRequest+"\n"), failingWriter{}, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if log := errorLog(t, project); strings.Count(log, "\n") != 1 || !strings.Contains(log, errClosed.Error()) {
		t.Errorf("errors.log = %q, want one line naming the write error", log)
	}
}

// TestMCPOverStdio runs the built binary the way Claude Code runs the tool
// server: one request at a time on stdin, each answer read from stdout
// before the next request, and stdin closed at the end of the session.
func TestMCPOverStdio(t *testing.T) {
	bin := buildBinary(t)
	project := t.TempDir()
	cmd := exec.CommandContext(t.Context(), bin, "mcp")
	cmd.Env = []string{"CLAUDE_PROJECT_DIR=" + project}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := make(chan string)
	go func() {
		defer close(lines)
		r := bufio.NewReader(stdout)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			lines <- strings.TrimSuffix(line, "\n")
		}
	}()
	next := func() string {
		t.Helper()
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("the server closed stdout; stderr %q", stderr.String())
			}
			return line
		case <-time.After(10 * time.Second):
			t.Fatal("no answer within 10 seconds")
			return ""
		}
	}

	var got []string
	for _, request := range []string{initializeRequest, initialized, listRequest, callRequest} {
		if _, err := io.WriteString(stdin, request+"\n"); err != nil {
			t.Fatal(err)
		}
		if request != initialized {
			got = append(got, next())
		}
	}
	checkSession(t, got)

	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if line, ok := <-lines; ok {
		t.Errorf("the server wrote %q after the last answer", line)
	}
	if err := cmd.Wait(); err != nil || stderr.Len() > 0 {
		t.Errorf("the server ended with %v and stderr %q; want exit 0 and nothing", err, stderr.String())
	}
	if log := errorLog(t, project); log != "" {
		t.Errorf("errors.log = %q, want none", log)
	}
}
