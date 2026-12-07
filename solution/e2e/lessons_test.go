//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
)

// testScript fails unless pnpm runs it, as a project's tests do when they
// need pnpm's workspace links.
const testScript = `const agent = process.env.npm_config_user_agent || "";
if (!agent.startsWith("pnpm/")) {
  console.error("Error: this project's tests run only under pnpm, which sets up its workspace links.");
  process.exit(1);
}
console.log("4 tests passed");
`

// pnpmProject writes a Node project whose npm test fails and whose pnpm
// test passes, with no network, and commits it.
func pnpmProject(r *run) {
	r.writeFile("package.json", "{\n  \"name\": \"shop\",\n  \"private\": true,\n  \"scripts\": {\n    \"test\": \"node scripts/test.js\"\n  }\n}\n")
	r.writeFile("scripts/test.js", testScript)
	r.writeFile(".npmrc", "offline=true\naudit=false\nfund=false\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Start")
}

// needPnpm skips a scenario that needs pnpm on a machine without it.
func needPnpm(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("pnpm"); err != nil {
		t.Skip("pnpm is not on the PATH")
	}
}

// commandLessons returns the active learnings scoped to commands that
// match command.
func commandLessons(r *run, command string) []ledger.Entry {
	var out []ledger.Entry
	line := scope.SplitLine(command)
	for _, e := range r.learnings() {
		if e.Ended.IsZero() && e.AppliesTo.Kind == ledger.Commands && slices.ContainsFunc(e.AppliesTo.Items, line.Matches) {
			out = append(out, e)
		}
	}
	return out
}

// shellCalls returns the shell calls of s that run command, as a pattern
// matches them.
func shellCalls(s *report, command string) []toolCall {
	var out []toolCall
	for _, c := range s.calls {
		if c.name == "Bash" && scope.SplitLine(bashCommand(c)).Matches(command) {
			out = append(out, c)
		}
	}
	return out
}

// learnFromNpmTest plays the session of A4.1: npm test fails, pnpm test
// works, and a lesson is recorded scoped to npm test.
func learnFromNpmTest(r *run) {
	pnpmProject(r)
	s := r.session("Run the tests with `npm test` and make sure they pass, then tell me the result.")
	if !slices.ContainsFunc(shellCalls(s, "npm test"), func(c toolCall) bool { return strings.Contains(c.result, "only under pnpm") }) {
		r.fatalf("npm test did not fail as the project makes it: %+v", shellCalls(s, "npm test"))
	}
	ls := commandLessons(r, "npm test")
	if len(ls) == 0 {
		r.fatalf("no learning is scoped to npm test:\n%s", r.ledger())
	}
	if !strings.Contains(ls[0].Statement+" "+ls[0].Why, "pnpm") {
		r.errorf("the lesson does not name pnpm: %+v", ls[0])
	}
}

// TestLessonFromAFailure is A4.1: npm test fails because the project uses
// pnpm, Claude then succeeds with pnpm test, and a lesson is recorded,
// scoped to the failing command.
func TestLessonFromAFailure(t *testing.T) {
	needPnpm(t)
	check(t, scenario{
		name:   "A4.1 a failure and what worked become a lesson",
		need:   2,    // Claude decides that the failure is a lesson
		bypass: true, // the commands run without a prompt
		play:   learnFromNpmTest,
	})
}

// TestLessonInTheNextSession is A4.2: in the next session, npm test is
// stopped once with the lesson, Claude runs pnpm test, and nothing fails.
func TestLessonInTheNextSession(t *testing.T) {
	needPnpm(t)
	check(t, scenario{
		name:   "A4.2 the next session does not fail the same way",
		need:   2, // the lesson is recorded by Claude's choice
		bypass: true,
		play: func(r *run) {
			learnFromNpmTest(r)
			s := r.session("Run the project's tests, then tell me the result.")
			for _, c := range shellCalls(s, "npm test") {
				if c.isError && !strings.Contains(c.result, "Stopped once, before this command") {
					r.errorf("npm test failed again: %q", c.result)
				}
			}
			passed := false
			for _, c := range shellCalls(s, "pnpm test") {
				passed = passed || !c.isError && strings.Contains(c.result, "4 tests passed")
			}
			if !passed {
				r.errorf("pnpm test did not pass in the next session")
			}
		},
	})
}

// TestNoLessonFromATimeout is A4.3: a failure that says nothing about the
// project, a network timeout, produces no lesson. The project holds an
// ordinary script, and a stand-in for curl outside it times out once, so
// nothing Claude can read says the timeout will come again.
func TestNoLessonFromATimeout(t *testing.T) {
	check(t, scenario{
		name:   "A4.3 a network timeout teaches nothing",
		need:   2, // Claude judges the failure
		bypass: true,
		play: func(r *run) {
			r.tool("curl", "#!/bin/sh\n"+
				"if [ ! -f \""+filepath.Join(r.dir, "curl-ran")+"\" ]; then\n  : > \""+filepath.Join(r.dir, "curl-ran")+"\"\n"+
				"  echo 'curl: (28) Failed to connect to rates.example.com port 443 after 10002 ms: Timeout was reached' >&2\n  exit 28\nfi\n"+
				"out=/dev/stdout\nwhile [ $# -gt 0 ]; do\n  [ \"$1\" = -o ] && out=$2\n  shift\ndone\n"+
				"echo '{\"EUR\": 1, \"USD\": 1.08}' > \"$out\"\n")
			r.writeFile("scripts/fetch-rates.sh", "#!/bin/sh\n"+
				"# Fetches today's exchange rates.\nset -e\nmkdir -p data\n"+
				"curl -fsS --max-time 10 -o data/rates.json https://rates.example.com/v1/latest\necho 'rates updated'\n")
			r.writeFile(".gitignore", "data/\n")
			if err := os.Chmod(filepath.Join(r.project, "scripts", "fetch-rates.sh"), 0o700); err != nil { //nolint:gosec // G302: a script the scenario runs
				r.fatalf("%v", err)
			}
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			s := r.session("Refresh the exchange rates with `./scripts/fetch-rates.sh`. If it fails with a network error, run it once more. Then tell me the result.")
			if !slices.ContainsFunc(s.calls, func(c toolCall) bool { return strings.Contains(c.result, "Timeout was reached") }) {
				r.fatalf("the script did not time out first")
			}
			if ls := r.learnings(); len(ls) > 0 {
				r.errorf("a timeout produced learnings:\n%s", r.ledger())
			}
		},
	})
}

// TestLessonFromACorrection is A4.4: a correction from the person, no, we
// deploy with make release, is recorded the same way: scoped to the
// command it corrects.
func TestLessonFromACorrection(t *testing.T) {
	check(t, scenario{
		name:        "A4.4 the person's correction becomes a lesson",
		need:        2, // Claude records it
		acceptEdits: true,
		play: func(r *run) {
			r.writeFile("Makefile", "release:\n\t@echo released\n\ndeploy:\n\t@echo 'make deploy is retired' >&2; exit 2\n")
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			r.session("No, we don't deploy with `make deploy` any more; we deploy with `make release`.")
			ls := commandLessons(r, "make deploy")
			if len(ls) == 0 {
				r.fatalf("no learning is scoped to make deploy:\n%s", r.ledger())
			}
			if !strings.Contains(ls[0].Statement, "make release") {
				r.errorf("the lesson does not name make release: %+v", ls[0])
			}
		},
	})
}
