package protect

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// A Checker decides on the tool calls of one hook event. It is not safe
// for use by more than one goroutine.
type Checker struct {
	project  string   // "" when there is none
	projects []string // the project's folder, as given and with its links resolved
	ledger   os.FileInfo
	home     string
	environ  []string

	places       map[string]place    // placeOf's answers, by path
	instructions map[string]bool     // isInstruction's answers, by path
	folderCache  map[string][]string // folders' answers, by cwd and folders
	targets      []string            // globTargets' answer
	scrubber     *scrub.Checker
	scrubErr     error
	scrubDone    bool
}

// New returns a checker for project, the absolute path of the project's
// root folder, or "" when there is none. environ gives HOME, for ~ in a
// shell command, and the variables the secret check takes values from, as
// NAME=value.
func New(project string, environ []string) *Checker {
	c := &Checker{environ: environ, places: map[string]place{}, instructions: map[string]bool{}, folderCache: map[string][]string{}}
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, "HOME="); ok && filepath.IsAbs(v) {
			c.home = filepath.Clean(v)
		}
	}
	if project == "" || !filepath.IsAbs(project) {
		return c
	}
	c.project = filepath.Clean(project)
	c.projects = []string{c.project}
	if resolved, err := filepath.EvalSymlinks(c.project); err == nil && resolved != c.project {
		c.projects = append(c.projects, resolved)
	}
	if info, err := os.Stat(filepath.Join(c.project, ledgerName)); err == nil {
		c.ledger = info
	}
	return c
}

// The inputs of the tools the check reads, as far as it reads them.
type (
	fileInput struct {
		FilePath  string `json:"file_path"`
		Content   string `json:"content"`
		NewString string `json:"new_string"`
		Edits     []struct {
			NewString string `json:"new_string"`
		} `json:"edits"`
	}
	notebookInput struct {
		NotebookPath string `json:"notebook_path"`
		NewSource    string `json:"new_source"`
	}
	bashInput struct {
		Command string `json:"command"`
	}
)

// Check returns why the call of tool with input must not run, or "" when
// the plugin has no objection and Claude Code decides as it would without
// it. cwd is the folder the session is in. It refuses:
//
//   - a change to LEARNINGS.md at the project's root, or to anything in
//     .claude/continual-learning/, by Edit, Write, MultiEdit, NotebookEdit
//     or a shell command;
//   - a change to an instruction file whose new text holds what the
//     secret check takes for a secret, or that the check cannot judge;
//   - a shell command that runs the program's end or unblock, which are
//     for the person.
//
// An input that is not what the tool takes is an error.
func (c *Checker) Check(tool string, input jsontext.Value, cwd string) (string, error) {
	switch tool {
	case "Edit", "Write", "MultiEdit", "NotebookEdit", "Bash":
	default:
		return "", nil
	}
	if input.Kind() != '{' {
		return "", fmt.Errorf("protect: the input of %s is not an object", tool)
	}
	if cwd == "" || !filepath.IsAbs(cwd) {
		cwd = c.project
	}
	switch tool {
	case "NotebookEdit":
		var in notebookInput
		if err := json.Unmarshal(input, &in); err != nil {
			return "", fmt.Errorf("protect: the input of %s: %w", tool, err)
		}
		return c.checkFile(in.NotebookPath, cwd, in.NewSource), nil
	case "Bash":
		var in bashInput
		if err := json.Unmarshal(input, &in); err != nil {
			return "", fmt.Errorf("protect: the input of %s: %w", tool, err)
		}
		if runsPersonCommand(in.Command) {
			return personOnly, nil
		}
		if cwd == "" {
			return c.checkBash(in.Command, ""), nil
		}
		return c.checkBash(in.Command, filepath.Clean(cwd)), nil
	}
	var in fileInput
	if err := json.Unmarshal(input, &in); err != nil {
		return "", fmt.Errorf("protect: the input of %s: %w", tool, err)
	}
	texts := []string{in.Content, in.NewString}
	for _, e := range in.Edits {
		texts = append(texts, e.NewString)
	}
	return c.checkFile(in.FilePath, cwd, texts...), nil
}

// checkFile returns why a tool must not write texts to path, or "".
func (c *Checker) checkFile(path, cwd string, texts ...string) string {
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) && cwd != "" {
		path = cwd + string(filepath.Separator) + path
	}
	switch c.placeOf(path) {
	case isLedger:
		return ledgerReason
	case inState:
		return stateReason
	}
	if c.isInstruction(path) {
		return c.checkSecret("this change to "+c.display(path), texts...)
	}
	return ""
}

// checkSecret returns why what, a change to an instruction file, must not
// be made with texts, or "".
func (c *Checker) checkSecret(what string, texts ...string) string {
	if !c.scrubDone {
		c.scrubber, c.scrubErr = scrub.New(c.project, c.environ)
		c.scrubDone = true
	}
	err := c.scrubErr
	if err == nil {
		err = c.scrubber.Check(texts...)
	}
	if err == nil {
		return ""
	}
	if s, ok := errors.AsType[*scrub.SecretError](err); ok {
		return fmt.Sprintf("The continual-learning plugin refused %s, an instruction file: %s. %s",
			what, strings.TrimPrefix(s.Error(), "scrub: "), s.Advice())
	}
	return fmt.Sprintf("The continual-learning plugin refused %s, an instruction file, because its secret check could not run: %s. "+
		"It lets an instruction file change only when it can check the new text for secrets.", what, strings.TrimPrefix(err.Error(), "scrub: "))
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// The reasons Claude is given, word for word.
var (
	ledgerReason = "LEARNINGS.md is the continual-learning plugin's ledger, and only the plugin's tools change it: " +
		"they stamp who recorded each learning and when, and check it for secrets. " +
		"To record a learning, call " + tools.FullName("remember") + "; to end one, call " + tools.FullName("end") +
		"; to set a guard, call " + tools.FullName("guard") + ". Reading the file with Read is allowed."
	stateReason = ".claude/continual-learning/ holds the continual-learning plugin's own state, and only the plugin changes it. " +
		"Leave it as it is; reading it is allowed."

	shellLedgerReason = "This command would change LEARNINGS.md, or names it in a command not known to only read it. " + ledgerReason
	shellStateReason  = "This command would change .claude/continual-learning/, or names it in a command not known to only read it. " + stateReason
	shellAboveReason  = "This command would remove or move a folder that holds LEARNINGS.md or .claude/continual-learning/. " +
		"Name the files you mean instead. " + ledgerReason
	tooLong = fmt.Sprintf("This command is too long for the continual-learning plugin to check that it leaves LEARNINGS.md "+
		"and .claude/continual-learning/ alone: it has more than %d commands, %d file names or %d words, or one command "+
		"comes after more than %d changes of folder. Run it as shorter commands.", maxCommands, maxWords, shellcmd.MaxWords, maxDirs)
)
