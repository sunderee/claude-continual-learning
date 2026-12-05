package scrub_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub/scrubtest"
)

// seeds fill the corpus. Each entry must hold for every one of them, so a
// rule that catches a disguise only by luck shows up.
var seeds = []uint64{1, 2, 3, 4, 5, 6, 7, 8}

// project writes the corpus's .env files into a new folder and returns it.
func project(t testing.TB, f *scrubtest.Filler) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range f.Files() {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func corpus(t testing.TB) []scrubtest.Entry {
	t.Helper()
	entries, err := scrubtest.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// checkMessage fails when err's text holds any secret, or any eight bytes
// in a row of one.
func checkMessage(t *testing.T, err error, secrets []string) {
	t.Helper()
	msg := err.Error()
	for _, s := range secrets {
		for i := 0; i+8 <= len(s); i++ {
			if strings.Contains(msg, s[i:i+8]) {
				t.Errorf("the message %q holds part of the secret", msg)
				return
			}
		}
	}
}

func TestCorpus(t *testing.T) {
	entries := corpus(t)
	for _, seed := range seeds {
		filler, err := scrubtest.NewFiller(seed)
		if err != nil {
			t.Fatal(err)
		}
		c, err := scrub.New(project(t, filler), filler.Environ())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			fields, secrets, err := filler.Fill(e, seed)
			if err != nil {
				t.Fatal(err)
			}
			err = c.Check(fields...)
			switch e.Expect {
			case scrubtest.Reject:
				var found *scrub.Found
				if !errors.As(err, &found) {
					t.Errorf("seed %d, %v: got %v, want it rejected\n%q", seed, e, err, fields)
					continue
				}
				if !errors.Is(err, scrub.ErrSecret) {
					t.Errorf("seed %d, %v: the error is not ErrSecret", seed, e)
				}
				if got := found.Layer.String(); got != e.Layer {
					t.Errorf("seed %d, %v: caught by the %s layer, want %s", seed, e, got, e.Layer)
				}
				checkMessage(t, err, secrets)
			case scrubtest.Pass, scrubtest.Gap:
				if err != nil {
					t.Errorf("seed %d, %v: got %v, want it let through\n%q", seed, e, err, fields)
				}
			}
		}
	}
}

// TestCorpusCoversTheSpec: every format the technical specification names
// has a reject entry, and the corpus has entries of each kind.
func TestCorpusCoversTheSpec(t *testing.T) {
	var all strings.Builder
	kinds := map[scrubtest.Expect]int{}
	layers := map[string]int{}
	for _, e := range corpus(t) {
		kinds[e.Expect]++
		if e.Expect == scrubtest.Reject {
			layers[e.Layer]++
			all.WriteString(strings.ToLower(e.Description) + "\n")
		}
	}
	for _, kind := range []scrubtest.Expect{scrubtest.Reject, scrubtest.Pass, scrubtest.Gap} {
		if kinds[kind] == 0 {
			t.Errorf("no %s entries", kind)
		}
	}
	for _, layer := range []string{"format", "name", "env", "entropy"} {
		if layers[layer] == 0 {
			t.Errorf("no reject entry for the %s layer", layer)
		}
	}
	for _, format := range []string{"anthropic", "openai", "github", "npm", "aws", "slack", "stripe",
		"json web token", "private key", "inside a url", "bearer"} {
		if !strings.Contains(all.String(), format) {
			t.Errorf("no reject entry names %q", format)
		}
	}
}

func TestCheckWithNothingToCheck(t *testing.T) {
	c, err := scrub.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, texts := range [][]string{nil, {""}, {"", " ", "\n"}} {
		if err := c.Check(texts...); err != nil {
			t.Errorf("Check(%q) = %v", texts, err)
		}
	}
}

// TestGitHashContext: a 40- or 64-character hex string passes only when a
// word for a hash comes right before it on the same line.
func TestGitHashContext(t *testing.T) {
	const h40 = "3e47feb0c1d2e3f4a5b6c7d8e9f00112233445aa"
	h64 := h40 + "bb33cc44dd55ee66ff778899"
	tests := []struct {
		text string
		pass bool
	}{
		{"commit " + h40, true},
		{"Commit " + h40, true},
		{"COMMIT: " + h40, true},
		{"fixed in commit " + h40 + ".", true},
		{"https://github.com/o/r/commit/" + h40, true},
		{"https://github.com/o/r/commits/" + h40, true},
		{"https://github.com/o/r/blob/" + h40 + "/main.go", true},
		{"sha " + h40, true},
		{"sha1 " + h40, true},
		{"sha256:" + h64, true},
		{"the hash " + h40, true},
		{"revision " + h40, true},
		{"git checkout " + h40, true},
		{"checksum " + h64, true},
		{"digest " + h64, true},
		{h40, false},
		{h64, false},
		{"commit\n" + h40, false},
		{"commitment " + h40, false},
		{"the previous key was " + h40, false},
		{"revoked " + h40, false},
		{"commit, and then after a long while the key " + h40, false},
		{"commit " + h40[:39], false},
		{"commit " + h40 + "0", false},
		{"commit " + strings.Repeat("ab12", 8), false},
	}
	c, err := scrub.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		err := c.Check(tt.text)
		if tt.pass && err != nil {
			t.Errorf("Check(%q) = %v, want it let through", tt.text, err)
		}
		if !tt.pass && err == nil {
			t.Errorf("Check(%q) let it through", tt.text)
		}
	}
}

