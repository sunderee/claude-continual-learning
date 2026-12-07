package main

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/brief"
	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// deliverer gives Claude the learnings scoped to what it is doing, each
// once per session: docs/technical-spec.md, "Scope and delivery". A
// learning scoped to paths comes after Claude reads or changes a file
// there, one scoped to a task with a prompt that names it, and one scoped
// to a command as the reason the first such command is stopped.
type deliverer struct {
	project string
	environ []string
	folder  *state.Folder
	log     *slog.Logger
}

// fileTools are the tools that read or change one file, by the name of
// the input field that holds its path.
var fileTools = map[string]string{
	"Read": "file_path", "Edit": "file_path", "Write": "file_path", "MultiEdit": "file_path",
	"NotebookEdit": "notebook_path",
}

// scoped returns the active learnings of the ledger whose scope is of kind
// k and matches, as match says of each of its items. A ledger that cannot
// be read gives none, and lines that cannot be read leave out only their
// learnings: the brief tells Claude about both. A learning that lives in
// an instruction file reaches Claude through Claude Code, and is left out.
func (d *deliverer) scoped(k ledger.ScopeKind, match func(item string) bool) []ledger.Entry {
	l, _ := ledger.NewStore(d.project, d.environ).Read()
	if l == nil {
		return nil
	}
	var out []ledger.Entry
	for _, e := range l.Entries {
		if e.Ended.IsZero() && e.LivesIn.IsZero() && e.AppliesTo.Kind == k && slices.ContainsFunc(e.AppliesTo.Items, match) {
			out = append(out, e)
		}
	}
	return out
}

// give returns header and the learnings of es not yet given to Claude in
// session, as many as one delivery holds, or "" when none is new. It marks
// those it lists as given and counts each in state.json; those it has no
// room for come with the next call that matches them.
func (d *deliverer) give(ctx context.Context, session, header string, es []ledger.Entry) (string, error) {
	if len(es) == 0 {
		return "", nil
	}
	var text string
	var listed []ledger.Entry
	err := d.folder.UpdateSession(ctx, session, func(s *state.Session) {
		fresh := slices.DeleteFunc(slices.Clone(es), func(e ledger.Entry) bool { return slices.Contains(s.Delivered, e.ID) })
		text, listed = "", nil
		if len(fresh) == 0 {
			return
		}
		var n int
		text, n = brief.Delivery(header, fresh)
		listed = fresh[:n]
		for _, e := range listed {
			s.Delivered = append(s.Delivered, e.ID)
		}
	})
	if err != nil || len(listed) == 0 {
		return "", err
	}
	if err := d.folder.UpdateState(ctx, func(st *state.State) {
		for _, e := range listed {
			st.Deliveries[e.ID]++
			if instr.Counted(e) {
				st.Use(e.ID)
			}
		}
	}); err != nil {
		// The count serves the audit; the learnings still reach Claude.
		d.log.Error("the delivery count could not be kept", "err", err)
	}
	return text, nil
}

// forget lets the learnings given in session come again, and the guards'
// reminders, after Claude Code compacted or cleared its context: a call
// Claude makes without the reminder in its context is reminded again,
// not taken for a breach. A session without a file is left without one.
func (d *deliverer) forget(ctx context.Context, session string) error {
	s, err := d.folder.Session(ctx, session)
	if err != nil || len(s.Delivered) == 0 && len(s.Reminded) == 0 {
		return err
	}
	return d.folder.UpdateSession(ctx, session, func(s *state.Session) { s.Delivered, s.Reminded = nil, nil })
}

// inputText returns the text field name of a tool call's input, or ""
// when the input is not an object or the field is not text.
func inputText(input []byte, name string) string {
	var fields map[string]any
	if json.Unmarshal(input, &fields) != nil {
		return ""
	}
	s, _ := fields[name].(string)
	return s
}

// file gives the learnings scoped to the file a call of a file tool read
// or changed, after the call.
func (d *deliverer) file(ctx context.Context, e *hook.PostToolUse) (string, error) {
	field, ok := fileTools[e.ToolName]
	if !ok {
		return "", nil
	}
	rel, ok := d.relative(inputText(e.ToolInput, field), e.CWD)
	if !ok {
		return "", nil
	}
	return d.give(ctx, e.SessionID, "Learnings from LEARNINGS.md for "+rel+", which you just read or changed:",
		d.scoped(ledger.Paths, func(glob string) bool { return scope.MatchPath(glob, rel) }))
}

// relative returns where the file p names really is, as a path relative
// to the project's root with forward slashes, and false when it is not
// inside the root. A relative p is read from cwd. Links are followed, and
// .. taken after them, as the system does.
func (d *deliverer) relative(p, cwd string) (string, bool) {
	if p == "" || d.project == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		if !filepath.IsAbs(cwd) {
			return "", false
		}
		// Not filepath.Join, which would take .. before following links.
		p = cwd + string(filepath.Separator) + p
	}
	file, ok := realPath(p)
	if !ok {
		return "", false
	}
	root, err := os.Stat(d.project)
	if err != nil {
		return "", false
	}
	// The root is known among the folders that hold the file by what it
	// is, not by how its name is written, so a link to it, or its name in
	// another letter case on a disk that ignores case, still finds it.
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, root) {
			rel, err := filepath.Rel(dir, file)
			return filepath.ToSlash(rel), err == nil
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}

// realPath returns where the absolute path p really is: its links
// followed and each .. taken after the link before it, as the system
// does. Of a path that does not exist yet, such as a file a call is about
// to write, the folders that exist are followed and the names after them
// kept; it returns false when one of those names is . or .., which the
// system could not take either.
func realPath(p string) (string, bool) {
	var rest []string
	for p != "" {
		if found, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(append([]string{found}, rest...)...), true
		}
		p = strings.TrimRight(p, string(filepath.Separator))
		i := strings.LastIndexByte(p, filepath.Separator)
		if i < 0 {
			break
		}
		name := p[i+1:]
		if name == "." || name == ".." {
			break
		}
		rest = append([]string{name}, rest...)
		p = p[:i+1]
	}
	return "", false
}

// task gives the learnings scoped to a task the prompt names.
func (d *deliverer) task(ctx context.Context, e *hook.UserPromptSubmit) (string, error) {
	return d.give(ctx, e.SessionID, "Learnings from LEARNINGS.md for the task this prompt asks for:",
		d.scoped(ledger.Tasks, scope.ReadPrompt(e.Prompt).Mentions))
}

// command gives the learnings scoped to a shell command before it runs,
// as the reason the first such call in a session is stopped. It returns
// "" when none is new to the session, and the call goes on.
func (d *deliverer) command(ctx context.Context, e *hook.PreToolUse) (string, error) {
	if e.ToolName != "Bash" {
		return "", nil
	}
	cmd := inputText(e.ToolInput, "command")
	if strings.TrimSpace(cmd) == "" {
		return "", nil
	}
	// A guarded learning comes with its guard's reminder instead.
	es := slices.DeleteFunc(d.scoped(ledger.Commands, scope.SplitLine(cmd).Matches), func(e ledger.Entry) bool { return e.Guard.Mode != ledger.NoGuard })
	return d.give(ctx, e.SessionID, "Stopped once, before this command, to give you the learnings from LEARNINGS.md that apply to it. "+
		"Take them into account; if the command still fits, run it again, and it will not be stopped again in this session.", es)
}
