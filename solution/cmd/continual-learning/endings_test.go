package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// learning returns a learning of the ledger's form, with extra fields.
func learning(id, statement string, fields ...string) string {
	s := "### " + id + " · rule\n" + statement + "\n\n- Why: A reason.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n"
	for _, f := range fields {
		s += "- " + f + "\n"
	}
	return s + "\n"
}

func ledgerOf(entries ...string) string {
	return "# Learnings\n\n## Active\n\n" + strings.Join(entries, "") + "## Ended\n"
}

// git runs git in the project, as a person whose name is Sam.
func (h *hooks) git(args ...string) string {
	h.t.Helper()
	env := append(slices.Clone(h.environ), "GIT_AUTHOR_NAME=Sam", "GIT_AUTHOR_EMAIL=", "GIT_COMMITTER_NAME=Sam", "GIT_COMMITTER_EMAIL=")
	return gittest.Run(h.t, h.project, env, args...)
}

func (h *hooks) file(name, content string) {
	h.t.Helper()
	path := filepath.Join(h.project, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// entries returns the learnings of the project's ledger by id.
func (h *hooks) entries() map[string]ledger.Entry {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.project, "LEARNINGS.md"))
	if err != nil {
		h.t.Fatal(err)
	}
	l, err := ledger.Parse(data)
	if err != nil {
		h.t.Fatal(err)
	}
	out := map[string]ledger.Entry{}
	for _, e := range l.Entries {
		out[e.ID] = e
	}
	return out
}

// brief starts the session and returns the brief.
func (h *hooks) brief(session string) string {
	h.t.Helper()
	_, a := h.sendIn(session, "SessionStart", `,"source":"startup"`)
	return a.HookSpecificOutput.AdditionalContext
}

// repoWithMergedBranch makes the project a repository whose branch
// redesign has a commit of its own, merged into main.
func (h *hooks) repoWithMergedBranch() {
	h.t.Helper()
	h.git("init", "-q", "-b", "main")
	h.file("README.md", "x\n")
	h.git("add", "README.md")
	h.git("commit", "-q", "-m", "start")
	h.git("switch", "-q", "-c", "redesign")
	h.file("src/web/pricing/plans.tsx", "export {};\n")
	h.git("add", "src")
	h.git("commit", "-q", "-m", "redesign")
	h.git("switch", "-q", "main")
}

func TestSessionStartEndsMetConditions(t *testing.T) {
	h := newHooks(t, "Sam")
	h.repoWithMergedBranch()
	h.writeLedger(ledgerOf(
		learning("L-br4nch", "Leave src/web/pricing alone.", "Until: branch `redesign` is merged"),
		learning("L-d4te01", "Keep the banner up.", "Until: date 2026-01-01"),
		learning("L-futur1", "Keep the old API.", "Until: date 2099-01-01"),
		learning("L-p4th01", "Write docs by hand.", "Until: path `docs/generated.md` exists"),
		learning("L-c0nf1r", "Keep the old checkout.", `Until: "once the client signs off"`),
	))
	h.file("docs/generated.md", "x\n")
	got := h.brief("s-1")
	for _, want := range []string{
		"L-d4te01 ended today", "its end date 2026-01-01 came", "Keep the banner up.",
		"L-p4th01 ended today", "path `docs/generated.md` exists",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the brief lacks %q:\n%s", want, got)
		}
	}
	// The branch is not merged yet, and the rest are not met.
	es := h.entries()
	for _, id := range []string{"L-br4nch", "L-futur1", "L-c0nf1r"} {
		if !es[id].Ended.IsZero() || strings.Contains(got, id+" ended") {
			t.Errorf("%s ended: %+v", id, es[id].Ended)
		}
	}
	today := ledger.DateOf(time.Now())
	if e := es["L-d4te01"].Ended; e.On != today || e.Reason != "its end date 2026-01-01 came" {
		t.Errorf("L-d4te01 ended %+v", e)
	}
	// What ended is not listed as applying.
	if strings.Contains(got, "- L-d4te01 (") || !strings.Contains(got, "- L-futur1 (") {
		t.Errorf("the brief lists the wrong learnings:\n%s", got)
	}

	// The branch's tip is kept, so that a merge and a delete before the
	// next check can still be told.
	folder := state.NewFolder(h.project, h.environ, nil)
	if s, err := folder.State(t.Context()); err != nil || s.Tips["L-br4nch"] != strings.TrimSpace(h.git("rev-parse", "redesign")) {
		t.Errorf("tips %v (%v)", s.Tips, err)
	}
	h.git("merge", "-q", "--no-ff", "-m", "merge redesign", "redesign")
	h.git("branch", "-q", "-D", "redesign")
	got = h.brief("s-2")
	if !strings.Contains(got, "L-br4nch ended today, as branch `redesign` is merged") {
		t.Errorf("after the merge the brief lacks the end of L-br4nch:\n%s", got)
	}
	if e := h.entries()["L-br4nch"].Ended; e.Reason != "branch `redesign` is merged" {
		t.Errorf("L-br4nch ended %+v", e)
	}
	if s, err := folder.State(t.Context()); err != nil || len(s.Tips) != 0 {
		t.Errorf("after the end, tips %v (%v)", s.Tips, err)
	}
	// Told once: the next session has nothing more to say about it.
	if got := h.brief("s-3"); strings.Contains(got, "L-br4nch") {
		t.Errorf("a later brief still names L-br4nch:\n%s", got)
	}
}

