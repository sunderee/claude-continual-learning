package hook

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden answers in testdata/answers")

// Budgets for tests. A test that needs the budget to run out uses the short
// one, so it stays quick. Every other test uses the long one, so a slow
// machine with the race detector on cannot run out of budget and turn an
// answer into no answer.
const (
	shortBudget = 50 * time.Millisecond
	longBudget  = 10 * time.Second
)

// run runs a Dispatcher with handlers h on input and returns what it wrote
// to stdout and to its log.
func run(tb testing.TB, h Handlers, input io.Reader) (stdout, log string) {
	tb.Helper()
	return runWithin(tb, longBudget, h, input)
}

// runWithin is run with the given budget.
func runWithin(tb testing.TB, budget time.Duration, h Handlers, input io.Reader) (stdout, log string) {
	tb.Helper()
	var out, logged bytes.Buffer
	d := Dispatcher{Handlers: h, Budget: budget, Log: slog.New(slog.NewTextHandler(&logged, nil))}
	d.Run(context.Background(), input, &out)
	return out.String(), logged.String()
}

// logLines checks that log holds exactly n lines.
func logLines(t *testing.T, log string, n int) {
	t.Helper()
	if got := strings.Count(log, "\n"); got != n || (n > 0 && !strings.HasSuffix(log, "\n")) {
		t.Errorf("log has %d lines, want %d:\n%s", got, n, log)
	}
}

// answering returns handlers that answer every event with a, and record
// each event they get in seen.
func answering(a Answer, seen *[]Event) Handlers {
	var mu sync.Mutex
	note := func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		*seen = append(*seen, e)
	}
	return Handlers{
		SessionStart:       func(_ context.Context, e *SessionStart) (Answer, error) { note(e); return a, nil },
		UserPromptSubmit:   func(_ context.Context, e *UserPromptSubmit) (Answer, error) { note(e); return a, nil },
		PreToolUse:         func(_ context.Context, e *PreToolUse) (Answer, error) { note(e); return a, nil },
		PostToolUse:        func(_ context.Context, e *PostToolUse) (Answer, error) { note(e); return a, nil },
		PostToolUseFailure: func(_ context.Context, e *PostToolUseFailure) (Answer, error) { note(e); return a, nil },
		Stop:               func(_ context.Context, e *Stop) (Answer, error) { note(e); return a, nil },
		InstructionsLoaded: func(_ context.Context, e *InstructionsLoaded) error { note(e); return nil },
		SessionEnd:         func(_ context.Context, e *SessionEnd) error { note(e); return nil },
	}
}

// TestRunRoutesEachPayload hands every recorded event to the handler for
// its event, and to no other.
func TestRunRoutesEachPayload(t *testing.T) {
	for _, p := range payloads {
		t.Run(p.name, func(t *testing.T) {
			var seen []Event
			out, log := run(t, answering(Answer{}, &seen), bytes.NewReader(readPayload(t, p.name)))
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			logLines(t, log, 0)
			if len(seen) != 1 {
				t.Fatalf("handlers got %d events, want 1", len(seen))
			}
			if got := seen[0].common().HookEventName; got != p.event {
				t.Errorf("the %s handler got the event", got)
			}
		})
	}
}

func TestRunWithoutHandlers(t *testing.T) {
	for _, p := range payloads {
		out, log := run(t, Handlers{}, bytes.NewReader(readPayload(t, p.name)))
		if out != "" || log != "" {
			t.Errorf("%s: stdout %q, log %q; want neither", p.name, out, log)
		}
	}
}

// sample is answer text with characters JSON must escape and some it must
// not.
const sample = "Rule L-k7q2m9: run \"make test\" before <commit> & push.\nSecond line\twith a tab, café and 🚀."