func TestFoundMessage(t *testing.T) {
	for _, layer := range []scrub.Layer{scrub.Format, scrub.Name, scrub.Env, scrub.Entropy} {
		f := &scrub.Found{Layer: layer, What: "a GitHub token"}
		msg := f.Error()
		if !strings.HasPrefix(msg, "scrub: ") {
			t.Errorf("%v: %q does not start with the package name", layer, msg)
		}
		if f.Advice() == "" {
			t.Errorf("%v: no advice on how to restate it", layer)
		}
	}
	if (&scrub.Found{Layer: scrub.Entropy}).Advice() == (&scrub.Found{Layer: scrub.Env}).Advice() {
		t.Error("the advice for a random-looking string does not say what to do with a hash")
	}
}

// TestDotEnv: how .env files are read.
func TestDotEnv(t *testing.T) {
	const secret = "Zq8vLmN3pX2wRt5yKb7c"
	tests := []struct {
		name    string
		file    string // the file's name
		content string
		text    string // text to check
		reject  bool
	}{
		{"plain", ".env", "K=" + secret + "\n", "x " + secret + " y", true},
		{"export", ".env", "export K=" + secret, secret, true},
		{"double quotes", ".env", `K="` + secret + `"`, secret, true},
		{"single quotes", ".env", "K='" + secret + "'", secret, true},
		{"spaces around", ".env", "K = " + secret + "  ", secret, true},
		{"inline comment", ".env", "K=" + secret + " # the key", secret, true},
		{"CRLF", ".env", "A=1\r\nK=" + secret + "\r\nB=2\r\n", secret, true},
		{"byte-order mark", ".env", "\ufeffK=" + secret, secret, true},
		{"a later file", ".env.staging", "K=" + secret, secret, true},
		{"multi-line value", ".env", "K=\"first line\n" + secret + "\nlast\"\n", secret, true},
		{"escaped newline", ".env", `K="` + secret + `\nmore"`, secret, true},
		{"commented out", ".env", "# K=" + secret, secret, true},
		{"not a .env file", "env", "K=" + secret, secret, false},
		{"a .envrc", ".envrc", "export K=" + secret, secret, false},
		{"another word", ".environment", "K=" + secret, secret, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tt.file), []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := scrub.New(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			err = c.Check(tt.text)
			if tt.reject && err == nil {
				t.Errorf("the value was let through")
			}
			if !tt.reject && err != nil {
				t.Errorf("got %v, want it let through", err)
			}
		})
	}
}

