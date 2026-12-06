package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/guard"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// guardArgs are guard's arguments, as its input schema names them.
type guardArgs struct {
	ID          string `json:"id"`
	Instruction string `json:"instruction"`
	AppliesTo   string `json:"applies_to"`
	Why         string `json:"why"`
	SaidBy      string `json:"said_by"`
	Mode        string `json:"mode"`
}

// guardTool attaches a guard to a rule: docs/technical-spec.md, "Tools
// served to Claude" and "Guards". The rule is a learning, by its id, or a
// line of an instruction file, which becomes a learning first. Its scope
// must be one code can check, and no call lifts a block.
func (l *learnings) guardTool(ctx context.Context, args jsontext.Value) (string, error) {
	var a guardArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", notGuarded(fmt.Errorf("the arguments do not fit the input schema: %w", err))
	}
	a.ID, a.Instruction = strings.TrimSpace(a.ID), oneLine(a.Instruction)
	mode := ledger.GuardMode(strings.ToLower(strings.TrimSpace(a.Mode)))
	switch {
	case mode != ledger.Remind && mode != ledger.Block:
		return "", notGuarded(errors.New(`the argument "mode" must be remind or block`))
	case (a.ID == "") == (a.Instruction == ""):
		return "", notGuarded(errors.New(`give either "id", the id of a learning, or "instruction", a line of an instruction file quoted as it is written, and not both`))
	}
	s, err := l.store()
	if err != nil {
		return "", notGuarded(err)
	}
	var e ledger.Entry
	if a.ID != "" {
		e, err = l.rule(s, a.ID)
	} else {
		e, err = l.fromInstruction(ctx, s, a)
	}
	if err != nil {
		return "", notGuarded(err)
	}
	err = s.SetGuard(ctx, e.ID, mode)
	if errors.Is(err, ledger.ErrBlocked) {
		return "", fmt.Errorf("not guarded: %s is blocked, and no tool lifts a block. Tell the person; only they can lift it, by running `continual-learning unblock %s` in a terminal", e.ID, e.ID)
	}
	if err != nil {
		return "", notGuarded(err)
	}
	if mode == ledger.Block {
		since := "today"
		if led, err := s.Read(); err == nil {
			for _, x := range led.Entries {
				if x.ID == e.ID {
					since = x.Guard.Since.String()
				}
			}
		}
		return fmt.Sprintf("Guarded %s in LEARNINGS.md: block since %s. Every call that matches %s is now denied, until the person lifts the block in a terminal.\n"+
			"Tell the person in one line, such as: Blocked in LEARNINGS.md: %s", e.ID, since, e.AppliesTo, e.Statement), nil
	}
	return fmt.Sprintf("Guarded %s in LEARNINGS.md: remind. The first call in a session that matches %s is stopped with the rule; a matching call after that is a breach, and switches the guard to block.\n"+
		"Tell the person in one line, such as: Guarded in LEARNINGS.md: %s", e.ID, e.AppliesTo, e.Statement), nil
}

// rule returns the active learning id, if a guard can check it.
func (l *learnings) rule(s *ledger.Store, id string) (ledger.Entry, error) {
	led, err := s.Read()
	if err != nil {
		return ledger.Entry{}, err
	}
	for _, e := range led.Entries {
		if e.ID != id {
			continue
		}
		if !e.Ended.IsZero() {
			return ledger.Entry{}, fmt.Errorf("%w: %s", ledger.ErrEnded, id)
		}
		if err := guard.Checkable(e.AppliesTo); err != nil {
			return ledger.Entry{}, fmt.Errorf("%s cannot have a guard: %w", id, err)
		}
		return e, nil
	}
	return ledger.Entry{}, fmt.Errorf("%w: %q", ledger.ErrUnknownID, id)
}

// fromInstruction returns the learning that holds the line of an
// instruction file a quotes, recording it first when no active learning
// says the same.
func (l *learnings) fromInstruction(ctx context.Context, s *ledger.Store, a guardArgs) (ledger.Entry, error) {
	if strings.TrimSpace(a.AppliesTo) == "" {
		return ledger.Entry{}, errors.New(`the argument "applies_to" is missing; with "instruction", say what the guard checks: commands <patterns> or paths <globs>`)
	}
	scope, err := parseScope(a.AppliesTo)
	if err != nil {
		return ledger.Entry{}, fmt.Errorf(`the argument "applies_to" %w`, err)
	}
	if err := guard.Checkable(scope); err != nil {
		return ledger.Entry{}, fmt.Errorf(`the argument "applies_to": %w`, err)
	}
	p, err := stale.Open(l.project)
	if err != nil {
		return ledger.Entry{}, err
	}
	line, ok := p.FindLine(a.Instruction)
	_ = p.Close()
	if !ok {
		return ledger.Entry{}, errors.New(`the argument "instruction" is no line of CLAUDE.md, CLAUDE.local.md, .claude/CLAUDE.md or .claude/rules/*.md outside fenced code; quote the rule as it is written there`)
	}
	led, err := s.Read()
	if err != nil {
		return ledger.Entry{}, err
	}
	for _, e := range led.Entries {
		if e.Ended.IsZero() && strings.EqualFold(e.Statement, line.Text) {
			if e.AppliesTo.String() != scope.String() {
				return ledger.Entry{}, fmt.Errorf("%s already holds this rule, and applies to %s, not %s. Guard it by its id, or, to change what it applies to, supersede it with remember first", e.ID, e.AppliesTo, scope)
			}
			return e, nil
		}
	}
	why := oneLine(a.Why)
	if why == "" {
		why = fmt.Sprintf("It is written in %s, line %d.", line.File, line.Number)
	}
	e := ledger.Entry{Kind: ledger.Rule, Statement: line.Text, Why: why, SaidBy: strings.TrimSpace(a.SaidBy), AppliesTo: scope}
	if e.ID, err = s.Add(ctx, e); err != nil {
		return ledger.Entry{}, err
	}
	return e, nil
}

// notGuarded returns the error of a call of guard that changed nothing,
// saying what to do instead.
func notGuarded(err error) error {
	switch {
	case errors.Is(err, ledger.ErrUnknownID):
		return fmt.Errorf("not guarded: %w. There is no such learning in LEARNINGS.md; recall finds learnings by their text", err)
	case errors.Is(err, ledger.ErrEnded):
		return fmt.Errorf("not guarded: %w, so there is nothing to guard", err)
	}
	if se, ok := errors.AsType[*scrub.SecretError](err); ok {
		return fmt.Errorf("not guarded, because it may hold a secret: %s. %s Then call guard again",
			strings.TrimPrefix(se.Error(), "scrub: "), se.Advice())
	}
	if fe, ok := errors.AsType[*ledger.FieldError](err); ok {
		name, known := argumentNames[fe.Field]
		switch {
		case fe.Field == "statement":
			name = "instruction"
		case !known:
			name = fe.Field
		}
		return fmt.Errorf("not guarded: the argument %q %w. Nothing was written; correct it and call guard again", name, fe.Err)
	}
	return fmt.Errorf("not guarded: %w", err)
}
