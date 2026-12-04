// Command releasenotes writes the notes of a release. It is not built yet.
package main

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(_ []string, _ io.Reader, _, _ io.Writer) int { return 1 }
