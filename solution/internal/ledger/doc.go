// Package ledger reads and writes LEARNINGS.md, the file that holds a
// project's learnings: its format, parser, renderer and store.
//
// The file is Markdown with a strict, line-based layout, described in
// docs/technical-spec.md under "The ledger file". Parse reads it,
// reporting each line it cannot read with its number, and Render writes
// it in one canonical form, so a canonical file round-trips to the same
// bytes. Render refuses any value that would read back as something
// else, so no field of a learning can forge a heading, a field or
// another learning.
//
// A Store is the only code that reads or writes the file in a project. It
// makes each change under the state folder's lock, from the file as it is
// then, refuses to change a file with lines the parser cannot read, and
// replaces the file by rename, so processes changing it at once lose
// nothing and a reader never sees part of a file.
//
// The store, not its caller, says who recorded a new learning and when:
// git's user.name, or Unknown, and the day by the program's clock.
// CleanName makes every name safe to hold, and refuses an email address.
package ledger