func TestAnswersMatchGoldenFiles(t *testing.T) {
	tests := []struct {
		golden, payload string
		answer          Answer
	}{
		{"session-start-context", "session-start-startup", AddContext(sample)},
		{"user-prompt-submit-context", "user-prompt-submit", AddContext(sample)},
		{"post-tool-use-context", "post-tool-use-read", AddContext(sample)},
		{"post-tool-use-failure-context", "post-tool-use-failure-bash", AddContext(sample)},
		{"pre-tool-use-allow", "pre-tool-use-mcp", Allow()},
		{"pre-tool-use-deny", "pre-tool-use-edit", Deny(sample)},
		{"stop-continue", "stop-first", Continue(sample)},
	}
	for _, tt := range tests {
		t.Run(tt.golden, func(t *testing.T) {
			var seen []Event
			out, log := run(t, answering(tt.answer, &seen), bytes.NewReader(readPayload(t, tt.payload)))
			logLines(t, log, 0)
			path := filepath.Join("testdata", "answers", tt.golden+".json")
			if *update {
				if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if out != string(want) {
				t.Errorf("stdout:\n%s\nwant (from %s):\n%s", out, path, want)
			}
		})
	}
}

func TestAnswerTextIsKeptExactly(t *testing.T) {
	for _, text := range []string{sample, "x", strings.Repeat("long ", 3000), "</script>\u2028\u2029", "\x00\x1f\x7f"} {
		var seen []Event
		out, _ := run(t, answering(AddContext(text), &seen), bytes.NewReader(readPayload(t, "user-prompt-submit")))
		var got struct {
			HookSpecificOutput struct {
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("stdout %q is not JSON: %v", out, err)
		}
		if got.HookSpecificOutput.AdditionalContext != text {
			t.Errorf("additionalContext = %q, want %q", got.HookSpecificOutput.AdditionalContext, text)
		}
	}
}

func TestAnswerTextWithInvalidUTF8IsRepaired(t *testing.T) {
	var seen []Event
	out, log := run(t, answering(Deny("bad \xff byte"), &seen), bytes.NewReader(readPayload(t, "pre-tool-use-bash")))
	logLines(t, log, 0)
	if !strings.Contains(out, `"permissionDecisionReason":"bad `+"\uFFFD"+` byte"`) {
		t.Errorf("stdout = %q, want the reason with U+FFFD for the bad byte", out)
	}
}

func TestEmptyContextIsNoAnswer(t *testing.T) {
	var seen []Event
	out, log := run(t, answering(AddContext(""), &seen), bytes.NewReader(readPayload(t, "session-start-startup")))
	if out != "" || log != "" {
		t.Errorf("stdout %q, log %q; want neither", out, log)
	}
}

// TestAnswersRefusedForTheWrongEvent: an answer the event cannot take is
// dropped and logged, so a handler's mistake never reaches Claude Code.
func TestAnswersRefusedForTheWrongEvent(t *testing.T) {
	tests := []struct {
		name, payload string
		answer        Answer
		want          string
	}{
		{"deny at SessionStart", "session-start-startup", Deny("x"), "SessionStart"},
		{"allow at PostToolUse", "post-tool-use-bash", Allow(), "PostToolUse"},
		{"context at PreToolUse", "pre-tool-use-bash", AddContext("x"), "PreToolUse"},
		{"context at Stop", "stop-first", AddContext("x"), "Stop"},
		{"continue at UserPromptSubmit", "user-prompt-submit", Continue("x"), "UserPromptSubmit"},
		{"continue at PreToolUse", "pre-tool-use-read", Continue("x"), "PreToolUse"},
		{"deny without a reason", "pre-tool-use-bash", Deny(""), "reason"},
		{"deny with a blank reason", "pre-tool-use-bash", Deny(" \n\t"), "reason"},
		{"continue without a reason", "stop-first", Continue(""), "reason"},
		{"continue when stop_hook_active", "stop-second", Continue("x"), "stop_hook_active"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen []Event
			out, log := run(t, answering(tt.answer, &seen), bytes.NewReader(readPayload(t, tt.payload)))
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			logLines(t, log, 1)
			if !strings.Contains(log, tt.want) {
				t.Errorf("log %q does not mention %q", log, tt.want)
			}
		})
	}
}

// TestRunFailsOpen: whatever a handler does wrong, the hook writes nothing
// and logs one line.
func TestRunFailsOpen(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	const timedOut = "no answer within"
	tests := []struct {
		name    string
		handler func(context.Context, *UserPromptSubmit) (Answer, error)
		want    string
	}{
		{"returns an error", func(context.Context, *UserPromptSubmit) (Answer, error) {
			return Answer{}, errors.New("disk on fire")
		}, "disk on fire"},
		{"returns an answer and an error", func(context.Context, *UserPromptSubmit) (Answer, error) {
			return AddContext("half done"), errors.New("then failed")
		}, "then failed"},
		{"panics with a string", func(context.Context, *UserPromptSubmit) (Answer, error) {
			panic("boom")
		}, "boom"},
		{"panics with an error", func(context.Context, *UserPromptSubmit) (Answer, error) {
			panic(fmt.Errorf("wrapped: %w", io.ErrUnexpectedEOF))
		}, "unexpected EOF"},
		{"panics with nil", func(context.Context, *UserPromptSubmit) (Answer, error) {
			panic(nil) //nolint:govet // deliberate: Run must survive a nil panic too
		}, "panic"},
		{"indexes out of range", func(context.Context, *UserPromptSubmit) (Answer, error) {
			var s []int
			return AddContext(fmt.Sprint(s[3])), nil //nolint:gosec,govet // deliberate: the index is out of range
		}, "index out of range"},
		{"hangs and ignores the context", func(context.Context, *UserPromptSubmit) (Answer, error) {
			<-release
			return AddContext("too late"), nil
		}, timedOut},
		{"answers when the context ends", func(ctx context.Context, _ *UserPromptSubmit) (Answer, error) {
			<-ctx.Done()
			return AddContext("too late"), nil
		}, timedOut},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			budget := longBudget
			if tt.want == timedOut {
				budget = shortBudget
			}
			start := time.Now()
			out, log := runWithin(t, budget, Handlers{UserPromptSubmit: tt.handler}, bytes.NewReader(readPayload(t, "user-prompt-submit")))
			if elapsed := time.Since(start); elapsed > budget+time.Second {
				t.Errorf("Run took %v with a budget of %v", elapsed, budget)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			logLines(t, log, 1)
			for _, want := range []string{"level=ERROR", "event=UserPromptSubmit", tt.want} {
				if !strings.Contains(log, want) {
					t.Errorf("log %q does not contain %q", log, want)
				}
			}
		})
	}
}

