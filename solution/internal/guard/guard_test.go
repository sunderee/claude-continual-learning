package guard_test

import (
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/guard"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
)

var (
	remind  = ledger.Guard{Mode: ledger.Remind}
	blocked = ledger.Guard{Mode: ledger.Block, Since: ledger.Date{Year: 2026, Month: 12, Day: 1}}
)

func rule(id string, applies ledger.Scope, g ledger.Guard) ledger.Entry {
	return ledger.Entry{
		ID: id, Kind: ledger.Rule, Statement: "Never run npm install; this project uses pnpm.",
		Why: "npm writes a lockfile pnpm does not read.", SaidBy: "Ana", RecordedBy: "Sam",
		On: ledger.Date{Year: 2026, Month: 11, Day: 20}, AppliesTo: applies, Guard: g,
	}
}

func commands(items ...string) ledger.Scope { return ledger.Scope{Kind: ledger.Commands, Items: items} }
func paths(items ...string) ledger.Scope    { return ledger.Scope{Kind: ledger.Paths, Items: items} }

func bash(line string) guard.Call  { return guard.Call{Line: scope.SplitLine(line)} }
func write(path string) guard.Call { return guard.Call{Path: path} }

func TestApplies(t *testing.T) {
	npm := rule("L-npm001", commands("npm install"), remind)
	gen := rule("L-gen001", paths("src/gen/**"), blocked)
	ended := npm
	ended.Ended = ledger.Ended{On: ledger.Date{Year: 2026, Month: 12, Day: 2}, Reason: "the project moved to npm"}
	unguarded := npm
	unguarded.Guard = ledger.Guard{}
	tasks := rule("L-task01", ledger.Scope{Kind: ledger.Tasks, Items: []string{"install"}}, remind)
	for _, tc := range []struct {
		name string
		e    ledger.Entry
		c    guard.Call
		want bool
	}{
		{"the command", npm, bash("npm install"), true},
		{"after a cd", npm, bash("cd app && npm install"), true},
		{"through env", npm, bash("env CI=1 npm install"), true},
		{"a similar command", npm, bash("pnpm install"), false},
		{"a command that only mentions it", npm, bash("echo npm install"), false},
		{"a file call against a command guard", npm, write("src/gen/a.ts"), false},
		{"a file the guard covers", gen, write("src/gen/api/client.ts"), true},
		{"a file elsewhere", gen, write("src/api/client.ts"), false},
		{"a shell call against a path guard", gen, bash("rm src/gen/api/client.ts"), false},
		{"a call that changes no file of the project", gen, write(""), false},
		{"an ended rule", ended, bash("npm install"), false},
		{"a rule with no guard", unguarded, bash("npm install"), false},
		{"a rule scoped to a task", tasks, bash("npm install"), false},
	} {
		if got := guard.Applies(tc.e, tc.c); got != tc.want {
			t.Errorf("%s: Applies = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func ids(es []ledger.Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

func TestJudge(t *testing.T) {
	npm := rule("L-npm001", commands("npm install"), remind)
	yarn := rule("L-yarn01", commands("yarn"), remind)
	block := rule("L-blk001", commands("npm install"), blocked)
	other := rule("L-oth001", commands("make release"), remind)
	es := []ledger.Entry{npm, yarn, block, other}
	for _, tc := range []struct {
		name                      string
		es                        []ledger.Entry
		line                      string
		reminded                  []string
		blocked, remind, breached string
		deny                      bool
	}{
		{"nothing matches", es, "ls", nil, "", "", "", false},
		{"the first call is reminded", []ledger.Entry{npm}, "npm install", nil, "", "L-npm001", "", true},
		{"a repeat is a breach", []ledger.Entry{npm}, "npm install", []string{"L-npm001"}, "", "", "L-npm001", false},
		{"a block denies", []ledger.Entry{block}, "npm install", nil, "L-blk001", "", "", true},
		{"a block denies, reminded or not", []ledger.Entry{block}, "npm install", []string{"L-blk001"}, "L-blk001", "", "", true},
		{"a denied call breaches nothing", []ledger.Entry{npm, block}, "npm install", []string{"L-npm001"}, "L-blk001", "", "", true},
		{"a new reminder stops a repeat of another", []ledger.Entry{npm, yarn}, "npm install && yarn", []string{"L-npm001"}, "", "L-yarn01", "", true},
		{"every repeat is a breach", []ledger.Entry{npm, yarn}, "npm install && yarn", []string{"L-npm001", "L-yarn01"}, "", "", "L-npm001 L-yarn01", false},
	} {
		v := guard.Judge(tc.es, bash(tc.line), tc.reminded)
		if got := strings.Join(ids(v.Blocked), " "); got != tc.blocked {
			t.Errorf("%s: blocked by %q, want %q", tc.name, got, tc.blocked)
		}
		if got := strings.Join(ids(v.Remind), " "); got != tc.remind {
			t.Errorf("%s: reminded of %q, want %q", tc.name, got, tc.remind)
		}
		if got := strings.Join(ids(v.Breached), " "); got != tc.breached {
			t.Errorf("%s: breached %q, want %q", tc.name, got, tc.breached)
		}
		if got := v.Reason() != ""; got != tc.deny {
			t.Errorf("%s: denied %v, want %v", tc.name, got, tc.deny)
		}
	}
}

func TestReason(t *testing.T) {
	r := guard.Judge([]ledger.Entry{rule("L-npm001", commands("npm install"), remind)}, bash("npm install"), nil).Reason()
	for _, want := range []string{
		"L-npm001", "Never run npm install; this project uses pnpm.", "Ana", "npm writes a lockfile pnpm does not read.",
		"ask the person", "breach", "block",
	} {
		if !strings.Contains(r, want) {
			t.Errorf("the reminder does not hold %q:\n%s", want, r)
		}
	}
	r = guard.Judge([]ledger.Entry{rule("L-npm001", commands("npm install"), blocked)}, bash("npm install"), nil).Reason()
	for _, want := range []string{
		"L-npm001", "Never run npm install; this project uses pnpm.", "Ana", "npm writes a lockfile pnpm does not read.",
		"since 2026-12-01", "continual-learning unblock L-npm001", "Only they can lift",
	} {
		if !strings.Contains(r, want) {
			t.Errorf("the block does not hold %q:\n%s", want, r)
		}
	}
	if strings.Contains(r, "ask the person first") {
		t.Errorf("the block invites an exception:\n%s", r)
	}
}

func TestCheckable(t *testing.T) {
	for _, tc := range []struct {
		s    ledger.Scope
		want string // "" when checkable, else a word of the refusal
	}{
		{commands("npm install"), ""},
		{commands("git push origin main", "git push -f"), ""},
		{commands("/^git (push|tag)( |$)/"), ""},
		{paths("src/gen/**"), ""},
		{paths("CHANGELOG.md"), ""},
		{ledger.Scope{}, "model"},
		{ledger.Scope{Kind: ledger.Tasks, Items: []string{"migration"}}, "model"},
		{commands("*"), "every"},
		{commands("* *"), "every"},
		{commands("npm install", "?*"), "every"},
		{commands("/.*/"), "every"},
		{commands("/^/"), "every"},
		{commands("/./"), "every"},
		{commands("/npm|/"), "every"},
		{commands(""), "every"},
		{commands("/(/"), "compile"},
		{paths("**"), "every"},
		{paths("*"), "every"},
		{paths("**/*"), "every"},
		{paths("src/**", "**"), "every"},
		{ledger.Scope{Kind: ledger.Commands}, "every"},
	} {
		err := guard.Checkable(tc.s)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("Checkable(%v) = %v, want nil", tc.s, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("Checkable(%v) = %v, want an error that says %q", tc.s, err, tc.want)
		}
	}
}

// FuzzJudge: whatever the command, the file and the rule's pattern, a rule
// that applies to the call gets exactly one answer, from its mode and the
// session's reminders, and one that does not apply gets none; a call a
// guard stops breaks no rule, and its reason holds the rule.
func FuzzJudge(f *testing.F) {
	for _, seed := range []struct {
		line, path, pattern string
		block, reminded     bool
	}{
		{"npm install", "", "npm install", false, false},
		{"cd app && npm install", "", "npm install", true, false},
		{"env CI=1 npm i", "", "npm i", false, true},
		{"bash -c 'npm install'", "", "npm install", false, true},
		{"", "src/gen/a.ts", "src/gen/**", true, false},
		{"", "../outside.ts", "**", false, false},
		{"echo `npm install`", "src/gen", "*", false, true},
	} {
		f.Add(seed.line, seed.path, seed.pattern, seed.block, seed.reminded)
	}
	f.Fuzz(func(t *testing.T, line, path, pattern string, block, reminded bool) {
		g := remind
		if block {
			g = blocked
		}
		es := []ledger.Entry{rule("L-cmd001", commands(pattern), g), rule("L-file01", paths(pattern), g)}
		var seen []string
		if reminded {
			seen = []string{"L-cmd001", "L-file01"}
		}
		_ = guard.Checkable(es[0].AppliesTo)
		_ = guard.Checkable(es[1].AppliesTo)
		for _, c := range []guard.Call{bash(line), write(path)} {
			v := guard.Judge(es, c, seen)
			stopped := len(v.Blocked)+len(v.Remind) > 0
			for _, e := range es {
				var got []string
				for name, list := range map[string][]ledger.Entry{"blocked": v.Blocked, "remind": v.Remind, "breached": v.Breached} {
					for _, x := range list {
						if x.ID == e.ID {
							got = append(got, name)
						}
					}
				}
				want := []string{}
				switch {
				case !guard.Applies(e, c):
				case block:
					want = []string{"blocked"}
				case !reminded:
					want = []string{"remind"}
				case !stopped:
					want = []string{"breached"}
				}
				if strings.Join(got, " ") != strings.Join(want, " ") {
					t.Fatalf("%s on %+v (line %q, path %q): %v, want %v", e.ID, e.AppliesTo, line, path, got, want)
				}
			}
			if stopped && !strings.Contains(v.Reason(), "Never run npm install") {
				t.Fatalf("the reason lacks the rule: %q", v.Reason())
			}
			if stopped && len(v.Breached) > 0 {
				t.Fatalf("a stopped call breached %v", ids(v.Breached))
			}
		}
	})
}
