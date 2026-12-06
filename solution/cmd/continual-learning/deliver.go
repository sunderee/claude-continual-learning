package main

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/brief"
	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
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
// learnings: the brief tells Claude about both.
func (d *deliverer) scoped(k ledger.ScopeKind, match func(item string) bool) []ledger.Entry {
	l, _ := ledger.NewStore(d.project, d.environ).Read()
	if l == nil {
		return nil
	}
	var out []ledger.Entry
	for _, e := range l.Entries {
		if e.Ended.IsZero() && e.AppliesTo.Kind == k && slices.ContainsFunc(e.AppliesTo.Items, match) {
			out = append(out, e)
		}
	}
	return out
}

// claim returns those of es not yet given to Claude in session, marks
// them given, and counts each in state.json.
func (d *deliverer) claim(ctx context.Context, session string, es []ledger.Entry) ([]ledger.Entry, error) {
	if len(es) == 0 {
		return nil, nil
	}
	var fresh []ledger.Entry
	err := d.folder.UpdateSession(ctx, session, func(s *state.Session) {
		fresh = fresh[:0]
		for _, e := range es {
			if !slices.Contains(s.Delivered, e.ID) {
				s.Delivered = append(s.Delivered, e.ID)
				fresh = append(fresh, e)
			}
		}
	})
	if err != nil || len(fresh) == 0 {
		return nil, err
	}
	if err := d.folder.UpdateState(ctx, func(st *state.State) {
		for _, e := range fresh {
			st.Deliveries[e.ID]++
		}
	}); err != nil {
		// The count serves the audit; the learnings still reach Claude.
		d.log.Error("the delivery count could not be kept", "err", err)
	}
	return fresh, nil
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
	fresh, err := d.claim(ctx, e.SessionID, d.scoped(ledger.Paths, func(glob string) bool { return scope.MatchPath(glob, rel) }))
	if err != nil || len(fresh) == 0 {
		return "", err
	}
	return brief.Delivery("Learnings from LEARNINGS.md for "+rel+", which you just read or changed:", fresh), nil
}

// relative returns where the file p names really is, as a path relative
// to the project's root with forward slashes, and false when it is not
// inside the root. A relative p is read from cwd. Links are followed, in
// p and in the root, as far as they exist.
func (d *deliverer) relative(p, cwd string) (string, bool) {
	if p == "" || d.project == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		if !filepath.IsAbs(cwd) {
			return "", false
		}
		p = filepath.Join(cwd, p)
	}
	rel, err := filepath.Rel(realPath(d.project), realPath(p))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// realPath returns p with its links followed. Of a path that does not
// exist, such as a file a call is about to write, the folders that exist
// are followed and the rest is kept as written.
func realPath(p string) string {
	p = filepath.Clean(p)
	var rest []string
	for {
		if found, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(append([]string{found}, rest...)...)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(append([]string{p}, rest...)...)
		}
		rest = append([]string{filepath.Base(p)}, rest...)
		p = parent
	}
}

// task gives the learnings scoped to a task the prompt names.
func (d *deliverer) task(ctx context.Context, e *hook.UserPromptSubmit) (string, error) {
	prompt := scope.ReadPrompt(e.Prompt)
	fresh, err := d.claim(ctx, e.SessionID, d.scoped(ledger.Tasks, prompt.Mentions))
	if err != nil || len(fresh) == 0 {
		return "", err
	}
	return brief.Delivery("Learnings from LEARNINGS.md for the task this prompt asks for:", fresh), nil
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
	line := scope.SplitLine(cmd)
	fresh, err := d.claim(ctx, e.SessionID, d.scoped(ledger.Commands, line.Matches))
	if err != nil || len(fresh) == 0 {
		return "", err
	}
	return brief.Delivery("Stopped once, before this command, to give you the learnings from LEARNINGS.md that apply to it. "+
		"Take them into account; if the command still fits, run it again, and it will not be stopped again in this session.", fresh), nil
}
