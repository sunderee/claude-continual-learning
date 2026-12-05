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
package ledger
