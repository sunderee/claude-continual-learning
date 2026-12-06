package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/until"
)

// rememberArgs are remember's arguments, as its input schema names them.
// Any other member, such as an id, a date or a recorder, is ignored: the
// store draws the id, reads the clock and asks git.
type rememberArgs struct {
	Kind       string   `json:"kind"`
	Statement  string   `json:"statement"`
	Why        string   `json:"why"`
	SaidBy     string   `json:"said_by"`
	AppliesTo  string   `json:"applies_to"`
	Until      string   `json:"until"`
	Refs       []string `json:"refs"`
	Supersedes string   `json:"supersedes"`
}

// argumentNames gives, by the ledger's name of a field, the name of the
// argument it comes from.
var argumentNames = map[string]string{
	"kind": "kind", "statement": "statement", "why": "why", "said by": "said_by",
	"applies to": "applies_to", "until": "until", "refs": "refs",
}

// remember records a learning in the ledger: docs/technical-spec.md,
// "Tools served to Claude". The store stamps it, checks it for secrets
// and email addresses, and writes it. A call the ledger cannot take
// writes nothing, and its error says what to change.
func (l *learnings) remember(ctx context.Context, args jsontext.Value) (string, error) {
	var a rememberArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", notRecorded(fmt.Errorf("the arguments do not fit the input schema: %w", err))
	}
	if err := l.checkSecrets(a); err != nil {
		return "", notRecorded(err)
	}
	e, err := a.entry()
	if err != nil {
		return "", notRecorded(err)
	}
	s, err := l.store()
	if err != nil {
		return "", notRecorded(err)
	}
	var id string
	if a.Supersedes == "" {
		id, err = s.Add(ctx, e)
	} else {
		id, err = s.Supersede(ctx, a.Supersedes, e)
		if errors.Is(err, ledger.ErrBlocked) {
			return "", fmt.Errorf(`not recorded: the argument "supersedes" names a learning that cannot end here: %s, and superseding it would end it and lift the block, which no tool does. %s`, blocked(err), personEnds(err))
		}
		if errors.Is(err, ledger.ErrUnknownID) || errors.Is(err, ledger.ErrEnded) {
			err = fmt.Errorf(`the argument "supersedes" %w`, err)
		}
	}
	if err != nil {
		return "", notRecorded(err)
	}
	if e.Until.Kind == ledger.UntilMerged {
		l.keepTip(ctx, id, e.Until.Arg)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Recorded %s in LEARNINGS.md: a %s that %s", id, e.Kind, applies(e.AppliesTo))
	if a.Supersedes != "" {
		fmt.Fprintf(&b, ", in place of %s, which moved to the ended list", a.Supersedes)
	}
	fmt.Fprintf(&b, ".\nTell the person in one line, such as: Noted in LEARNINGS.md: %s", e.Statement)
	return b.String(), nil
}

// checkSecrets runs the secret check over every text argument of a, as
// the store will over the learning, before any other check: a secret in
// any argument refuses the whole call with the advice how to restate it,
// whatever else is wrong with the call. With no project, the store
// refuses the call anyway.
func (l *learnings) checkSecrets(a rememberArgs) error {
	if !filepath.IsAbs(l.project) {
		return nil
	}
	check, err := scrub.New(l.project, l.environ)
	if err != nil {
		return err
	}
	return check.Check(slices.Concat([]string{a.Kind, a.Statement, a.Why, a.SaidBy, a.AppliesTo, a.Until}, a.Refs, []string{a.Supersedes})...)
}

// Recorded reports whether text, what a call of remember returned, says
// that a learning was recorded. Every other answer, a refusal included,
// starts "not recorded".
func Recorded(text string) bool {
	return strings.HasPrefix(text, "Recorded L-")
}

// entry returns the learning the arguments describe, made ready for the
// store, or the first field the ledger cannot hold. It checks the fields
// before the store takes its lock, as the store would check them after.
func (a *rememberArgs) entry() (ledger.Entry, error) {
	sc, err := parseScope(a.AppliesTo)
	if err != nil {
		return ledger.Entry{}, err
	}
	until, err := parseUntil(a.Until)
	if err != nil {
		return ledger.Entry{}, err
	}
	var refs []string
	for _, r := range a.Refs {
		if r = oneLine(r); r != "" {
			refs = append(refs, r)
		}
	}
	e := ledger.Entry{
		Kind:      ledger.Kind(strings.ToLower(oneLine(a.Kind))),
		Statement: oneLine(a.Statement),
		Why:       oneLine(a.Why),
		SaidBy:    strings.TrimSpace(a.SaidBy),
		AppliesTo: sc,
		Until:     until,
		Refs:      refs,
	}
	// The store fills in the id, the recorder and the date, and makes the
	// name safe; stand-ins let the rest be checked now.
	probe := e
	probe.ID, probe.SaidBy, probe.RecordedBy, probe.On = "L-000000", ledger.Unknown, ledger.Unknown, ledger.DateOf(time.Now())
	return e, probe.Validate()
}

