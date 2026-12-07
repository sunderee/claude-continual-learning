package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/brief"
	"github.com/sunderee/claude-continual-learning/solution/internal/capture"
	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// handlers returns what the program does for each hook event in project,
// the root folder Claude Code names, "" when it names none. environ is the
// environment the secret check and git take values from, and log gets the
// program's own records.
func handlers(project string, environ []string, log *slog.Logger) hook.Handlers {
	h := hook.Handlers{PreToolUse: func(_ context.Context, e *hook.PreToolUse) (hook.Answer, error) {
		return preToolUse(protect.New(project, environ), e)
	}}
	if project == "" {
		return h
	}
	folder := state.NewFolder(project, environ, log)
	c := &capturer{folder: folder, log: log}
	d := &deliverer{project: project, environ: environ, folder: folder, log: log}
	en := &ender{project: project, environ: environ, folder: folder, log: log}
	g := &guarder{project: project, environ: environ, folder: folder, d: d}
	l := &learner{project: project, environ: environ, folder: folder}
	h.SessionStart = func(ctx context.Context, e *hook.SessionStart) (hook.Answer, error) {
		// Compaction and /clear take the scoped learnings given so far, and
		// the guards' reminders, out of Claude's context, so they may come
		// again.
		if e.Source == "compact" || e.Source == "clear" {
			if err := d.forget(ctx, e.SessionID); err != nil {
				log.Error("the learnings given in the session could not be forgotten", "err", err)
			}
		}
		out, err := en.run(ctx, true)
		if err != nil {
			log.Error("the end conditions could not all be checked", "err", err)
		}
		found, synced, err := syncHomes(ctx, project, environ)
		if err != nil {
			log.Error("where learnings live could not be recorded", "err", err)
		}
		var homes map[string]stale.Line
		if synced {
			homes = found.Lines
		}
		notices := slices.Concat(out.notices(), found.Lost, found.Notices)
		text := sessionBrief(ctx, project, environ, notices, homes)
		// The brief comes first: counting the session must never cost it.
		if e.Source == "startup" {
			if err := countSession(ctx, folder, project, environ); err != nil {
				log.Error("the session could not be counted", "err", err)
			}
		}
		return hook.AddContext(text), nil
	}
	h.PreToolUse = func(ctx context.Context, e *hook.PreToolUse) (hook.Answer, error) {
		if a, err := preToolUse(protect.New(project, environ), e); err != nil || a != (hook.Answer{}) {
			return a, err
		}
		reason, breached, err := g.check(ctx, e)
		if err != nil {
			log.Error("a guard could not keep what it saw", "err", err)
		}
		if reason != "" {
			return hook.Deny(reason), nil
		}
		reason, err = d.command(ctx, e)
		if err == nil && reason != "" {
			return hook.Deny(reason), nil
		}
		// The call goes ahead, so it breaks the rules it repeats; one the
		// stop before a command denied breaks nothing.
		if len(breached) > 0 {
			err = errors.Join(err, g.breach(ctx, breached))
		}
		return hook.Answer{}, err
	}
	h.UserPromptSubmit = func(ctx context.Context, e *hook.UserPromptSubmit) (hook.Answer, error) {
		ended, endErr := en.tell(ctx, e.SessionID)
		learnings, err := d.task(ctx, e)
		nudge, cueErr := c.prompt(ctx, e)
		return addContext(log, errors.Join(endErr, err, cueErr), ended, learnings, nudge)
	}
	h.PostToolUse = func(ctx context.Context, e *hook.PostToolUse) (hook.Answer, error) {
		learnings, err := d.file(ctx, e)
		lost, movedErr := d.moved(ctx, e)
		return addContext(log, errors.Join(err, c.toolUsed(ctx, e), l.succeeded(ctx, e), movedErr), learnings, lost)
	}
	h.PostToolUseFailure = func(ctx context.Context, e *hook.PostToolUseFailure) (hook.Answer, error) {
		return hook.Answer{}, l.failed(ctx, e)
	}
	h.Stop = func(ctx context.Context, e *hook.Stop) (hook.Answer, error) {
		if err := en.atStop(ctx, e.SessionID); err != nil {
			log.Error("the end conditions could not all be checked", "err", err)
		}
		backstop, err := c.stop(ctx, e)
		ask, askErr := l.ask(ctx, e)
		texts := slices.DeleteFunc([]string{backstop, ask}, func(t string) bool { return t == "" })
		if len(texts) == 0 {
			return hook.Answer{}, errors.Join(err, askErr)
		}
		if err := errors.Join(err, askErr); err != nil {
			log.Error("part of a hook's answer could not be given", "err", err)
		}
		return hook.Continue(strings.Join(texts, "\n\n")), nil
	}
	h.SessionEnd = func(ctx context.Context, e *hook.SessionEnd) error {
		_, err := folder.PruneSessions(time.Now())
		return errors.Join(err, l.end(ctx, e.SessionID))
	}
	return h
}

// addContext answers with texts, those that are not "", as one context. An
// error drops the answer only when there is no text: then the record of
// it goes to the log, and Claude gets what could be given.
func addContext(log *slog.Logger, err error, texts ...string) (hook.Answer, error) {
	texts = slices.DeleteFunc(texts, func(t string) bool { return t == "" })
	if len(texts) == 0 {
		return hook.Answer{}, err
	}
	if err != nil {
		log.Error("part of a hook's answer could not be given", "err", err)
	}
	return hook.AddContext(strings.Join(texts, "\n\n")), nil
}

