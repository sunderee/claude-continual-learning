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
	before, _ := s.Read()
	if err := s.End(ctx, a.ID, a.Reason); err != nil {
		return "", notEnded(err)
	}
	text := fmt.Sprintf("Ended %s: %s It no longer applies; recall still finds it.", a.ID, strings.TrimSuffix(a.Reason, ".")+".")
	if line, ok := oldHome(before, a.ID, l.instructionLines()); ok {
		text += fmt.Sprintf("\nIt lives in %s, on line %d, which says: %s\nEdit %s now to remove that line, so that Claude Code no longer loads it. "+
			"Claude Code asks the person to approve the edit.", line.File, line.Number, line.Text, line.File)
	}
	return text, nil
}

// notEnded returns the error of a call of end that changed nothing, saying
// what to do instead.
func notEnded(err error) error {
	switch {
	case errors.Is(err, ledger.ErrUnknownID):
		return fmt.Errorf("not ended: %w. There is no such learning in LEARNINGS.md; recall finds learnings by their text", err)
	case errors.Is(err, ledger.ErrEnded):
		return fmt.Errorf("not ended: %w, so the learning has already ended", err)
	case errors.Is(err, ledger.ErrBlocked):
		return fmt.Errorf("not ended: %s, and ending it would lift the block, which no tool does. %s", blocked(err), personEnds(err))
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

// blockedID returns the id of the learning that err, an ErrBlocked,
// names.
func blockedID(err error) string {
	_, id, _ := strings.Cut(err.Error(), ledger.ErrBlocked.Error()+": ")
	return id
}

// blocked says that the learning err names is blocked.
func blocked(err error) string { return blockedID(err) + " is blocked by its guard" }

// personEnds says how the person ends the learning err names.
func personEnds(err error) string {
	return fmt.Sprintf("Tell the person; they can end it by running `continual-learning end %s <reason>` in a terminal", blockedID(err))
}
