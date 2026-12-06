package protect

import (
	"slices"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
)

// TestOperands: options and the values of valued ones are left out, a
// lone - is an operand, and after -- every word is one.
func TestOperands(t *testing.T) {
	valued := set("-e", "-f")
	for _, tt := range []struct{ args, want []string }{
		{[]string{"-n", "a", "b"}, []string{"a", "b"}},
		{[]string{"-e", "x", "a"}, []string{"a"}},
		{[]string{"-n", "-", "a"}, []string{"-", "a"}},
		{[]string{"--", "-e", "x"}, []string{"-e", "x"}},
		{[]string{"a", "--"}, []string{"a"}},
		{[]string{"-e"}, nil},
	} {
		words := make([]shellcmd.Word, len(tt.args))
		for i, a := range tt.args {
			words[i] = shellcmd.Word{Text: a}
		}
		var got []string
		for _, w := range operands(words, valued) {
			got = append(got, w.Text)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("operands(%q) = %q, want %q", tt.args, got, tt.want)
		}
	}
}
