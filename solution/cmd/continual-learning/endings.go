package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/brief"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/until"
)

// endCheck is the name under which state.json keeps when the end
// conditions were last checked.
const endCheck = "end-conditions"

// stopCheckEvery is how long after a check a Stop checks again: a turn
// ends often, and a condition seldom changes within minutes.
const stopCheckEvery = 10 * time.Minute

// askEvery is how long after Claude was asked about a condition only the
// person can confirm, such as a branch that is gone, it is asked again.
const askEvery = 7 * 24 * time.Hour

// askPrefix starts the name under which state.json keeps when Claude was
// last asked about a learning's condition: askPrefix and the id.
const askPrefix = "ask-"

// ender ends the learnings whose condition is met: docs/technical-spec.md,
// "End conditions and staleness". It checks at session start and, at most
// every stopCheckEvery, at Stop; it never runs anything a learning holds.
type ender struct {
	project string
	environ []string
	folder  *state.Folder
	log     *slog.Logger
}

// ask is a learning whose condition the program cannot check but the
// person can.
type ask struct {
	entry ledger.Entry
	why   string
}

// endings is what one check found.
type endings struct {
	ended []ledger.Entry // with their Ended set
	asks  []ask
}

// checkable reports whether code can check e's condition.
func checkable(e ledger.Entry) bool {
	switch e.Until.Kind {
	case ledger.UntilDate, ledger.UntilMerged, ledger.UntilTag, ledger.UntilExists, ledger.UntilGone:
		return e.Ended.IsZero()
	}
	return false
}

// run checks the conditions of the active learnings and ends those met,
// with the reason the check gives. With asking set, it returns the
// learnings Claude should ask the person about, those not asked about in
// the last askEvery. A ledger with no condition code can check is only
// read, so nothing is written.
func (en *ender) run(ctx context.Context, asking bool) (endings, error) {
	store := ledger.NewStore(en.project, en.environ)
	l, err := store.Read()
	if err != nil {
		// A ledger the parser cannot read whole takes no change, and the
		// brief says so.
		return endings{}, nil //nolint:nilerr // the brief reports the ledger's error
	}
	var es []ledger.Entry
	for _, e := range l.Entries {
		if checkable(e) {
			es = append(es, e)
		}
	}
	st, err := en.folder.State(ctx)
	if err != nil {
		return endings{}, err
	}
	if len(es) == 0 && !keepsWaiting(st) {
		return endings{}, nil
	}
	now := time.Now()
	tips := maps.Clone(st.Tips)
	c := until.New(en.project, en.environ, now, tips)
	results := c.CheckAll(ctx, es)
	var out endings
	var met []ledger.Ending
	byID := map[string]ledger.Entry{}
	for i, e := range es {
		r := results[i]
		switch {
		case r.Answer == until.Met:
			met = append(met, ledger.Ending{ID: e.ID, Reason: r.Why})
			byID[e.ID] = e
		case r.Ask && asking && now.Sub(st.Checked[askPrefix+e.ID]) >= askEvery:
			out.asks = append(out.asks, ask{entry: e, why: r.Why})
		}
	}
	done, errs := endAll(ctx, store, met)
	for _, x := range met {
		if slices.Contains(done, x.ID) {
			e := byID[x.ID]
			e.Ended = ledger.Ended{On: ledger.DateOf(time.Now()), Reason: x.Reason}
			out.ended = append(out.ended, e)
		}
	}
	// state.json keeps tips and asks only for the learnings still waiting.
	waiting := map[string]bool{}
	for _, e := range es {
		waiting[e.ID] = true
	}
	for _, e := range out.ended {
		delete(waiting, e.ID)
	}
	err = en.folder.UpdateState(ctx, func(s *state.State) {
		s.Checked[endCheck] = now
		for _, a := range out.asks {
			s.Checked[askPrefix+a.entry.ID] = now
		}
		for name := range s.Checked {
			if id, ok := strings.CutPrefix(name, askPrefix); ok && !waiting[id] {
				delete(s.Checked, name)
			}
		}
		maps.Copy(s.Tips, tips)
		maps.DeleteFunc(s.Tips, func(id, _ string) bool { return !waiting[id] })
	})
	return out, errors.Join(errs, err)
}

