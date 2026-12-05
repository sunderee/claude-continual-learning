package scrub_test

import (
	"errors"
	"go/scanner"
	"go/token"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
)

// TestEntropyOnRandomStrings measures how often the high-entropy layer
// misses a random string with no known format. The bounds are the rates
// docs/technical-spec.md gives, with a margin; the strings come from a
// fixed seed, so the test gives the same answer every run.
func TestEntropyOnRandomStrings(t *testing.T) {
	tests := []struct {
		alphabet string
		length   int
		maxMiss  float64 // percent
	}{
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789", 20, 7},
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789", 32, 3},
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789", 40, 2},
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/", 44, 2},
		{"0123456789abcdef", 20, 1},
		{"0123456789abcdef", 32, 0},
		{"0123456789ABCDEF", 40, 0},
		{"abcdefghijklmnopqrstuvwxyz0123456789", 32, 12},
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", 32, 25},
	}
	c, err := scrub.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	// A fixed seed, so the rates are the same on every run.
	rng := rand.New(rand.NewPCG(7, 7)) //nolint:gosec // G404: test data, not a secret.
	const n = 2000
	for _, tt := range tests {
		missed := 0
		for range n {
			b := make([]byte, tt.length)
			for i := range b {
				b[i] = tt.alphabet[rng.IntN(len(tt.alphabet))]
			}
			if err := c.Check(string(b)); err == nil {
				missed++
			}
		}
		rate := 100 * float64(missed) / n
		t.Logf("%d characters from %q: %.1f%% missed", tt.length, tt.alphabet, rate)
		if rate > tt.maxMiss {
			t.Errorf("%d characters from %q: %.1f%% missed, more than %.0f%%", tt.length, tt.alphabet, rate, tt.maxMiss)
		}
	}
}

// TestEntropyOnGoIdentifiers measures how often ordinary code names are
// taken for secrets: every identifier of 20 characters or more, and every
// file path, in a set of standard library packages.
func TestEntropyOnGoIdentifiers(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	goroot := os.DirFS(filepath.Join(strings.TrimSpace(string(out)), "src"))
	seen := map[string]bool{}
	for _, pkg := range []string{"net/http", "go/types", "os", "encoding/json", "crypto/tls", "database/sql",
		"text/template", "cmd/go/internal/modload", "runtime/pprof", "archive/tar", "net/netip", "log/slog"} {
		err := fs.WalkDir(goroot, pkg, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			seen[path] = true
			data, err := fs.ReadFile(goroot, path)
			if err != nil {
				return err
			}
			var s scanner.Scanner
			s.Init(token.NewFileSet().AddFile(path, -1, len(data)), data, nil, 0)
			for {
				_, tok, lit := s.Scan()
				if tok == token.EOF {
					return nil
				}
				if tok == token.IDENT && len(lit) >= 20 {
					seen[lit] = true
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	c, err := scrub.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	var refused []string
	for name := range seen {
		if c.Check(name) != nil {
			refused = append(refused, name)
		}
	}
	rate := 100 * float64(len(refused)) / float64(len(seen))
	t.Logf("%d of %d names refused (%.2f%%): %q", len(refused), len(seen), rate, refused[:min(len(refused), 20)])
	if len(seen) < 2000 {
		t.Errorf("only %d names to try", len(seen))
	}
	if rate > 0.5 {
		t.Errorf("%.2f%% of names refused, more than 0.5%%", rate)
	}
}

// messages are the only texts a rejection can have.
func messages() map[string]bool {
	out := map[string]bool{}
	for _, m := range scrub.Messages() {
		out[m] = true
	}
	return out
}

// FuzzCheck: any input is checked without a panic, the answer does not
// change from one call to the next, and a rejection is one of the fixed
// messages, so nothing of the input can reach it.
func FuzzCheck(f *testing.F) {
	for _, s := range []string{"", "ghp_", "commit 3e47feb", "password=hunter2x", "%zz%4", "\xff\xfe", "-----BEGIN"} {
		f.Add(s, s)
	}
	c, err := scrub.New("", []string{"API_TOKEN=Zq8vLmN3pX2wRt5yKb7c"})
	if err != nil {
		f.Fatal(err)
	}
	known := messages()
	f.Fuzz(func(t *testing.T, a, b string) {
		first := c.Check(a, b)
		if again := c.Check(a, b); (first == nil) != (again == nil) || first != nil && first.Error() != again.Error() {
			t.Fatalf("two answers: %v, then %v", first, again)
		}
		if first == nil {
			return
		}
		if _, ok := errors.AsType[*scrub.SecretError](first); !ok {
			t.Fatalf("the error %v is not a *SecretError", first)
		}
		if !known[first.Error()] {
			t.Fatalf("the message %q is not one of the fixed ones", first.Error())
		}
	})
}
