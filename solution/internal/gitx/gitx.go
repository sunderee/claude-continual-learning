package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

var (
	// ErrNoGit is the error when there is no git to run: none on the path,
	// or only one found through a relative entry of it, such as ".", which
	// is never run.
	ErrNoGit = errors.New("gitx: git was not found")
	// ErrUnset is the error for a setting that has no value.
	ErrUnset = errors.New("gitx: the setting has no value")
)

// errTooLong is the error for an answer longer than maxOutput.
var errTooLong = errors.New("the answer is too long")

// maxOutput is the most bytes git may print in answer to one command.
const maxOutput = 64 << 10

// waitDelay is how long a git that was stopped, because its context ended,
// may keep its output open through a process it started, before the
// program stops waiting for it.
const waitDelay = 100 * time.Millisecond

// UserName returns git's user.name as git reads it in dir: the
// repository's own, if dir is in a repository that has one, or else the
// person's or the system's. environ, as NAME=value, is git's environment;
// nil gives git the program's own.
//
// The name comes back as git holds it, newlines, Markdown and invalid
// UTF-8 included: making it safe is the caller's job. A name that is not
// set gives ErrUnset.
func UserName(ctx context.Context, dir string, environ []string) (string, error) {
	out, err := run(ctx, dir, environ, "config", "--null", "--get", "user.name")
	if err != nil {
		return "", err
	}
	// With --null, git ends the value with a NUL, which no value holds.
	name, ok := strings.CutSuffix(out, "\x00")
	if !ok || strings.Contains(name, "\x00") {
		return "", errors.New("gitx: git config gave an answer that is not one value")
	}
	return name, nil
}

// run runs git with args in dir and environ, and returns what it printed.
// Exit status 1, which git config gives for a setting with no value, is
// ErrUnset.
func run(ctx context.Context, dir string, environ []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204: git runs without a shell, with arguments the program chooses.
	if errors.Is(cmd.Err, exec.ErrNotFound) || errors.Is(cmd.Err, exec.ErrDot) {
		return "", ErrNoGit
	}
	cmd.Dir = dir
	cmd.Env = environ
	out := &capped{max: maxOutput}
	cmd.Stdout = out
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return "", ErrUnset
	}
	if err != nil {
		return "", fmt.Errorf("gitx: git %s: %w", args[0], err)
	}
	if out.over {
		return "", fmt.Errorf("gitx: git %s printed more than %d bytes: %w", args[0], maxOutput, errTooLong)
	}
	return out.buf.String(), nil
}

// capped keeps the first max bytes written to it, and notes whether more
// came. It takes everything, so git is never held up by a full pipe.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	keep := p
	if room := c.max - c.buf.Len(); len(keep) > room {
		c.over = true
		keep = keep[:max(room, 0)]
	}
	c.buf.Write(keep)
	return len(p), nil
}
