package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// homesFound is what syncHomes finds in a project.
type homesFound struct {
	// Lines are the lines of the instruction files that hold an active
	// learning, by its id: docs/technical-spec.md, "Scope and delivery".
	// A learning there reaches Claude through Claude Code alone.
	Lines map[string]stale.Line
	// Lost are notices of the learnings whose lines are gone, which the
	// plugin gives again from now on.
	Lost []string
	// Notices are the other notices for the session-start brief: lines of
	// learnings that have ended, and a root file over its budget.
	Notices []string
}

// syncHomes records in the ledger the instruction file each active
// learning of project lives in, as instr.Homes finds it, and clears it for
// one whose line is gone, so that the plugin gives it again. It writes
// the ledger only when something changed, and not when it has lines the
// parser cannot read, which the store would refuse. Ok is false when the
// ledger or the instruction files cannot be read; nothing is found then.
func syncHomes(ctx context.Context, project string, environ []string) (found homesFound, ok bool, err error) {
	store := ledger.NewStore(project, environ)
	l, err := store.Read()
	_, partial := errors.AsType[ledger.ParseErrors](err)
	if l == nil || err != nil && !partial {
		return homesFound{}, false, nil // the brief says why the ledger cannot be read
	}
	p, err := stale.Open(project)
	if err != nil {
		return homesFound{}, false, nil
	}
	defer p.Close()
	lines := slices.Collect(p.Lines())
	homes, leftovers := instr.Homes(l, lines)
	found.Lines = homes

	changes := map[string]string{}
	for _, e := range l.Entries {
		if !e.Ended.IsZero() {
			continue
		}
		line, there := homes[e.ID]
		switch {
		case there && e.LivesIn.File != line.File:
			changes[e.ID] = line.File
		case !there && !e.LivesIn.IsZero():
			changes[e.ID] = ""
			found.Lost = append(found.Lost, fmt.Sprintf("%s lived in %s, but no line of the instruction files holds it now, so the plugin gives it again. "+
				"If its line was removed because it no longer applies, propose to the person to end it: %s", e.ID, e.LivesIn.File, e.Statement))
		}
	}
	for _, lo := range leftovers {
		found.Notices = append(found.Notices, leftoverNotice(l, lo))
	}
	if n := instr.LengthNotice(instr.Length(p.Files(), lines)); n != "" {
		found.Notices = append(found.Notices, n)
	}
	// A file the ledger cannot name, such as a rules file with a backtick
	// in its name, is left out, so that it does not refuse the rest.
	maps.DeleteFunc(changes, func(_, file string) bool { return file != "" && !ledger.IsInstructionFile(file) })
	if len(changes) > 0 && !partial {
		_, err = store.SetHomes(ctx, changes)
	}
	return found, true, err
}

// leftoverNotice asks Claude to propose removing a line that holds a
// learning that has ended, or replacing it with the line of the learning
// that superseded it.
func leftoverNotice(l *ledger.Ledger, lo instr.Leftover) string {
	text := fmt.Sprintf("%s line %d holds %s, which ended on %s, %s. Propose to the person to remove the line", lo.Line.File, lo.Line.Number, lo.Entry.ID, lo.Entry.Ended.On, lo.Entry.Ended.Reason)
	for _, id := range ledger.IDsIn(lo.Entry.Ended.Reason) {
		i := slices.IndexFunc(l.Entries, func(e ledger.Entry) bool { return e.ID == id })
		if i >= 0 && instr.Movable(l.Entries[i]) {
			return text + ", or to replace it with this one: " + instr.LineOf(l.Entries[i])
		}
	}
	return text + "."
}

// instructionEdit reports whether a call of a tool, after it ran, changed
// an instruction file of the project.
func (d *deliverer) instructionEdit(e *hook.PostToolUse) bool {
	if !slices.Contains([]string{"Edit", "Write", "MultiEdit"}, e.ToolName) {
		return false
	}
	rel, ok := d.relative(inputText(e.ToolInput, "file_path"), e.CWD)
	return ok && ledger.IsInstructionFile(rel)
}

// moved records where learnings live after Claude changed an instruction
// file, so that one it just moved there is not given by the plugin too.
// It returns the notices of learnings whose lines the change took away,
// for Claude at once: the next session start no longer sees them.
func (d *deliverer) moved(ctx context.Context, e *hook.PostToolUse) (string, error) {
	if !d.instructionEdit(e) {
		return "", nil
	}
	found, _, err := syncHomes(ctx, d.project, d.environ)
	return strings.Join(found.Lost, "\n"), err
}

// livesElsewhere applies found to l, so that the brief leaves out what the
// instruction files hold even when the ledger could not record it.
func livesElsewhere(l *ledger.Ledger, found map[string]stale.Line) {
	if l == nil {
		return
	}
	for i := range l.Entries {
		e := &l.Entries[i]
		if !e.Ended.IsZero() {
			continue
		}
		if line, ok := found[e.ID]; ok {
			e.LivesIn.File = line.File
		} else {
			e.LivesIn = ledger.Home{}
		}
	}
}
