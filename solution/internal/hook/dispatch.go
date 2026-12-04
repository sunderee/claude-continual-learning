package hook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"
)

// MaxPayload is the largest event Run reads, in bytes. Events are mostly a
// few kilobytes; the largest carry a file's content or a tool's output, which
// Claude Code bounds well below this.
const MaxPayload = 4 << 20

// DefaultBudget is how long Run waits for an answer when the dispatcher sets
// no budget: well inside the 1.5 seconds Claude Code gives SessionEnd hooks,
// and twenty times the 50 ms a call should take.
const DefaultBudget = time.Second

// ErrTooLarge is the error for an event longer than MaxPayload.
var ErrTooLarge = fmt.Errorf("hook: the event is larger than %d bytes", MaxPayload)

// The messages of the log records Run writes.
const (
	failedMessage = "hook failed"
	panicMessage  = "hook panicked"
)

// Handlers holds one function per event. A nil function means the event
// needs nothing. InstructionsLoaded and SessionEnd take no answer, because
// Claude Code ignores what their hooks print.
type Handlers struct {
	SessionStart       func(context.Context, *SessionStart) (Answer, error)
	UserPromptSubmit   func(context.Context, *UserPromptSubmit) (Answer, error)
	PreToolUse         func(context.Context, *PreToolUse) (Answer, error)
	PostToolUse        func(context.Context, *PostToolUse) (Answer, error)
	PostToolUseFailure func(context.Context, *PostToolUseFailure) (Answer, error)
	Stop               func(context.Context, *Stop) (Answer, error)
	InstructionsLoaded func(context.Context, *InstructionsLoaded) error
	SessionEnd         func(context.Context, *SessionEnd) error
}

// Dispatcher answers one hook event. The zero value is ready to use; it
// answers nothing and logs to slog's default logger.
type Dispatcher struct {
	Handlers Handlers
	// Budget is how long one event may take, reading it included. Zero
	// means DefaultBudget.
	Budget time.Duration
	// Log gets one record for each event that went wrong.
	Log *slog.Logger
}

// result is what answering one event came to.
type result struct {
	out   []byte
	err   error
	stack []byte // where the handler panicked, if it did
}

// Run reads one event from in, hands it to its handler and writes the
// handler's answer, if there is one, to out as one line of JSON.
//
// A hook never breaks a session, so Run cannot fail. Input that is not an
// event, a handler that returns an error, panics or takes longer than the
// budget, and an answer the event cannot take all end the same way: nothing
// is written to out and one record goes to the log. An event this program
// does not handle is passed over without a record.
func (d *Dispatcher) Run(ctx context.Context, in io.Reader, out io.Writer) {
	budget := cmp.Or(d.Budget, DefaultBudget)
	log := cmp.Or(d.Log, slog.Default())
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	var event atomic.Pointer[string] // set once the event's name is known
	done := make(chan result, 1)
	go func() { done <- d.answer(ctx, in, &event) }()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		r = result{err: fmt.Errorf("no answer within %v", budget)}
	}

	name := ""
	if p := event.Load(); p != nil {
		name = *p
	}
	switch {
	case r.stack != nil:
		log.Error(panicMessage, "event", name, "err", r.err, "stack", string(r.stack))
	case r.err != nil:
		log.Error(failedMessage, "event", name, "err", r.err)
	case len(r.out) > 0:
		if _, err := out.Write(r.out); err != nil {
			log.Error(failedMessage, "event", name, "err", fmt.Errorf("writing the answer: %w", err))
		}
	}
}

// answer does Run's work, turning a panic into a result.
func (d *Dispatcher) answer(ctx context.Context, in io.Reader, event *atomic.Pointer[string]) (r result) {
	defer func() {
		if v := recover(); v != nil {
			err, ok := v.(error)
			if !ok {
				err = fmt.Errorf("%v", v)
			}
			r = result{err: fmt.Errorf("panic: %w", err), stack: debug.Stack()}
		}
	}()

	data, err := io.ReadAll(io.LimitReader(in, MaxPayload+1))
	if err != nil {
		return result{err: fmt.Errorf("hook: reading the event: %w", err)}
	}
	if len(data) > MaxPayload {
		return result{err: ErrTooLarge}
	}
	e, err := Decode(data)
	if errors.Is(err, ErrUnknownEvent) {
		return result{}
	}
	if err != nil {
		return result{err: err}
	}
	name := e.common().HookEventName
	event.Store(&name)

	a, err := d.route(ctx, e)
	if err != nil {
		return result{err: err}
	}
	out, err := a.encode(e)
	return result{out: out, err: err}
}

// route calls the handler for e's event, if there is one.
func (d *Dispatcher) route(ctx context.Context, e Event) (Answer, error) {
	h := d.Handlers
	switch e := e.(type) {
	case *SessionStart:
		if h.SessionStart != nil {
			return h.SessionStart(ctx, e)
		}
	case *UserPromptSubmit:
		if h.UserPromptSubmit != nil {
			return h.UserPromptSubmit(ctx, e)
		}
	case *PreToolUse:
		if h.PreToolUse != nil {
			return h.PreToolUse(ctx, e)
		}
	case *PostToolUse:
		if h.PostToolUse != nil {
			return h.PostToolUse(ctx, e)
		}
	case *PostToolUseFailure:
		if h.PostToolUseFailure != nil {
			return h.PostToolUseFailure(ctx, e)
		}
	case *Stop:
		if h.Stop != nil {
			return h.Stop(ctx, e)
		}
	case *InstructionsLoaded:
		if h.InstructionsLoaded != nil {
			return Answer{}, h.InstructionsLoaded(ctx, e)
		}
	case *SessionEnd:
		if h.SessionEnd != nil {
			return Answer{}, h.SessionEnd(ctx, e)
		}
	}
	return Answer{}, nil
}
