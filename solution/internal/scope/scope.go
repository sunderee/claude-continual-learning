package scope

// MatchPath reports whether glob matches path.
func MatchPath(glob, path string) bool { return false }

// MatchCommand reports whether pattern matches a command of line.
func MatchCommand(pattern, line string) bool { return false }