func TestSessionStartAsksAboutAGoneBranch(t *testing.T) {
	h := newHooks(t, "Sam")
	h.repoWithMergedBranch()
	h.writeLedger(ledgerOf(learning("L-g0ne01", "Leave the API alone.", "Until: branch `api-v2` is merged")))
	got := h.brief("s-1")
	if !strings.Contains(got, "L-g0ne01 ends when branch `api-v2` is merged") || !strings.Contains(got, "Ask the person") || !strings.Contains(got, "call end") {
		t.Errorf("the brief does not ask about the gone branch:\n%s", got)
	}
	if !h.entries()["L-g0ne01"].Ended.IsZero() {
		t.Error("the learning ended")
	}
	// Asked once a week, not at every session.
	if got := h.brief("s-2"); strings.Contains(got, "L-g0ne01 ends when") {
		t.Errorf("the next session asked again:\n%s", got)
	}
	folder := state.NewFolder(h.project, h.environ, nil)
	if err := folder.UpdateState(t.Context(), func(s *state.State) { s.Checked["ask-L-g0ne01"] = time.Now().Add(-8 * 24 * time.Hour) }); err != nil {
		t.Fatal(err)
	}
	if got := h.brief("s-3"); !strings.Contains(got, "L-g0ne01 ends when") {
		t.Errorf("a week later the brief does not ask:\n%s", got)
	}
	// A learning that ends forgets when it was asked about.
	if _, isErr := callEnd(t, h, "L-g0ne01", "The person says api-v2 was merged."); isErr {
		t.Fatal("end failed")
	}
	h.brief("s-4")
	if s, err := folder.State(t.Context()); err != nil || !s.Checked["ask-L-g0ne01"].IsZero() {
		t.Errorf("after the end, state.json still has %v (%v)", s.Checked, err)
	}
}

// callEnd calls the end tool in the project of h.
func callEnd(t *testing.T, h *hooks, id, reason string) (string, bool) {
	t.Helper()
	for _, tool := range tools.ForProject(h.project, h.environ) {
		if tool.Name == "end" {
			text, err := tool.Call(t.Context(), []byte(`{"id":`+quote(id)+`,"reason":`+quote(reason)+`}`))
			if err != nil {
				return err.Error(), true
			}
			return text, false
		}
	}
	t.Fatal("no end tool")
	return "", true
}

func TestSessionStartOutsideARepository(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(learning("L-br4nch", "Leave it.", "Until: branch `redesign` is merged")))
	got := h.brief("s-1")
	if strings.Contains(got, "L-br4nch ends when") || strings.Contains(got, "L-br4nch ended") || !h.entries()["L-br4nch"].Ended.IsZero() {
		t.Errorf("outside a repository the brief says:\n%s", got)
	}
	// Nothing to check writes nothing to the state folder.
	h2 := newHooks(t, "Sam")
	h2.writeLedger(ledgerOf(learning("L-n0c0nd", "Use pnpm.")))
	h2.brief("s-1")
	if _, err := os.Stat(filepath.Join(h2.project, ".claude")); !os.IsNotExist(err) {
		t.Errorf("a ledger without conditions made the state folder: %v", err)
	}
}

