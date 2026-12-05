package scrub

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// maxDotEnv is the size of the largest .env file the check reads. A file
// that is larger is an error rather than half read.
const maxDotEnv = 1 << 20

// variable is one NAME=value from a .env file.
type variable struct{ name, value string }

// readDotEnvs reads the .env and .env.* files at the root of project. It
// follows a symbolic link, also out of the project, since it only reads,
// and a shared .env is often a link. It skips what is not a regular file,
// such as a folder named .env that holds a Python virtual environment.
func readDotEnvs(project string) ([]variable, error) {
	entries, err := os.ReadDir(project)
	if err != nil {
		return nil, fmt.Errorf("scrub: %w", err)
	}
	var vars []variable
	for _, e := range entries {
		if name := e.Name(); name != ".env" && !strings.HasPrefix(name, ".env.") {
			continue
		}
		data, ok, err := readRegular(filepath.Join(project, e.Name()))
		if err != nil {
			return nil, err
		}
		if ok {
			vars = append(vars, parseDotEnv(string(data))...)
		}
	}
	return vars, nil
}

// readRegular reads the file at path if it is, or links to, a regular
// file; ok is false for anything else. It opens without waiting, so a
// named pipe cannot hold up the check.
func readRegular(path string) (data []byte, ok bool, err error) {
	// The path is a .env file at the project root, named by the folder's
	// own listing.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // G304: see the comment above.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil // a link to nothing, or a file removed since the listing
	}
	if err != nil {
		return nil, false, fmt.Errorf("scrub: the secret check cannot read %s: %w", filepath.Base(path), err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("scrub: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, nil
	}
	data, err = io.ReadAll(io.LimitReader(f, maxDotEnv+1))
	if err != nil {
		return nil, false, fmt.Errorf("scrub: the secret check cannot read %s: %w", filepath.Base(path), err)
	}
	if len(data) > maxDotEnv {
		return nil, false, fmt.Errorf("scrub: %s is larger than %d bytes, too large for the secret check to read", filepath.Base(path), maxDotEnv)
	}
	return data, true, nil
}

// parseDotEnv reads NAME=value lines, the way the common .env loaders do:
// "export " before the name, values in single or double quotes, a double
// quoted value over several lines or with \n in it, and comments after #.
// A line that is commented out is read too: the value is still in the
// file.
func parseDotEnv(s string) []variable {
	s = strings.TrimPrefix(s, "\ufeff")
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var vars []variable
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), "#"))
		line = strings.TrimPrefix(line, "export ")
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || !envName(name) {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '"' || value[0] == '\'') {
			quote := value[0]
			rest := value[1:]
			end := closing(rest, quote)
			for end < 0 && i+1 < len(lines) {
				i++
				rest += "\n" + lines[i]
				end = closing(rest, quote)
			}
			if end >= 0 {
				rest = rest[:end]
			}
			if quote == '"' {
				rest = strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\"`, `"`, `\\`, `\`).Replace(rest)
			}
			value = rest
		} else if j := strings.Index(value, " #"); j >= 0 {
			value = strings.TrimSpace(value[:j])
		}
		vars = append(vars, variable{name, value})
	}
	return vars
}

// closing returns the index of the quote that ends s, skipping quotes
// escaped with a backslash inside double quotes, or -1.
func closing(s string, quote byte) int {
	for i := 0; i < len(s); i++ {
		switch {
		case quote == '"' && s[i] == '\\':
			i++
		case s[i] == quote:
			return i
		}
	}
	return -1
}

// envName reports whether s can name an environment variable.
func envName(s string) bool {
	if s == "" || s[0] >= '0' && s[0] <= '9' {
		return false
	}
	for _, r := range s {
		if r != '_' && r != '.' && r != '-' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}