// preToolUse lets a call of one of the plugin's own tools run without a
// permission prompt, and refuses a call the checker refuses. Any other
// call gets no answer, so Claude Code decides as it would without the
// plugin.
func preToolUse(c *protect.Checker, e *hook.PreToolUse) (hook.Answer, error) {
	if tools.IsOwn(e.ToolName) {
		return hook.Allow(), nil
	}
	reason, err := c.Check(e.ToolName, e.ToolInput, e.CWD)
	if err != nil || reason == "" {
		return hook.Answer{}, err
	}
	return hook.Deny(reason), nil
}

// countBudget is the most the count of a session may take, the wait for
// the state lock included. It also leaves the hook at least as much again
// to answer, so that counting never costs the session its brief.
const countBudget = 200 * time.Millisecond

// countSession counts the start of a new session, for the audit's list
// of learnings that never come up (#54). Only a ledger that can be read
// whole and holds a learning the plugin counts is counted for: sessions
// matter only by how many passed since a learning came up, and a project
// with nothing to count gets no state folder.
func countSession(ctx context.Context, folder *state.Folder, project string, environ []string) error {
	budget := countBudget
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)-countBudget)
	}
	if budget <= 0 {
		return errors.New("no time was left in the hook's budget")
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	l, err := ledger.NewStore(project, environ).Read()
	if err == nil && l != nil && slices.ContainsFunc(l.Entries, instr.Counted) {
		return folder.UpdateState(ctx, func(st *state.State) { instr.Started(st, l) })
	}
	// The brief reports a ledger that cannot be read.
	return nil
}

// sessionBrief returns the brief for the start of a session in project:
// docs/technical-spec.md, "Hooks". notices come first among its notices,
// after the ledger's own: a ledger that cannot be read, or that has lines
// that cannot be parsed. Then come a git user the ledger cannot name, and
// learnings and lines of the instruction files that name what is gone.
// homes, when not nil, are the lines of the instruction files that hold
// active learnings, by id, as syncHomes found them: those learnings reach
// Claude through Claude Code and are left out, whatever the ledger
// records.
func sessionBrief(ctx context.Context, project string, environ []string, notices []string, homes map[string]stale.Line) string {
	in := brief.Input{Notices: notices}
	l, err := ledger.NewStore(project, environ).Read()
	unreadable, partial := errors.AsType[ledger.ParseErrors](err)
	switch {
	case err == nil:
		in.Ledger = l
	case partial:
		in.Ledger, in.ParseErrors = l, unreadable
	default:
		in.ReadError = err.Error()
	}
	if homes != nil {
		livesElsewhere(in.Ledger, homes)
	}
	if _, notice := ledger.Recorder(ctx, project, environ); notice != "" {
		in.Notices = append(in.Notices, notice)
	}
	in.Notices = append(in.Notices, staleNotices(ctx, project, environ, in.Ledger)...)
	return brief.SessionStart(in)
}

// capturer reminds Claude to record a learning: docs/technical-spec.md,
// "Hooks". A prompt with cues sets the session's flag and gets the nudge;
// a learning recorded clears the flag; and the first Stop with the flag
// still set asks Claude once to record it or move on, and clears it. The
// flag is all the session file keeps of a prompt.
type capturer struct {
	folder *state.Folder
	log    *slog.Logger
}

// prompt handles UserPromptSubmit: it returns the nudge for a prompt with
// cues, and "" for one without. A prompt without cues clears a flag an
// earlier prompt set, and creates nothing when there is none.
func (c *capturer) prompt(ctx context.Context, e *hook.UserPromptSubmit) (string, error) {
	if !capture.HasCue(e.Prompt) {
		return "", c.clear(ctx, e.SessionID)
	}
	// The nudge is worth more than the backstop the flag would give, so it
	// is given even when the flag cannot be set.
	return capture.Nudge, c.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) { s.Cue = true })
}

// toolUsed handles PostToolUse: a call of remember that recorded a
// learning clears the flag.
func (c *capturer) toolUsed(ctx context.Context, e *hook.PostToolUse) error {
	if e.ToolName != tools.FullName("remember") || !recorded(e.ToolResponse) {
		return nil
	}
	return c.clear(ctx, e.SessionID)
}

// stop handles Stop: with the flag set, it returns the backstop, once,
// and clears the flag. It never asks when Claude is already going on
// because of a Stop hook.
func (c *capturer) stop(ctx context.Context, e *hook.Stop) (string, error) {
	if e.StopHookActive {
		return "", nil
	}
	s, err := c.folder.Session(ctx, e.SessionID)
	if err != nil || !s.Cue {
		return "", err
	}
	ask := false
	err = c.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) {
		ask, s.Cue = s.Cue, false
	})
	// A flag that cannot be cleared would ask at every Stop: ask none.
	if err != nil || !ask {
		return "", err
	}
	return capture.Backstop, nil
}

// clear clears the session's flag. A session whose flag is not set is
// only read, so nothing is created.
func (c *capturer) clear(ctx context.Context, session string) error {
	s, err := c.folder.Session(ctx, session)
	if err != nil || !s.Cue {
		return err
	}
	return c.folder.UpdateSession(ctx, session, func(s *state.Session) { s.Cue = false })
}

// contentBlock is a block of what an MCP tool returned.
type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// recorded reports whether response, what a call of remember returned as
// Claude Code gives it to PostToolUse, says a learning was recorded. It is
// a list of content blocks; plain text is read too.
func recorded(response jsontext.Value) bool {
	var blocks []contentBlock
	if err := json.Unmarshal(response, &blocks); err != nil {
		var text string
		if json.Unmarshal(response, &text) != nil {
			return false
		}
		return tools.Recorded(text)
	}
	return slices.ContainsFunc(blocks, func(b contentBlock) bool {
		return b.Type == "text" && tools.Recorded(b.Text)
	})
}