func TestSessionStartFlagsStaleReferences(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(
		learning("L-r3fs01", "Deploy with the script.", "Refs: `scripts/deploy.sh`, `src/api/`, `scripts/old.sh`"),
		learning("L-r3fs02", "Read the guide.", "Refs: `README.md`"),
	) + "\n### L-0ld001 · rule\nUse the old script.\n\n- Why: A reason.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-10-01\n- Refs: `scripts/older.sh`\n- Ended: 2026-11-01, it was replaced\n")
	h.file("README.md", "x\n")
	h.file("src/api/users.ts", "x\n")
	h.file("CLAUDE.md", "# Notes\n\nDeploy with `scripts/deploy.sh`.\nBuild with `make build`.\nSee `README.md`.\n")
	h.file("Makefile", "test:\n\tgo test\n")
	got := h.brief("s-1")
	for _, want := range []string{
		"L-r3fs01", "`scripts/deploy.sh` does not exist", "end it",
		"CLAUDE.md line 3", "CLAUDE.md line 4", "`make build` runs the target build, which the Makefile does not have",
		"add no second line",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the brief lacks %q:\n%s", want, got)
		}
	}
	for _, absent := range []string{"L-r3fs02 refers", "CLAUDE.md line 5", "`src/api/` does not exist", "L-0ld001", "older.sh"} {
		if strings.Contains(got, absent) {
			t.Errorf("the brief holds %q:\n%s", absent, got)
		}
	}
	// A learning is flagged once, for the first reference that is gone.
	if n := strings.Count(got, "L-r3fs01 refers"); n != 1 || strings.Contains(got, "old.sh") {
		t.Errorf("L-r3fs01 is flagged %d times:\n%s", n, got)
	}
}

// TestOneRefusedEndKeepsNoOtherFromEnding: when the store refuses to end
// one learning, as for a reason that looks like a secret, the others whose
// conditions are met still end.
func TestOneRefusedEndKeepsNoOtherFromEnding(t *testing.T) {
	h := newHooks(t, "Sam")
	secret := "ghp_" + strings.Repeat("aB3dE5", 6)
	h.writeLedger(ledgerOf(
		learning("L-s3cr3t", "Wait for the token file.", "Until: path `"+secret+"` exists"),
		learning("L-d4te01", "Keep the banner up.", "Until: date 2026-01-01"),
	))
	h.file(secret, "x\n")
	_, a := h.sendInLogged("s-1", "SessionStart", `,"source":"startup"`)
	es := h.entries()
	if es["L-d4te01"].Ended.IsZero() || !strings.Contains(a.HookSpecificOutput.AdditionalContext, "L-d4te01 ended today") {
		t.Errorf("L-d4te01 did not end:\n%s", a.HookSpecificOutput.AdditionalContext)
	}
	if !es["L-s3cr3t"].Ended.IsZero() {
		t.Error("the learning whose reason holds a secret ended")
	}
	if log := errorLog(t, h.project); !strings.Contains(log, "L-s3cr3t") || strings.Contains(log, secret) {
		t.Errorf("errors.log = %q, want L-s3cr3t named and no secret", log)
	}
}

