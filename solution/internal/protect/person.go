package protect

import (
	"path"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
)

// personCommands are the program's commands that only the person may run:
// they end a learning or lift a block. docs/technical-spec.md, "Commands
// for the person".
var personCommands = map[string]bool{"end": true, "unblock": true}

// personOnly is the reason a shell line that runs one of personCommands
// is refused.
const personOnly = "Refused: `continual-learning end` and `continual-learning unblock` are for the person, in their own terminal, " +
	"since they end a learning and lift a block. Tell the person what you wanted to do. " +
	"To end a learning that is not blocked, when the person says it no longer applies, use the plugin's end tool."

// runsPersonCommand reports whether a command of line may run the
// program with one of personCommands: end or unblock after a word that
// may name the program. Such a word holds "continual-learning", in any
// letter case, as the program's name, its launcher's or a release
// binary's path, and the folder go run builds it from do. The command's
// own name may also be known only when the line runs, as $p, $(...) or a
// glob are, or be go run, which can build the program from its folder
// under any name: the check fails closed on them. A copy of the program
// under another name, or an alias, is not caught.
func runsPersonCommand(line string) bool {
	for cmd := range shellcmd.Split(line) {
		if i := program(cmd.Args); i >= 0 && slices.ContainsFunc(cmd.Args[i+1:], func(w shellcmd.Word) bool { return personCommands[w.Text] }) {
			return true
		}
	}
	return false
}

// program returns the index of the first word of a command's args that
// may name the program, or -1.
func program(args []shellcmd.Word) int {
	if len(args) == 0 {
		return -1
	}
	if args[0].Dynamic || args[0].Pattern != "" {
		return 0
	}
	if path.Base(args[0].Text) == "go" {
		if i := slices.IndexFunc(args, func(w shellcmd.Word) bool { return w.Text == "run" }); i > 0 {
			return i
		}
	}
	return slices.IndexFunc(args, func(w shellcmd.Word) bool {
		return strings.Contains(strings.ToLower(w.Text), "continual-learning")
	})
}
