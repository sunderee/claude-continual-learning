package scrub_test

import (
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub/scrubtest"
)

// FuzzPlantedSecret: a secret from the corpus that the check refuses on
// its own is refused whatever text surrounds it. The secret is set off by
// line breaks, which keeps a word before it from reading as context, such
// as "commit" before a hex string.
//
// The high-entropy layer catches random strings at the rates
// TestEntropyOnRandomStrings measures, not every one, so a filling the
// check lets through on its own is skipped: surrounding text is what this
// target attacks.
func FuzzPlantedSecret(f *testing.F) {
	var rejects []scrubtest.Entry
	for _, e := range corpus(f) {
		if e.Expect == scrubtest.Reject {
			rejects = append(rejects, e)
		}
	}
	filler, err := scrubtest.NewFiller(1)
	if err != nil {
		f.Fatal(err)
	}
	c, err := scrub.New(project(f, filler), filler.Environ())
	if err != nil {
		f.Fatal(err)
	}
	for i := range rejects {
		f.Add("Ana said:", "and that was it.", uint16(i), uint64(i))
	}
	f.Add("commit", "", uint16(0), uint64(0))
	f.Add("\xff", "\x00", uint16(3), uint64(9))
	f.Fuzz(func(t *testing.T, before, after string, which uint16, seed uint64) {
		e := rejects[int(which)%len(rejects)]
		fields, _, err := filler.Fill(e, seed)
		if err != nil {
			t.Fatal(err)
		}
		if c.Check(fields...) == nil {
			return
		}
		fields[0] = before + "\n" + fields[0]
		fields[len(fields)-1] += "\n" + after
		if c.Check(fields...) == nil {
			t.Fatalf("%v planted in %q was let through", e, fields)
		}
	})
}
