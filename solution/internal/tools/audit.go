package tools

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// maxFindings is the most findings one call of audit lists; the rest are
// counted.
const maxFindings = 50

// audit returns what is wrong with the project's instruction files and
// its ledger, as instr.Audit finds it: docs/technical-spec.md, "Keeping
// instructions clean". It changes nothing.
func (l *learnings) audit(ctx context.Context, _ jsontext.Value) (string, error) {
	s, err := l.store()
	if err != nil {
		return "", err
	}
	led, err := s.Read()
	note := ""
	if _, partial := errors.AsType[ledger.ParseErrors](err); err != nil && !partial {
		note = "\nLEARNINGS.md cannot be read, so its learnings are not checked: " + strings.TrimPrefix(err.Error(), "ledger: ")
	} else if partial {
		note = "\nLEARNINGS.md has lines the plugin cannot read; the learnings they are in are not checked. The session-start brief names the lines."
	}
	findings, err := instr.Audit(ctx, l.project, l.environ, led)
	if err != nil {
		return "", fmt.Errorf("the instruction files cannot be read: %w", err)
	}
	if len(findings) == 0 {
		return "No findings: the instruction files and LEARNINGS.md are in order." + note, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Findings on the instruction files and LEARNINGS.md (%d):", len(findings))
	for _, f := range findings[:min(len(findings), maxFindings)] {
		b.WriteString("\n- " + f.String())
	}
	if more := len(findings) - maxFindings; more > 0 {
		fmt.Fprintf(&b, "\n%d more findings are not listed here; the person can run continual-learning doctor in a terminal to see them all.", more)
	}
	b.WriteString(note)
	b.WriteString("\nPropose the fixes to the person. Change an instruction file only with an edit they approve, and LEARNINGS.md only through the tools.")
	return b.String(), nil
}
