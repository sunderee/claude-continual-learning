package protect

import (
	"os"
	"path/filepath"
	"strings"
)

// A place is where a path leads, as far as the check cares.
type place int

const (
	elsewhere place = iota
	// above: the project, a folder above it, or its .claude folder.
	// Removing or moving one takes the ledger or the state folder with it.
	above
	inState  // the state folder or something in it
	isLedger // the ledger
)

// The names the check protects, below the project's root.
const (
	ledgerName = "LEARNINGS.md"
	claudeDir  = ".claude"
	stateName  = "continual-learning"
)

// maxPath is the longest path the check resolves links in. The system
// refuses to open a longer one, so a longer path can only be compared as
// written.
const maxPath = 4096

// maxHops is how many links the check follows in one path.
const maxHops = 40

// placeOf returns where path, an absolute path as a tool or a command
// gives it, leads: as written, and with its links resolved. Names compare
// without regard to letter case, as they do on the disks of macOS and
// Windows, and as they may on any disk.
func (c *Checker) placeOf(path string) place {
	if p, ok := c.places[path]; ok {
		return p
	}
	p := elsewhere
	for _, form := range c.forms(path) {
		for _, project := range c.projects {
			p = max(p, placeIn(project, form))
		}
	}
	if p < isLedger && c.sameAsLedger(path) {
		p = isLedger
	}
	c.places[path] = p
	return p
}

// placeIn returns where path leads in project; both are clean.
func placeIn(project, path string) place {
	rel, ok := within(project, path)
	if !ok {
		if _, up := within(path, project); up {
			return above
		}
		return elsewhere
	}
	switch {
	case len(rel) == 0:
		return above
	case len(rel) == 1 && strings.EqualFold(rel[0], ledgerName):
		return isLedger
	case strings.EqualFold(rel[0], claudeDir) && len(rel) == 1:
		return above
	case strings.EqualFold(rel[0], claudeDir) && strings.EqualFold(rel[1], stateName):
		return inState
	}
	return elsewhere
}

// within returns the elements of path below root, when path is root or
// below it. Both are clean and absolute; names compare without regard to
// case.
func within(root, path string) ([]string, bool) {
	r, p := elements(root), elements(path)
	if len(p) < len(r) {
		return nil, false
	}
	for i := range r {
		if !strings.EqualFold(r[i], p[i]) {
			return nil, false
		}
	}
	return p[len(r):], true
}

// elements splits a clean path into its names.
func elements(path string) []string {
	path = strings.Trim(filepath.ToSlash(path), "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// forms returns path cleaned, and with its links resolved.
func (c *Checker) forms(path string) []string {
	clean := filepath.Clean(path)
	if len(path) > maxPath {
		return []string{clean}
	}
	if resolved := resolve(path, maxHops); resolved != clean {
		return []string{clean, resolved}
	}
	return []string{clean}
}

// resolve returns path with its links resolved as far as they lead: those
// of the longest part of it that exists, and a link that leads to nothing
// followed by its text, since a write through it creates its target.
func resolve(path string, hops int) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	if hops <= 0 {
		return filepath.Clean(path)
	}
	if target, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		return resolve(target, hops-1)
	}
	dir := filepath.Dir(path)
	if dir == path || dir == "." {
		return filepath.Clean(path)
	}
	return filepath.Join(resolve(dir, hops-1), filepath.Base(path))
}

// sameAsLedger reports whether path is the ledger by another name: a hard
// link, or a path the checks by name missed.
func (c *Checker) sameAsLedger(path string) bool {
	if c.ledger == nil || len(path) > maxPath {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && os.SameFile(info, c.ledger)
}

// isInstruction reports whether path, as written or with its links
// resolved, names an instruction file: CLAUDE.md or CLAUDE.local.md in any
// folder, or a file under a .claude/rules folder.
func (c *Checker) isInstruction(path string) bool {
	if is, ok := c.instructions[path]; ok {
		return is
	}
	is := isInstructionPath(c.forms(path))
	c.instructions[path] = is
	return is
}

func isInstructionPath(forms []string) bool {
	for _, form := range forms {
		e := elements(form)
		if len(e) == 0 {
			continue
		}
		if last := e[len(e)-1]; strings.EqualFold(last, "CLAUDE.md") || strings.EqualFold(last, "CLAUDE.local.md") {
			return true
		}
		for i := 0; i+2 < len(e); i++ {
			if strings.EqualFold(e[i], claudeDir) && strings.EqualFold(e[i+1], "rules") {
				return true
			}
		}
	}
	return false
}

// display returns how a reason names path: below the project when it is
// in it, as given otherwise.
func (c *Checker) display(path string) string {
	clean := filepath.Clean(path)
	for _, project := range c.projects {
		if rel, ok := within(project, clean); ok && len(rel) > 0 {
			return strings.Join(rel, "/")
		}
	}
	return clean
}

// globTargets returns the paths a pattern is matched against: the ledger,
// the state folder and its files, the folders that hold them, and the
// instruction files at the root.
func (c *Checker) globTargets() []string {
	if c.targets != nil {
		return c.targets
	}
	c.targets = []string{}
	for _, project := range c.projects {
		state := filepath.Join(project, claudeDir, stateName)
		c.targets = append(c.targets,
			filepath.Join(project, ledgerName), state, filepath.Join(project, claudeDir),
			filepath.Join(project, "CLAUDE.md"), filepath.Join(project, "CLAUDE.local.md"))
		if entries, err := os.ReadDir(state); err == nil {
			for _, e := range entries {
				c.targets = append(c.targets, filepath.Join(state, e.Name()))
			}
		}
		for dir := project; ; {
			c.targets = append(c.targets, dir)
			up := filepath.Dir(dir)
			if up == dir {
				break
			}
			dir = up
		}
	}
	return c.targets
}