// parseScope reads the applies_to argument: everywhere, or a kind and its
// items in backticks. Items written without backticks are taken as if
// they had them: for paths, separated by commas or spaces; for commands
// and tasks, by commas. Nothing means everywhere. A command item must be
// one simple command, or a regular expression, or it would match nothing.
func parseScope(s string) (ledger.Scope, error) {
	sc, err := parseItems(s)
	if err != nil || sc.Kind != ledger.Commands {
		return sc, err
	}
	for i, it := range sc.Items {
		if !scope.OneCommand(it) {
			return ledger.Scope{}, &ledger.FieldError{Field: "applies to", Err: fmt.Errorf(
				"has item %d of %d, which matches no command: an item is one simple command, its words as the shell reads them, "+
					"with no &&, |, ;, quotes or redirection, since each simple command of a line is matched alone; "+
					"give each command as its own item, such as `npm test` for cd app && npm test", i+1, len(sc.Items))}
		}
	}
	return sc, nil
}

func parseItems(s string) (ledger.Scope, error) {
	s = oneLine(s)
	if s == "" {
		return ledger.Scope{}, nil
	}
	word, rest, _ := strings.Cut(s, " ")
	word = strings.ToLower(word)
	sc, err := ledger.ParseScope(strings.TrimSpace(word + " " + rest))
	if err == nil || strings.Contains(rest, "`") {
		return sc, err
	}
	var items []string
	switch ledger.ScopeKind(word) {
	case ledger.Paths:
		items = strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	case ledger.Commands, ledger.Tasks:
		for it := range strings.SplitSeq(rest, ",") {
			if it = strings.TrimSpace(it); it != "" {
				items = append(items, it)
			}
		}
	}
	if len(items) == 0 {
		return sc, err
	}
	return ledger.ParseScope(word + " `" + strings.Join(items, "`, `") + "`")
}

// untilForms are the end conditions with a branch, a tag or a path, by
// the text before and after it.
var untilForms = []struct{ before, after string }{
	{"branch ", " is merged"},
	{"tag ", " exists"},
	{"path ", " exists"},
	{"path ", " is gone"},
}

// untilWords are the first words of the end conditions that are not a
// condition in quotes.
var untilWords = []string{"date", "branch", "tag", "path"}

// parseUntil reads the until argument, as the ledger writes it. The
// letter case of the first word is forgiven, and a branch, a tag or a path
// written without backticks is taken as if it had them. Nothing means no
// condition.
func parseUntil(s string) (ledger.Until, error) {
	s = oneLine(s)
	if s == "" {
		return ledger.Until{}, nil
	}
	if word, rest, _ := strings.Cut(s, " "); slices.ContainsFunc(untilWords, func(w string) bool { return strings.EqualFold(w, word) }) {
		s = strings.TrimSpace(strings.ToLower(word) + " " + rest)
	}
	u, err := ledger.ParseUntil(s)
	if err == nil || strings.ContainsAny(s, "`\"") {
		return u, err
	}
	for _, f := range untilForms {
		arg, ok := strings.CutPrefix(s, f.before)
		if !ok {
			continue
		}
		if arg, ok = strings.CutSuffix(arg, f.after); ok && arg != "" && !strings.Contains(arg, " ") {
			return ledger.ParseUntil(f.before + "`" + arg + "`" + f.after)
		}
	}
	return u, err
}

// applies says where a scope applies, as in "applies everywhere".
func applies(s ledger.Scope) string {
	if s.Kind == ledger.Everywhere {
		return "applies everywhere"
	}
	return "applies to " + s.String()
}

// notRecorded returns the error remember gives Claude for err: what was
// wrong, that nothing was written, and how to call again.
func notRecorded(err error) error {
	if se, ok := errors.AsType[*scrub.SecretError](err); ok {
		return fmt.Errorf("not recorded, because it may hold a secret: %s. %s Then call remember again",
			strings.TrimPrefix(se.Error(), "scrub: "), se.Advice())
	}
	if fe, ok := errors.AsType[*ledger.FieldError](err); ok {
		name, known := argumentNames[fe.Field]
		if !known {
			name = fe.Field
		}
		return fmt.Errorf("not recorded: the argument %q %w. Nothing was written; correct it and call remember again", name, fe.Err)
	}
	return fmt.Errorf("not recorded: %w", err)
}

// keepTip keeps, in state.json, the commit the branch is at for the
// learning id, which ends when the branch is merged, when the branch has a
// commit of its own: a branch merged and deleted before the next check can
// then still be told merged. It is kept only when git can tell it, and a
// failure only loses what the next check would keep anyway, so the
// learning stays recorded.
func (l *learnings) keepTip(ctx context.Context, id, branch string) {
	tip, err := until.OwnTip(ctx, l.project, l.environ, branch)
	if err != nil || tip == "" {
		return
	}
	_ = state.NewFolder(l.project, l.environ, nil).UpdateState(ctx, func(s *state.State) { s.Tips[id] = tip })
}
