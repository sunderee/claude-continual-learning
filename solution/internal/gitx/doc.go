// Package gitx runs the git commands the program needs.
//
// It runs the git found on the path, without a shell, and never one found
// through a relative entry of the path, such as ".". What git prints comes
// back as git holds it: making it safe to show or to write is the
// caller's job.
package gitx