func TestStopEndsAndThePromptTells(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(learning("L-p4th01", "Write docs by hand.", "Until: path `docs/generated.md` exists")))
	if got := h.brief("s-1"); strings.Contains(got, "L-p4th01 ended") {
		t.Fatalf("ended at the start:\n%s", got)
	}
	h.file("docs/generated.md", "x\n")
	// A Stop soon after a check checks nothing.
	h.sendIn("s-1", "Stop", `,"stop_hook_active":false`)
	if !h.entries()["L-p4th01"].Ended.IsZero() {
		t.Fatal("a Stop right after the session started checked the conditions again")
	}
	folder := state.NewFolder(h.project, h.environ, nil)
	if err := folder.UpdateState(t.Context(), func(s *state.State) { s.Checked["end-conditions"] = time.Now().Add(-time.Hour) }); err != nil {
		t.Fatal(err)
	}
	if out, _ := h.sendIn("s-1", "Stop", `,"stop_hook_active":false`); out != "" {
		t.Errorf("Stop answered %q", out)
	}
	if h.entries()["L-p4th01"].Ended.IsZero() {
		t.Fatal("Stop did not end the learning")
	}
	_, a := h.sendIn("s-1", "UserPromptSubmit", `,"prompt":"Go on."`)
	got := a.HookSpecificOutput.AdditionalContext
	if !strings.Contains(got, "L-p4th01") || !strings.Contains(got, "Write docs by hand.") || !strings.Contains(got, "path `docs/generated.md` exists") || !strings.Contains(got, "no longer apply") {
		t.Errorf("the next prompt got %q", got)
	}
	if _, a := h.sendIn("s-1", "UserPromptSubmit", `,"prompt":"And then?"`); strings.Contains(a.HookSpecificOutput.AdditionalContext, "L-p4th01") {
		t.Errorf("a second prompt was told again: %q", a.HookSpecificOutput.AdditionalContext)
	}
	// Another session was never told the learning applied, so it is not told it ended.
	if _, a := h.sendIn("s-2", "UserPromptSubmit", `,"prompt":"Hello."`); strings.Contains(a.HookSpecificOutput.AdditionalContext, "L-p4th01") {
		t.Errorf("another session was told: %q", a.HookSpecificOutput.AdditionalContext)
	}
}

// TestManyEndingsAndAsksFitTheBrief: with more endings and questions than
// the brief has notices for, every question stamped as asked is in the
// brief, and every learning that ended is named or counted there.
func TestManyEndingsAndAsksFitTheBrief(t *testing.T) {
	h := newHooks(t, "Sam")
	h.repoWithMergedBranch()
	var es []string
	for i := range 12 {
		es = append(es, learning(fmt.Sprintf("L-d4t%03d", i), fmt.Sprintf("Rule %d.", i), "Until: date 2026-01-01"))
	}
	for i := range 5 {
		es = append(es, learning(fmt.Sprintf("L-g0n%03d", i), fmt.Sprintf("Gone %d.", i), fmt.Sprintf("Until: branch `gone-%d` is merged", i)))
	}
	h.writeLedger(ledgerOf(es...))
	got := h.brief("s-1")
	folder := state.NewFolder(h.project, h.environ, nil)
	st, err := folder.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for i := range 5 {
		id := fmt.Sprintf("L-g0n%03d", i)
		stamped := !st.Checked["ask-"+id].IsZero()
		if stamped != strings.Contains(got, id+" ends when") {
			t.Errorf("%s: stamped %v, in the brief %v", id, stamped, !stamped)
		}
		if stamped {
			asked++
		}
	}
	if asked != 3 {
		t.Errorf("%d questions asked, want 3", asked)
	}
	for i := range 12 {
		if id := fmt.Sprintf("L-d4t%03d", i); !strings.Contains(got, id) {
			t.Errorf("the brief does not name %s, which ended", id)
		}
	}
	if !strings.Contains(got, "9 more learnings ended today") || strings.Contains(got, "more notices") {
		t.Errorf("the brief:\n%s", got)
	}
	// The next session asks the two left.
	got = h.brief("s-2")
	if n := strings.Count(got, " ends when "); n != 2 {
		t.Errorf("the next session asks %d questions, want 2:\n%s", n, got)
	}
}

// TestCheckKeepsTipsItDidNotRead: a tip kept for a learning that the
// check's reading of the ledger does not have, as one recorded while the
// check ran, stays; one for a learning that ended goes.
func TestCheckKeepsTipsItDidNotRead(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(learning("L-d4te01", "Keep the banner up.", "Until: date 2099-01-01")) +
		"\n### L-0ld001 · rule\nOld.\n\n- Why: A reason.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-10-01\n- Until: branch `old` is merged\n- Ended: 2026-11-01, branch `old` is merged\n")
	folder := state.NewFolder(h.project, h.environ, nil)
	recorded, old := strings.Repeat("a", 40), strings.Repeat("b", 40)
	if err := folder.UpdateState(t.Context(), func(s *state.State) { s.Tips["L-n3w001"], s.Tips["L-0ld001"] = recorded, old }); err != nil {
		t.Fatal(err)
	}
	h.brief("s-1")
	s, err := folder.State(t.Context())
	if err != nil || s.Tips["L-n3w001"] != recorded || s.Tips["L-0ld001"] != "" {
		t.Errorf("tips %v (%v), want only L-n3w001's", s.Tips, err)
	}
}