func TestRunFailsOpenForEventsWithoutAnswers(t *testing.T) {
	h := Handlers{
		InstructionsLoaded: func(context.Context, *InstructionsLoaded) error { return errors.New("audit failed") },
		SessionEnd:         func(context.Context, *SessionEnd) error { panic("prune failed") },
	}
	for name, want := range map[string]string{"instructions-loaded-session-start": "audit failed", "session-end": "prune failed"} {
		out, log := run(t, h, bytes.NewReader(readPayload(t, name)))
		if out != "" {
			t.Errorf("%s: stdout = %q, want nothing", name, out)
		}
		logLines(t, log, 1)
		if !strings.Contains(log, want) {
			t.Errorf("%s: log %q does not contain %q", name, log, want)
		}
	}
}

// TestRunRefusesBadInput: input that is not an event reaches no handler,
// writes nothing and logs one line, except an unknown event, which is
// tolerated in silence.
func TestRunRefusesBadInput(t *testing.T) {
	for _, tt := range badInputs {
		t.Run(tt.name, func(t *testing.T) {
			var seen []Event
			out, log := run(t, answering(AddContext("x"), &seen), strings.NewReader(tt.input))
			if len(seen) > 0 {
				t.Errorf("a handler got %#v", seen[0])
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			want := 1
			if errors.Is(tt.is, ErrUnknownEvent) {
				want = 0
			}
			logLines(t, log, want)
		})
	}
}

// bigPrompt is a UserPromptSubmit event of exactly size bytes.
func bigPrompt(size int) string {
	const head, tail = `{"hook_event_name":"UserPromptSubmit","prompt":"`, `"}`
	return head + strings.Repeat("a", size-len(head)-len(tail)) + tail
}

func TestRunPayloadSizeLimit(t *testing.T) {
	tests := []struct {
		name    string
		size    int
		handled bool
	}{
		{"at the limit", MaxPayload, true},
		{"one byte over", MaxPayload + 1, false},
		{"10 MB", 10 << 20, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen []Event
			_, log := run(t, answering(Answer{}, &seen), strings.NewReader(bigPrompt(tt.size)))
			if got := len(seen) == 1; got != tt.handled {
				t.Errorf("handled = %v, want %v", got, tt.handled)
			}
			if tt.handled {
				logLines(t, log, 0)
			} else {
				logLines(t, log, 1)
				if !strings.Contains(log, "larger than") {
					t.Errorf("log %q does not say the input was too large", log)
				}
			}
		})
	}
}

// endless is a reader that never ends and counts what it gave.
type endless struct{ n int }

func (r *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	r.n += len(p)
	return len(p), nil
}

func TestRunReadsAtMostMaxPayload(t *testing.T) {
	r := &endless{}
	out, log := run(t, Handlers{}, r)
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
	logLines(t, log, 1)
	if r.n > MaxPayload+1 {
		t.Errorf("read %d bytes, want at most %d", r.n, MaxPayload+1)
	}
}

// blocked is a reader whose Read waits until the test ends, like a stdin
// that is never closed.
type blocked struct{ release chan struct{} }

func (r blocked) Read([]byte) (int, error) {
	<-r.release
	return 0, io.EOF
}