// TestDotEnvValues: which values count as secrets. A value that is short,
// a word, a number or a plain address must not make ordinary text
// unwritable.
func TestDotEnvValues(t *testing.T) {
	tests := []struct {
		line   string
		text   string
		reject bool
	}{
		{"DB_PASSWORD=Zq8vLmN3pX2w", "Zq8vLmN3pX2w", true},
		{"DB_PASSWORD=postgres", "postgres", false},
		{"ADMIN_PASSWORD=Postgres", "Postgres", false},
		{"DB_PASSWORD=hunter2x", "hunter2x", true},
		{"DB_PASSWORD=hunter2", "hunter2", false}, // under eight characters
		{"PASSPHRASE=correcthorsebatterystaple", "correcthorsebatterystaple", true},
		{"PASSPHRASE=correct-horse-battery-staple", "correct-horse-battery-staple", true},
		{"MOTTO=correcthorsebatterystaple", "correcthorsebatterystaple", false},
		{"NODE_ENV=development", "development", false},
		{"PORT=3000", "3000", false},
		{"TIMEOUT=30000000", "30000000", false},
		{"RELEASE=1.27.4-rc.1", "1.27.4-rc.1", false},
		{"HOST_IP=192.168.100.200", "192.168.100.200", false},
		{"STARTED=2026-12-05", "2026-12-05", false},
		{"DEBUG=true", "true", false},
		{"API_URL=http://localhost:3000", "http://localhost:3000", false},
		{"TOKEN_URL=https://auth.example.com/oauth/token", "https://auth.example.com/oauth/token", false},
		{"PASSWORD_FILE=/run/secrets/db_password", "/run/secrets/db_password", false},
		{"API_KEY=your-api-key-here", "your-api-key-here", false},
		{"API_KEY=${OTHER_KEY}", "${OTHER_KEY}", false},
		{"API_KEY=changeme123", "changeme123", false},
		{"API_KEY=xxxxxxxxxxxxxxxx", "xxxxxxxxxxxxxxxx", false},
		{"API_KEY=<your key>", "<your key>", false},
		{"SORT_KEY=created_at", "created_at", false},
		{"WEBHOOK=https://example.com/hooks/Zq8vLmN3pX2wRt5yKb7c", "Zq8vLmN3pX2wRt5yKb7c", true},
		{"CALLBACK_SIGNATURE=Zq8vLmN3pX2wRt5yKb7c", "Zq8vLmN3pX2wRt5yKb7c", true},
		{"APP_NAME=Acme Portal", "Acme Portal", false},
		// The @ is joined on at run time, so ./check does not take the line for credentials.
		{"DATABASE_URL=postgres://app:Pw4Db2024x" + "@db:5432/app", "Pw4Db2024x", true},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(tt.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := scrub.New(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			err = c.Check("The value is " + tt.text + " here.")
			var found *scrub.Found
			switch {
			case tt.reject && (!errors.As(err, &found) || found.Layer != scrub.Env):
				t.Errorf("got %v, want the env layer to reject it", err)
			case !tt.reject && err != nil:
				t.Errorf("got %v, want it let through", err)
			}
		})
	}
}

// TestEnvironment: only variables with secret-looking names count.
func TestEnvironment(t *testing.T) {
	const value = "Zq8vLmN3pX2wRt5y"
	tests := []struct {
		variable string
		reject   bool
	}{
		{"GITHUB_TOKEN=" + value, true},
		{"ANTHROPIC_API_KEY=" + value, true},
		{"DB_PASSWORD=" + value, true},
		{"client_secret=" + value, true},
		{"MY_SERVICE_PASS=" + value, true},
		{"PWD=/" + value, false},
		{"OLDPWD=/" + value, false},
		{"EDITOR=" + value, false},
		{"TOKEN_URL=" + value, false},
		{"SSH_AUTH_SOCK=" + value, false},
		{"MALFORMED" + value, false},
	}
	for _, tt := range tests {
		t.Run(tt.variable, func(t *testing.T) {
			c, err := scrub.New("", []string{tt.variable})
			if err != nil {
				t.Fatal(err)
			}
			err = c.Check("use " + value + " here")
			var found *scrub.Found
			switch {
			case tt.reject && (!errors.As(err, &found) || found.Layer != scrub.Env):
				t.Errorf("got %v, want the env layer to reject it", err)
			case !tt.reject && err != nil:
				t.Errorf("got %v, want it let through", err)
			}
		})
	}
}

