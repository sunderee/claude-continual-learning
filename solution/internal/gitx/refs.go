package gitx

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrNoRef is the error for a ref the repository does not have.
var ErrNoRef = errors.New("gitx: the repository has no such ref")

// commitID is what git prints for a commit: 40 hex digits, or 64 in a
// repository that uses SHA-256.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// fullRef refuses a ref that does not start with refs/, so that git can
// never read it as an option, and one git could read as more than a ref.
func fullRef(ref string) error {
	if !strings.HasPrefix(ref, "refs/") {
		return fmt.Errorf("gitx: %q is not a full ref name", ref)
	}
	return nil
}

// plainRef reports whether ref holds none of the text that would make git
// read more than a ref: a range, a revision or a pattern. None of it is in
// a name git allows.
func plainRef(ref string) bool {
	return !strings.ContainsAny(ref, "^~:?*[\\ ") && !strings.Contains(ref, "..") && !strings.Contains(ref, "@{")
}

// Commit returns the id of the commit ref names, such as refs/heads/main,
// as git reads it in dir. A ref the repository does not have, or text git
// would read as a range or a revision instead, gives ErrNoRef.
func Commit(ctx context.Context, dir string, environ []string, ref string) (string, error) {
	if err := fullRef(ref); err != nil {
		return "", err
	}
	if !plainRef(ref) {
		return "", ErrNoRef
	}
	out, err := run(ctx, dir, environ, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if errors.Is(err, ErrUnset) {
		return "", ErrNoRef
	}
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(out)
	if !commitID.MatchString(id) {
		return "", fmt.Errorf("gitx: git rev-parse gave %q, which is no commit id", id)
	}
	return id, nil
}

// SymbolicRef returns the ref the symbolic ref name points at, such as
// refs/remotes/origin/main for refs/remotes/origin/HEAD, or ErrNoRef when
// name is no symbolic ref.
func SymbolicRef(ctx context.Context, dir string, environ []string, name string) (string, error) {
	if err := fullRef(name); err != nil {
		return "", err
	}
	out, err := run(ctx, dir, environ, "symbolic-ref", "--quiet", name)
	if errors.Is(err, ErrUnset) {
		return "", ErrNoRef
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// IsAncestor reports whether the commit a is an ancestor of the commit b,
// or is b. Both are commit ids, as Commit returns them.
func IsAncestor(ctx context.Context, dir string, environ []string, a, b string) (bool, error) {
	if !commitID.MatchString(a) || !commitID.MatchString(b) {
		return false, fmt.Errorf("gitx: %q and %q must be commit ids", a, b)
	}
	_, err := run(ctx, dir, environ, "merge-base", "--is-ancestor", a, b)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrUnset): // exit status 1: not an ancestor
		return false, nil
	}
	return false, err
}

// HasTag reports whether the repository has a tag that glob matches, as
// git tag --list matches it, where * crosses a slash.
func HasTag(ctx context.Context, dir string, environ []string, glob string) (bool, error) {
	out, err := run(ctx, dir, environ, "tag", "--list", "--", glob)
	if errors.Is(err, errTooLong) {
		return true, nil // more tags match than an answer holds
	}
	return strings.TrimSpace(out) != "", err
}

// Refs returns, by name, the object each ref of names points at, as git
// reads them in dir, in one call: those of names the repository has, and
// the refs inside a folder that names is, as refs/heads/feat/x is inside
// refs/heads/feat. With merged, a commit id, it returns only those whose
// commit is merged, that is, in merged's history. A name that does not
// start with refs/, or that git would read as more than a ref, is left
// out.
func Refs(ctx context.Context, dir string, environ []string, merged string, names []string) (map[string]string, error) {
	args := []string{"for-each-ref", "--format=%(objectname) %(refname)"}
	if merged != "" {
		if !commitID.MatchString(merged) {
			return nil, fmt.Errorf("gitx: %q is no commit id", merged)
		}
		args = append(args, "--merged="+merged)
	}
	n := len(args)
	for _, name := range names {
		if fullRef(name) == nil && plainRef(name) {
			args = append(args, name)
		}
	}
	refs := map[string]string{}
	if len(args) == n {
		return refs, nil
	}
	out, err := run(ctx, dir, environ, args...)
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(out) {
		id, name, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !ok || !commitID.MatchString(id) {
			return nil, fmt.Errorf("gitx: git for-each-ref printed %q", line)
		}
		refs[name] = id
	}
	return refs, nil
}

// Ignored returns those of paths, relative to dir, that git ignores there,
// as the .gitignore files say, in one call. A path that starts with - is
// left out, and one git prints in quotes, for the characters in it, is not
// in the answer. Outside a repository it returns an error.
func Ignored(ctx context.Context, dir string, environ []string, paths []string) (map[string]bool, error) {
	args := []string{"-c", "core.quotePath=false", "check-ignore", "--"}
	n := len(args)
	for _, p := range paths {
		if p != "" && !strings.HasPrefix(p, "-") {
			args = append(args, p)
		}
	}
	ignored := map[string]bool{}
	if len(args) == n {
		return ignored, nil
	}
	out, err := run(ctx, dir, environ, args...)
	if errors.Is(err, ErrUnset) { // exit status 1: none is ignored
		return ignored, nil
	}
	if err != nil {
		return nil, err
	}
	for p := range strings.Lines(out) {
		ignored[strings.TrimSuffix(p, "\n")] = true
	}
	return ignored, nil
}

// TopLevel returns the root folder of the git repository that holds the
// folder dir, as git prints it.
func TopLevel(ctx context.Context, dir string, environ []string) (string, error) {
	out, err := run(ctx, dir, environ, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(out, "\n"), nil
}
