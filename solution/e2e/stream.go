package e2e

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// report is what one headless session printed with --output-format
// stream-json --verbose: one JSON object per line.
type report struct {
	version string            // the Claude Code version
	servers map[string]string // each MCP server's status at startup, by name
	hooks   []hookRun         // the hooks that ran, in order
	calls   []toolCall        // the tools Claude called, in order
	denials []denial          // the calls Claude Code denied
	answer  string            // Claude's final answer
	isError bool              // the session ended in an error
	subtype string            // how the session ended, such as success
}

type hookRun struct {
	event  string // such as SessionStart
	name   string // such as SessionStart:startup
	stdout string
}

type toolCall struct {
	id      string
	name    string
	input   jsontext.Value
	result  string // the text of the result
	isError bool
}

type denial struct {
	tool   string
	input  jsontext.Value
	reason string // the text Claude was given instead of a result
}

// call returns the first call of the named tool.
func (r *report) call(tool string) (toolCall, bool) {
	i := slices.IndexFunc(r.calls, func(c toolCall) bool { return c.name == tool })
	if i < 0 {
		return toolCall{}, false
	}
	return r.calls[i], true
}

// denied returns the first denied call of the named tool.
func (r *report) denied(tool string) (denial, bool) {
	i := slices.IndexFunc(r.denials, func(d denial) bool { return d.tool == tool })
	if i < 0 {
		return denial{}, false
	}
	return r.denials[i], true
}

// hookOutputs returns what each hook that ran for event printed, in order.
func (r *report) hookOutputs(event string) []string {
	var out []string
	for _, h := range r.hooks {
		if h.event == event {
			out = append(out, h.stdout)
		}
	}
	return out
}

// errNoResult means the stream ended before the session's result: the
// session was cut off or never started.
var errNoResult = errors.New("the session printed no result")

// parseStream reads a session's stream-json output. Line types and fields
// it does not use are skipped. A line it cannot read, a stream with no
// result or with two, or a known line in an unexpected shape is an error:
// a scenario must not pass on a session it misread.
func parseStream(in io.Reader) (*report, error) {
	r := &report{servers: map[string]string{}}
	byID := map[string]int{} // tool call id to its index in r.calls
	results := 0
	br := bufio.NewReader(in)
	for n := 1; ; n++ {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			if perr := r.parseLine(line, byID, &results); perr != nil {
				return nil, fmt.Errorf("stream line %d: %w", n, perr)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if results == 0 {
		return nil, errNoResult
	}
	return r, nil
}

func (r *report) parseLine(line []byte, byID map[string]int, results *int) error {
	var head struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return err
	}
	switch {
	case head.Type == "":
		return errors.New("the line has no type")
	case head.Type == "system" && head.Subtype == "init":
		var init struct {
			Version string `json:"claude_code_version"`
			Servers []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"mcp_servers"`
		}
		if err := json.Unmarshal(line, &init); err != nil {
			return err
		}
		r.version = init.Version
		for _, s := range init.Servers {
			r.servers[s.Name] = s.Status
		}
	case head.Type == "system" && head.Subtype == "hook_response":
		var h struct {
			Event  string `json:"hook_event"`
			Name   string `json:"hook_name"`
			Stdout string `json:"stdout"`
		}
		if err := json.Unmarshal(line, &h); err != nil {
			return err
		}
		r.hooks = append(r.hooks, hookRun{event: h.Event, name: h.Name, stdout: h.Stdout})
	case head.Type == "assistant" || head.Type == "user":
		return r.parseTurn(head.Type, line, byID)
	case head.Type == "result":
		*results++
		if *results > 1 {
			return errors.New("a second result")
		}
		var res struct {
			Subtype string  `json:"subtype"`
			IsError bool    `json:"is_error"`
			Result  *string `json:"result"`
			Denials []struct {
				Tool  string         `json:"tool_name"`
				ID    string         `json:"tool_use_id"`
				Input jsontext.Value `json:"tool_input"`
			} `json:"permission_denials"`
		}
		if err := json.Unmarshal(line, &res); err != nil {
			return err
		}
		if res.Result == nil {
			return errors.New("the result has no text")
		}
		r.subtype, r.isError, r.answer = res.Subtype, res.IsError, *res.Result
		for _, d := range res.Denials {
			reason := ""
			if i, ok := byID[d.ID]; ok {
				reason = r.calls[i].result
			}
			r.denials = append(r.denials, denial{tool: d.Tool, input: d.Input, reason: reason})
		}
	}
	return nil
}

// parseTurn reads an assistant line for its tool calls and a user line for
// their results.
func (r *report) parseTurn(kind string, line []byte, byID map[string]int) error {
	var turn struct {
		Message struct {
			Content jsontext.Value `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &turn); err != nil {
		return err
	}
	content := turn.Message.Content
	if kind == "user" && content.Kind() == '"' {
		return nil // a prompt as plain text
	}
	var blocks []jsontext.Value
	if err := json.Unmarshal(content, &blocks); err != nil {
		return fmt.Errorf("the %s message's content: %w", kind, err)
	}
	for _, b := range blocks {
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(b, &head); err != nil {
			return err
		}
		switch {
		case kind == "assistant" && head.Type == "tool_use":
			var use struct {
				ID    string         `json:"id"`
				Name  string         `json:"name"`
				Input jsontext.Value `json:"input"`
			}
			if err := json.Unmarshal(b, &use); err != nil {
				return err
			}
			if use.ID == "" || use.Name == "" {
				return errors.New("a tool call with no id or no name")
			}
			byID[use.ID] = len(r.calls)
			r.calls = append(r.calls, toolCall{id: use.ID, name: use.Name, input: use.Input})
		case kind == "user" && head.Type == "tool_result":
			var res struct {
				ID      string         `json:"tool_use_id"`
				Content jsontext.Value `json:"content"`
				IsError bool           `json:"is_error"`
			}
			if err := json.Unmarshal(b, &res); err != nil {
				return err
			}
			text, err := resultText(res.Content)
			if err != nil {
				return err
			}
			if i, ok := byID[res.ID]; ok {
				r.calls[i].result, r.calls[i].isError = text, res.IsError
			}
		}
	}
	return nil
}

// resultText returns the text of a tool result: a string, or a list of
// content blocks whose text blocks are joined.
func resultText(v jsontext.Value) (string, error) {
	switch v.Kind() {
	case 0, 'n':
		return "", nil
	case '"':
		var s string
		err := json.Unmarshal(v, &s)
		return s, err
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(v, &blocks); err != nil {
		return "", fmt.Errorf("a tool result's content: %w", err)
	}
	var b strings.Builder
	for _, block := range blocks {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	return b.String(), nil
}