func TestRunGivesUpOnStdinThatNeverEnds(t *testing.T) {
	r := blocked{release: make(chan struct{})}
	t.Cleanup(func() { close(r.release) })
	start := time.Now()
	out, log := runWithin(t, shortBudget, Handlers{}, r)
	if elapsed := time.Since(start); elapsed > shortBudget+time.Second {
		t.Errorf("Run took %v with a budget of %v", elapsed, shortBudget)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
	logLines(t, log, 1)
	if !strings.Contains(log, "no answer within") {
		t.Errorf("log %q does not say the budget ran out", log)
	}
}

// failingWriter is a stdout that cannot be written.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestRunLogsAnAnswerItCannotWrite(t *testing.T) {
	var logged bytes.Buffer
	var seen []Event
	d := Dispatcher{Handlers: answering(AddContext("x"), &seen), Budget: longBudget, Log: slog.New(slog.NewTextHandler(&logged, nil))}
	d.Run(context.Background(), bytes.NewReader(readPayload(t, "session-start-startup")), failingWriter{})
	logLines(t, logged.String(), 1)
	if !strings.Contains(logged.String(), "broken pipe") {
		t.Errorf("log %q does not name the write error", logged.String())
	}
}

func TestRunDefaults(t *testing.T) {
	var d Dispatcher // no handlers, no budget, no log
	var out bytes.Buffer
	d.Run(context.Background(), strings.NewReader("not json"), &out)
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
}

// FuzzRun feeds anything to a dispatcher whose handlers answer with text
// taken from the event. Whatever the input, the output is nothing or one
// line holding one JSON object, the log has at most one line, and nothing
// panics.
func FuzzRun(f *testing.F) {
	for _, p := range payloads {
		f.Add(string(readPayload(f, p.name)))
	}
	for _, b := range badInputs {
		if len(b.input) < 1000 {
			f.Add(b.input)
		}
	}
	h := Handlers{
		SessionStart:     func(_ context.Context, e *SessionStart) (Answer, error) { return AddContext(e.Source), nil },
		UserPromptSubmit: func(_ context.Context, e *UserPromptSubmit) (Answer, error) { return AddContext(e.Prompt), nil },
		PreToolUse: func(_ context.Context, e *PreToolUse) (Answer, error) {
			if strings.HasPrefix(e.ToolName, "mcp__") {
				return Allow(), nil
			}
			return Deny(e.ToolName + string(e.ToolInput)), nil
		},
		PostToolUse: func(_ context.Context, e *PostToolUse) (Answer, error) {
			return AddContext(string(e.ToolResponse)), nil
		},
		PostToolUseFailure: func(_ context.Context, e *PostToolUseFailure) (Answer, error) { return AddContext(e.Error), nil },
		Stop:               func(_ context.Context, e *Stop) (Answer, error) { return Continue(e.SessionID), nil },
	}
	f.Fuzz(func(t *testing.T, input string) {
		var out bytes.Buffer
		logged := &records{}
		d := Dispatcher{Handlers: h, Budget: longBudget, Log: slog.New(logged)}
		d.Run(context.Background(), strings.NewReader(input), &out)
		if len(logged.messages) > 1 {
			t.Fatalf("logged %d records: %q", len(logged.messages), logged.messages)
		}
		if slices.Contains(logged.messages, panicMessage) {
			t.Fatalf("the dispatcher panicked on %q", input)
		}
		if out.Len() == 0 {
			return
		}
		line, rest, ok := strings.Cut(out.String(), "\n")
		if !ok || rest != "" {
			t.Fatalf("stdout is not one line: %q", out.String())
		}
		var answer map[string]any
		if err := json.Unmarshal([]byte(line), &answer); err != nil {
			t.Fatalf("stdout is not a JSON object: %v\n%s", err, line)
		}
	})
}

// records is a slog handler that keeps each record's message.
type records struct {
	mu       sync.Mutex
	messages []string
}

func (*records) Enabled(context.Context, slog.Level) bool { return true }
func (r *records) WithAttrs([]slog.Attr) slog.Handler     { return r }
func (r *records) WithGroup(string) slog.Handler          { return r }

func (r *records) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, rec.Message)
	return nil
}

func BenchmarkRun(b *testing.B) {
	var events [][]byte
	for _, p := range payloads {
		events = append(events, readPayload(b, p.name))
	}
	var seen []Event
	d := Dispatcher{Handlers: answering(Answer{}, &seen), Log: slog.New(slog.DiscardHandler)}
	for b.Loop() {
		seen = seen[:0]
		for _, e := range events {
			d.Run(context.Background(), bytes.NewReader(e), io.Discard)
		}
	}
}