// TestDotEnvThatCannotBeRead: the check refuses to run rather than let
// through a value it could not learn. A folder named .env, such as a
// Python virtual environment, is not a .env file.
func TestDotEnvThatCannotBeRead(t *testing.T) {
	t.Run("a folder", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".env", "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := scrub.New(dir, nil); err != nil {
			t.Errorf("New with a .env folder: %v", err)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root reads any file")
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("K=v\n"), 0o000); err != nil {
			t.Fatal(err)
		}
		if _, err := scrub.New(dir, nil); err == nil {
			t.Error("New read a .env it has no permission to read")
		}
	})
	t.Run("too large", func(t *testing.T) {
		dir := t.TempDir()
		big := strings.Repeat("K=v\n", (2<<20)/4)
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(big), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := scrub.New(dir, nil); err == nil {
			t.Error("New read a 2 MiB .env")
		}
	})
	t.Run("a named pipe", func(t *testing.T) {
		dir := t.TempDir()
		if err := syscall.Mkfifo(filepath.Join(dir, ".env.pipe"), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := scrub.New(dir, nil)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("New with a named pipe: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("New waited on a named pipe")
		}
	})
	t.Run("a link out of the project", func(t *testing.T) {
		dir, outside := t.TempDir(), t.TempDir()
		target := filepath.Join(outside, "shared.env")
		if err := os.WriteFile(target, []byte("K=Zq8vLmN3pX2wRt5y\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, ".env")); err != nil {
			t.Fatal(err)
		}
		c, err := scrub.New(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.Check("Zq8vLmN3pX2wRt5y") == nil {
			t.Error("the value of a linked .env was let through")
		}
	})
	t.Run("no project", func(t *testing.T) {
		if _, err := scrub.New(filepath.Join(t.TempDir(), "missing"), nil); err == nil {
			t.Error("New with a project that does not exist")
		}
	})
}

// TestCheckBudget: a megabyte of text, of several shapes, is checked well
// inside the one second a hook call has.
func TestCheckBudget(t *testing.T) {
	const mb = 1 << 20
	shapes := map[string]string{
		"prose":           strings.Repeat("Ana and I agreed to stick with date-fns, moment.js is too heavy. ", mb/65),
		"one long word":   strings.Repeat("a", mb),
		"random base64":   strings.Repeat("Zq8vLmN3pX2wRt5yKb7c+/Qe", mb/24),
		"token prefixes":  strings.Repeat("ghp_ sk-ant- AKIA xoxb- eyJ npm_ sk_live_ :// Bearer Basic ", mb/60),
		"assignments":     strings.Repeat("password=hunter token: abc key = x ", mb/36),
		"percent signs":   strings.Repeat("%41%42", mb/6),
		"hex after words": strings.Repeat("commit 3e47feb0c1d2e3f4a5b6c7d8e9f00112233445aa ", mb/48),
		"control bytes":   strings.Repeat("\x00\x01\xff\xfe", mb/4),
	}
	c, err := scrub.New("", []string{"API_TOKEN=Zq8vLmN3pX2wRt5yKb7c"})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range shapes {
		start := time.Now()
		_ = c.Check(text, text[:mb/2])
		if d := time.Since(start); d > budget {
			t.Errorf("%s: %v for 1.5 MB, over %v", name, d, budget)
		}
	}
}
