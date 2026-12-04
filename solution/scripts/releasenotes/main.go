// Command releasenotes writes the notes of a GitHub release from the issues
// closed since the previous release. The release workflow runs it:
//
//	gh issue list --state closed --limit 1000 --json number,title,milestone,closedAt,stateReason |
//		go run ./scripts/releasenotes -version 0.2.0 -since 2026-12-10T09:00:00Z
//
// -since is when the previous release was published; without it, every
// closed issue counts. Issues closed as not planned or as duplicates are
// left out. The rest are grouped by milestone, in milestone order, then by
// number; issues with no milestone come last, under Other.
package main

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

// versionPattern is MAJOR.MINOR.PATCH, as in VERSION.
var versionPattern = regexp.MustCompile(`\A(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\z`)

// issue is one entry of what gh issue list prints with --json.
type issue struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	ClosedAt    time.Time  `json:"closedAt"`
	StateReason string     `json:"stateReason"`
	Milestone   *milestone `json:"milestone"`
}

type milestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// run writes the notes to stdout and returns 0, or writes why it cannot to
// stderr and returns 1. It writes nothing to stdout unless it succeeds.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	notes, err := notes(args, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "releasenotes: %v\n", err)
		return 1
	}
	if _, err := stdout.Write(notes); err != nil {
		fmt.Fprintf(stderr, "releasenotes: %v\n", err)
		return 1
	}
	return 0
}

func notes(args []string, stdin io.Reader) ([]byte, error) {
	flags := flag.NewFlagSet("releasenotes", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	version := flags.String("version", "", "the version released, such as 0.1.0")
	sinceText := flags.String("since", "", "when the previous release was published, in RFC 3339; empty for the first release")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
	if flags.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if !versionPattern.MatchString(*version) {
		return nil, fmt.Errorf("-version must be MAJOR.MINOR.PATCH, such as 0.1.0, not %q", *version)
	}
	var since time.Time
	if *sinceText != "" {
		var err error
		if since, err = time.Parse(time.RFC3339, *sinceText); err != nil {
			return nil, fmt.Errorf("-since: %w", err)
		}
	}

	input, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	var issues []issue
	if err := json.Unmarshal(input, &issues); err != nil {
		return nil, fmt.Errorf("reading the issues: %w", err)
	}

	var done []issue
	for _, is := range issues {
		if err := check(is); err != nil {
			return nil, err
		}
		if is.ClosedAt.After(since) && is.StateReason != "NOT_PLANNED" && is.StateReason != "DUPLICATE" {
			done = append(done, is)
		}
	}
	// By milestone, with no milestone last, then by number.
	slices.SortFunc(done, func(a, b issue) int {
		if c := cmp.Compare(order(a), order(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.Number, b.Number)
	})

	var b bytes.Buffer
	fmt.Fprintf(&b, "Claude Continual Learning %s.\n\n", *version)
	b.WriteString("To check a file you downloaded, run `grep <its name> checksums.txt | sha256sum -c -` in the folder that holds both. Older macOS has `shasum -a 256 -c -` instead of `sha256sum -c -`.\n")
	switch {
	case len(done) == 0 && since.IsZero():
		b.WriteString("\nNo issues were closed.\n")
	case len(done) == 0:
		b.WriteString("\nNo issues were closed since the previous release.\n")
	}
	heading := ""
	for _, is := range done {
		if h := group(is); h != heading {
			heading = h
			fmt.Fprintf(&b, "\n## %s\n\n", heading)
		}
		fmt.Fprintf(&b, "- %s (#%d)\n", is.Title, is.Number)
	}
	return b.Bytes(), nil
}

// check refuses an issue the notes could not show correctly.
func check(is issue) error {
	switch {
	case is.Number <= 0:
		return errors.New("an issue has no number")
	case is.ClosedAt.IsZero():
		return fmt.Errorf("issue #%d has no time it was closed", is.Number)
	case !oneLine(is.Title):
		return fmt.Errorf("issue #%d has a title that is not one line of text", is.Number)
	case is.Milestone != nil && (is.Milestone.Number <= 0 || !oneLine(is.Milestone.Title)):
		return fmt.Errorf("issue #%d has a milestone with no number or a title that is not one line of text", is.Number)
	}
	return nil
}

func oneLine(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n")
}

// order sorts milestones by number, and issues with none after them all.
func order(is issue) int {
	if is.Milestone == nil {
		return math.MaxInt
	}
	return is.Milestone.Number
}

func group(is issue) string {
	if is.Milestone == nil {
		return "Other"
	}
	return is.Milestone.Title
}
