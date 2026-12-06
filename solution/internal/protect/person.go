package protect

import (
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

// runsPersonCommand reports whether a command of line runs the program
// with one of personCommands: a word that names the program, by its name,
// its launcher's or a release binary's path, or the folder go run builds
// it from, followed by end or unblock. Names compare without regard to
// letter case, as protected files do. A copy of the program under another
// name is not caught.
func runsPersonCommand(line string) bool {
	for cmd := range shellcmd.Split(line) {
		for i, w := range cmd.Args {
			if !strings.Contains(strings.ToLower(w.Text), "continual-learning") {
				continue
			}
			for _, a := range cmd.Args[i+1:] {
				if personCommands[a.Text] {
					return true
				}
			}
			break
		}
	}
	return false
}
