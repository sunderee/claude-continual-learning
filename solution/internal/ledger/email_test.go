package ledger_test

import (
	"errors"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// TestHoldsEmail: text that holds an email address anywhere is found, and
// text that only looks like one is not.
func TestHoldsEmail(t *testing.T) {
	for _, tc := range []struct {
		text string
		want bool
	}{
		// Addresses, alone and inside text.
		{"ana@example.com", true},
		{"Ana <ana@example.com>", true},
		{"ANA@EXAMPLE.COM", true},
		{"ana+ledger@example.co.uk", true},
		{"first.last@mail.example.org", true},
		{"o'brien@example.ie", true},
		{"ana_b-c@ex-ample.com", true},
		{"Mail ana@example.com.", true},
		{"Ask ana@example.com, then Ben.", true},
		{"(ana@example.com)", true},
		{"`ana@example.com`", true},
		{"https://ana@example.com/repo", true},
		{"mailto:ana@example.com", true},
		// A fullwidth or small @ counts as @, as it does for names.
		{"ana\uff20example.com", true},
		{"ana\ufe6bexample.com", true},
		// An SSH remote has the form of an address, and is refused: the
		// owner's decision on #78.
		{"git@github.com:org/repo.git", true},
		// Text that only looks like an address.
		{"@types/node", false},
		{"lodash@4.17.21", false},
		{"npm install @scope/pkg@1.2.3", false},
		{"@Injectable()", false},
		{"user@localhost", false},
		{"#1234", false},
		{"ana@", false},
		{"@example.com", false},
		{"ana@example", false},
		{"ana@example.c", false},
		{"ana@.com", false},
		{"ana@-example.com", false},
		{"Run `make release` at 5pm.", false},
		// The limits the owner accepted on #78: an address with letters
		// outside ASCII, and one spelled out in words.
		{"anä@exämple.com", false},
		{"ana at example dot com", false},
		{"ana (at) example (dot) com", false},
	} {
		if got := ledger.HoldsEmail(tc.text); got != tc.want {
			t.Errorf("HoldsEmail(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

// TestEmailsAreRefused: a change that puts an email address in any field
// of a learning, or in the reason one ended, is refused with a FieldError
// that names the field, and the file is left as it was.
func TestEmailsAreRefused(t *testing.T) {
	base := everyForm(t)
	const address = "ana@example.com"
	with := func(change func(*ledger.Entry)) ledger.Entry {
		e := rule()
		change(&e)
		return e
	}
	for _, tc := range []struct {
		name  string
		op    operation
		field string
	}{
		{"in the statement", add(with(func(e *ledger.Entry) { e.Statement = "Send releases to " + address + "." })), "statement"},
		{"in why", add(with(func(e *ledger.Entry) { e.Why = "Ana <" + address + "> asked for it." })), "why"},
		{"in a path of the scope", add(with(func(e *ledger.Entry) {
			e.AppliesTo = ledger.Scope{Kind: ledger.Paths, Items: []string{"src/**", "docs/" + address + "/**"}}
		})), "applies to"},
		{"in a command of the scope", add(with(func(e *ledger.Entry) {
			e.AppliesTo = ledger.Scope{Kind: ledger.Commands, Items: []string{"git send-email --to=" + address}}
		})), "applies to"},
		{"in a task of the scope", add(with(func(e *ledger.Entry) {
			e.AppliesTo = ledger.Scope{Kind: ledger.Tasks, Items: []string{"mail " + address}}
		})), "applies to"},
		{"in a condition only a person can confirm", add(with(func(e *ledger.Entry) {
			e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: address + " signs off"}
		})), "until"},
		{"in the path of a condition", add(with(func(e *ledger.Entry) {
			e.Until = ledger.Until{Kind: ledger.UntilExists, Arg: "people/" + address}
		})), "until"},
		{"in refs", add(with(func(e *ledger.Entry) { e.Refs = []string{"src/", address} })), "refs"},
		{"as an SSH remote in refs", add(with(func(e *ledger.Entry) { e.Refs = []string{"git@github.com:org/repo.git"} })), "refs"},
		{"with a fullwidth @", add(with(func(e *ledger.Entry) { e.Statement = "Write to ana\uff20example.com." })), "statement"},
		{"with a small @", add(with(func(e *ledger.Entry) { e.Why = "ana\ufe6bexample.com asked." })), "why"},
		{"in capitals, with plus addressing", add(with(func(e *ledger.Entry) { e.Statement = "Copy ANA+LEDGER@EXAMPLE.CO.UK." })), "statement"},
		{"in a superseding learning", supersede("L-t6w3j8", with(func(e *ledger.Entry) { e.Why = "Asked by " + address + "." })), "why"},
		{"in the reason it ended", end("L-t6w3j8", ledger.Ended{On: today, Reason: address + " said it is done"}), "ended"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, base)
			id, err := tc.op(t.Context(), newStore(dir, "L-a1b2c3"))
			if !errors.Is(err, ledger.ErrEmailAddress) {
				t.Errorf("got %v, want ErrEmailAddress", err)
			}
			if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != tc.field {
				t.Errorf("got %v, want a *FieldError for %q", err, tc.field)
			}
			if id != "" {
				t.Errorf("returned the id %q", id)
			}
			if ledgerIn(t, dir) != base {
				t.Error("the file changed")
			}
		})
	}
}

// TestTextLikeAnEmailIsKept: a learning whose text only looks like an
// email address is recorded, and so is one whose address is split over two
// fields or spelled out, which the check does not catch.
func TestTextLikeAnEmailIsKept(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ledger.Entry)
	}{
		{"a scoped package", func(e *ledger.Entry) { e.Statement = "Install @types/node as a dev dependency." }},
		{"a pinned version", func(e *ledger.Entry) { e.Why = "lodash@4.17.21 fixed the prototype pollution." }},
		{"a decorator", func(e *ledger.Entry) { e.Statement = "Mark every service @Injectable()." }},
		{"a local user", func(e *ledger.Entry) { e.Refs = []string{"user@localhost"} }},
		{"an issue number", func(e *ledger.Entry) { e.Why = "See #1234." }},
		{"an address split over two fields", func(e *ledger.Entry) {
			e.Statement = "Send releases to ana@"
			e.Why = "example.com wants them."
		}},
		{"an address spelled out", func(e *ledger.Entry) { e.Why = "ana at example dot com asked." }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, "")
			e := rule()
			tc.change(&e)
			if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), e); err != nil {
				t.Errorf("Add: %v", err)
			}
		})
	}
}
