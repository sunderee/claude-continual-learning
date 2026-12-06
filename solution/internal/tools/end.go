package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
)

// endArgs are end's arguments, as its input schema names them.
type endArgs struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// end moves an active learning to the ended list, dated today by the
// store, for the reason Claude gives: docs/technical-spec.md, "Tools
// served to Claude". The reason is required, and is checked for secrets
// and email addresses as any text the ledger takes.
func (l *learnings) end(ctx context.Context, args jsontext.Value) (string, error) {
	var a endArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", notEnded(fmt.Errorf("the arguments do not fit the input schema: %w", err))
	}
	a.ID, a.Reason = strings.TrimSpace(a.ID), oneLine(a.Reason)
	switch {
	case a.ID == "":
		return "", notEnded(errors.New("the argument \"id\" is missing; give the id of the learning, such as L-k7q2m9"))
	case a.Reason == "":
		return "", notEnded(errors.New("the argument \"reason\" is missing; say in one sentence why the learning no longer applies"))
	}
	s, err := l.store()
	if err != nil {
		return "", notEnded(err)
	}
	if err := unblocked(s, a.ID); err != nil {
		return "", fmt.Errorf("not ended: %w", err)
	}
	if err := s.End(ctx, a.ID, a.Reason); err != nil {
		return "", notEnded(err)
	}
	return fmt.Sprintf("Ended %s: %s It no longer applies; recall still finds it.", a.ID, strings.TrimSuffix(a.Reason, ".")+"."), nil
}

// notEnded returns the error of a call of end that changed nothing, saying
// what to do instead.
func notEnded(err error) error {
	switch {
	case errors.Is(err, ledger.ErrUnknownID):
		return fmt.Errorf("not ended: %w. There is no such learning in LEARNINGS.md; recall finds learnings by their text", err)
	case errors.Is(err, ledger.ErrEnded):
		return fmt.Errorf("not ended: %w, so the learning has already ended", err)
	}
	if se, ok := errors.AsType[*scrub.SecretError](err); ok {
		return fmt.Errorf("not ended, because the reason may hold a secret: %s. %s Then call end again",
			strings.TrimPrefix(se.Error(), "scrub: "), se.Advice())
	}
	if fe, ok := errors.AsType[*ledger.FieldError](err); ok {
		return fmt.Errorf("not ended: the argument \"reason\" %w. Nothing was written; correct it and call end again", fe.Err)
	}
	return fmt.Errorf("not ended: %w", err)
}

// unblocked returns an error when the learning id is active and blocked
// by its guard. Ending it, or superseding it, would lift the block, and
// no tool lifts a block: the person ends it in a terminal. A ledger that
// cannot be read is left to the change to report.
func unblocked(s *ledger.Store, id string) error {
	l, _ := s.Read()
	if l == nil {
		return nil
	}
	for _, e := range l.Entries {
		if e.ID == id && e.Ended.IsZero() && e.Guard.Mode == ledger.Block {
			return fmt.Errorf("%s is blocked by its guard, and ending it would lift the block, which no tool does. "+
				"Tell the person; they can end it by running `continual-learning end %s <reason>` in a terminal", id, id)
		}
	}
	return nil
}
