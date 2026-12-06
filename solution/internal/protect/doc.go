// Package protect decides which tool calls the PreToolUse hook refuses:
// a change Claude would make to the ledger or the state folder other than
// through the plugin's tools, and a change to an instruction file that
// would put a secret in it.
//
// Paths are compared as written and with their links resolved, and names
// without regard to letter case. Shell commands are read with shellcmd:
// the check knows which commands only read the files they name, and which
// write, remove or move them, and takes any other command that names a
// protected file to change it. A command that builds a name when it runs,
// or a program that opens a file on its own, is not caught.
package protect