// TestTellWaitsForAReadableLedger: what ended at a Stop is told once the
// ledger can be read, and a ledger with a line the parser cannot read
// still tells what it can.
func TestTellWaitsForAReadableLedger(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(learning("L-p4th01", "Write docs by hand.", "Until: path `docs/generated.md` exists")))
	h.brief("s-1")
	h.file("docs/generated.md", "x\n")
	folder := state.NewFolder(h.project, h.environ, nil)
	if err := folder.UpdateState(t.Context(), func(s *state.State) { s.Checked["end-conditions"] = time.Now().Add(-time.Hour) }); err != nil {
		t.Fatal(err)
	}
	h.sendIn("s-1", "Stop", `,"stop_hook_active":false`)
	ledgerPath := filepath.Join(h.project, "LEARNINGS.md")
	saved, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}

	// A ledger that is a link cannot be read: nothing is told, and nothing
	// is forgotten.
	elsewhere := filepath.Join(t.TempDir(), "LEARNINGS.md")
	if err := os.WriteFile(elsewhere, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ledgerPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, ledgerPath); err != nil {
		t.Fatal(err)
	}
	if _, a := h.sendInLogged("s-1", "UserPromptSubmit", `,"prompt":"Go on."`); strings.Contains(a.HookSpecificOutput.AdditionalContext, "L-p4th01") {
		t.Errorf("told through a linked ledger: %q", a.HookSpecificOutput.AdditionalContext)
	}

	// With the file back, and a line the parser cannot read added, it is
	// told.
	if err := os.Remove(ledgerPath); err != nil {
		t.Fatal(err)
	}
	h.writeLedger(string(saved) + "\n### L-br0k3n · rule\nNo fields.\n")
	_, a := h.sendInLogged("s-1", "UserPromptSubmit", `,"prompt":"Go on."`)
	if !strings.Contains(a.HookSpecificOutput.AdditionalContext, "L-p4th01") {
		t.Errorf("not told once the ledger can be read: %q", a.HookSpecificOutput.AdditionalContext)
	}
}

// TestEndsNotRetriedForAFileError: when the ledger cannot be written, the
// ends are not tried again one by one, as they are for a refused reason.
func TestEndsNotRetriedForAFileError(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(
		learning("L-d4te01", "One.", "Until: date 2026-01-01"),
		learning("L-d4te02", "Two.", "Until: date 2026-01-01"),
	))
	if err := os.Chmod(filepath.Join(h.project, "LEARNINGS.md"), 0o400); err != nil {
		t.Fatal(err)
	}
	h.sendInLogged("s-1", "SessionStart", `,"source":"startup"`)
	if log := errorLog(t, h.project); log == "" || strings.Contains(log, "could not be ended") {
		t.Errorf("errors.log = %q, want one error for the file and no retries", log)
	}
}

// TestIgnoredPathsAreNotStale: a path git ignores is made locally, as .env
// is, so a line or a learning that names it is not flagged when it is
// missing. Outside a repository, it is.
func TestIgnoredPathsAreNotStale(t *testing.T) {
	h := newHooks(t, "Sam")
	h.file("CLAUDE.md", "# Notes\n\nCopy `.env.example` to `.env` first.\nDeploy with `scripts/deploy.sh`.\n")
	h.file(".env.example", "A=1\n")
	h.writeLedger(ledgerOf(learning("L-3nv001", "Keep secrets in .env.", "Refs: `.env`")))
	got := h.brief("s-1")
	if !strings.Contains(got, "CLAUDE.md line 3") || !strings.Contains(got, "L-3nv001 refers") {
		t.Errorf("outside a repository, .env is flagged as missing:\n%s", got)
	}
	h.git("init", "-q")
	h.file(".gitignore", ".env\n")
	got = h.brief("s-2")
	if strings.Contains(got, "CLAUDE.md line 3") || strings.Contains(got, "L-3nv001 refers") || !strings.Contains(got, "CLAUDE.md line 4") {
		t.Errorf("with .env ignored:\n%s", got)
	}
}