// endAll ends the learnings of met in one change, and returns the ids it
// ended. When the store refuses the change, as for a reason that looks
// like a secret, it ends them one by one, so that one refused reason
// keeps no other learning from ending.
func endAll(ctx context.Context, store *ledger.Store, met []ledger.Ending) ([]string, error) {
	if len(met) == 0 {
		return nil, nil
	}
	done, err := store.EndAll(ctx, met)
	if err == nil {
		return done, nil
	}
	errs := []error{err}
	for _, x := range met {
		switch err := store.End(ctx, x.ID, x.Reason); {
		case errors.Is(err, ledger.ErrEnded), errors.Is(err, ledger.ErrUnknownID):
			// Another session, or the person, ended or removed it.
		case err != nil:
			errs = append(errs, fmt.Errorf("%s could not be ended: %w", x.ID, err))
		default:
			done = append(done, x.ID)
		}
	}
	return done, errors.Join(errs...)
}

// keepsWaiting reports whether s keeps anything for learnings that wait
// for their condition: a tip, or when Claude was asked.
func keepsWaiting(s state.State) bool {
	return len(s.Tips) > 0 || slices.ContainsFunc(slices.Collect(maps.Keys(s.Checked)), func(name string) bool {
		return strings.HasPrefix(name, askPrefix)
	})
}

// notices returns the brief's notices for what a check found.
func (out endings) notices() []string {
	var ns []string
	for _, e := range out.ended {
		ns = append(ns, fmt.Sprintf("%s ended today, as %s, and no longer applies: %s", e.ID, e.Ended.Reason, e.Statement))
	}
	for _, a := range out.asks {
		ns = append(ns, fmt.Sprintf("%s ends when %s, but %s. Ask the person whether it happened; if it did, call end with what they said as the reason: %s",
			a.entry.ID, a.entry.Until, a.why, a.entry.Statement))
	}
	return ns
}

// atStop checks the conditions if the last check was stopCheckEvery ago
// or more, and keeps what ended in the session's file, for the next prompt
// to tell.
func (en *ender) atStop(ctx context.Context, session string) error {
	st, err := en.folder.State(ctx)
	if err != nil {
		return err
	}
	if time.Since(st.Checked[endCheck]) < stopCheckEvery {
		return nil
	}
	out, err := en.run(ctx, false)
	if len(out.ended) == 0 {
		return err
	}
	return errors.Join(err, en.folder.UpdateSession(ctx, session, func(s *state.Session) {
		for _, e := range out.ended {
			s.Ended = append(s.Ended, e.ID)
		}
	}))
}

// tell returns, once, what ended at a Stop of the session since Claude
// was last told, for the context of the next prompt, or "".
func (en *ender) tell(ctx context.Context, session string) (string, error) {
	s, err := en.folder.Session(ctx, session)
	if err != nil || len(s.Ended) == 0 {
		return "", err
	}
	var ids []string
	if err := en.folder.UpdateSession(ctx, session, func(s *state.Session) { ids, s.Ended = s.Ended, nil }); err != nil {
		return "", err
	}
	l, err := ledger.NewStore(en.project, en.environ).Read()
	if err != nil {
		return "", err
	}
	es := slices.DeleteFunc(slices.Clone(l.Entries), func(e ledger.Entry) bool {
		return e.Ended.IsZero() || !slices.Contains(ids, e.ID)
	})
	if len(es) == 0 {
		return "", nil
	}
	text, _ := brief.Delivery("These learnings ended during this session, as their conditions were met, and no longer apply:", es)
	return text, nil
}

// staleNotices returns the brief's notices for the active learnings whose
// Refs name what no longer exists, and for the lines of the instruction
// files that do.
func staleNotices(project string, l *ledger.Ledger) []string {
	p, err := stale.Open(project)
	if err != nil {
		return nil
	}
	defer p.Close()
	var ns []string
	if l != nil {
		for _, e := range l.Entries {
			if !e.Ended.IsZero() {
				continue
			}
			for _, ref := range e.Refs {
				if why, ok := p.Check(ref); ok {
					ns = append(ns, fmt.Sprintf("%s refers to what is gone: %s. Propose to the person to update the learning, with remember and supersedes, or to end it: %s", e.ID, why, e.Statement))
					break
				}
			}
		}
	}
	findings := p.Instructions()
	if len(findings) > 0 {
		ns = append(ns, "These lines of the instruction files name paths or commands that no longer exist. For each, propose a fix to the person, and once they approve, replace the line; add no second line that contradicts it:")
	}
	for _, f := range findings {
		ns = append(ns, fmt.Sprintf("%s line %d: %s.", f.File, f.Line, f.Why))
	}
	return ns
}
