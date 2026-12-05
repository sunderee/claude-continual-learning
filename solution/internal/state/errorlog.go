package state

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
)

// ErrorLogLimit is the size errors.log may reach before it replaces
// errors.log.old, so the two together stay under twice this many bytes.
const ErrorLogLimit = 256 << 10

// ErrorLog appends the program's own errors to errors.log in a project's
// state folder. It creates the folder on its first write, with a .gitignore
// holding a single *, so git never sees the folder. It writes through the
// state folder as Folder does, so a state folder that is a symbolic link
// is refused and the record goes to the fallback.
//
// Every record passes the secret check first, like everything the program
// keeps: docs/technical-spec.md, "Secret checks". A record that holds what
// looks like a secret, or that the check could not judge, is replaced by
// one line saying it was withheld and why, never by any of its text.
//
// Each Write appends p with one write call on a file opened for appending,
// so records from concurrent processes do not mix. Writing a record per
// call, as a log/slog handler does, keeps every line whole.
type ErrorLog struct {
	project  string
	environ  []string
	fallback io.Writer
	limit    int64
}

// NewErrorLog returns the error log of the project whose root folder is
// project, an absolute path. environ, as NAME=value, is the environment
// the secret check takes values from. A record that cannot be written to
// errors.log goes to fallback, checked the same way. Nothing is created
// until the first Write.
func NewErrorLog(project string, environ []string, fallback io.Writer) *ErrorLog {
	return &ErrorLog{project: project, environ: environ, fallback: fallback, limit: ErrorLogLimit}
}

// Write checks p for secrets and appends it, or the line that withholds
// it, to errors.log. When that would take the file past its limit, the
// file first replaces errors.log.old. When errors.log cannot be written,
// the record goes to the fallback and Write returns the error.
func (l *ErrorLog) Write(p []byte) (int, error) {
	// The check reads the .env files of a project, never of a folder that
	// a relative path would name.
	project := l.project
	if !filepath.IsAbs(project) {
		project = ""
	}
	record := p
	checker, err := scrub.New(project, l.environ)
	if err == nil {
		err = checker.Check(string(p))
	}
	if err != nil {
		record = withheld(err)
	}

	toFile := func() error {
		if project == "" {
			return fmt.Errorf("state: the project folder %q is not an absolute path", l.project)
		}
		root, err := openDir(project, true)
		if err != nil {
			return err
		}
		defer root.Close()
		const name = "errors.log"
		if info, err := root.Stat(name); err == nil && info.Size() > 0 && info.Size()+int64(len(record)) > l.limit {
			// Another process may have moved it a moment ago; then there is
			// nothing left to move.
			if err := root.Rename(name, name+".old"); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("state: %w", err)
			}
		}
		f, err := create(root, name, os.O_WRONLY|os.O_APPEND)
		if err != nil {
			return fmt.Errorf("state: %w", err)
		}
		_, err = f.Write(record)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return fmt.Errorf("state: %w", err)
		}
		return nil
	}
	if err := toFile(); err != nil {
		if l.fallback != nil {
			_, _ = l.fallback.Write(record)
		}
		return 0, err
	}
	return len(p), nil
}

// withheld is the line that stands in for a record the check refused or
// could not judge. It names the layer that caught the record, or why the
// check could not run, and holds none of the record.
func withheld(err error) []byte {
	now := time.Now().UTC().Format(time.RFC3339)
	if found, ok := errors.AsType[*scrub.SecretError](err); ok {
		return fmt.Appendf(nil, "time=%s level=ERROR msg=%q layer=%s\n", now,
			"a log record was withheld: it held what looks like a secret", found.Layer)
	}
	return fmt.Appendf(nil, "time=%s level=ERROR msg=%q err=%q\n", now,
		"a log record was withheld: the secret check could not run", err.Error())
}
