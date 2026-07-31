//go:build !windows

package install

import (
	"bytes"
	"testing"
)

func TestShellCommandUsesSh(t *testing.T) {
	cmd := shellCommand(`echo "a b"`)
	want := []string{"sh", "-c", `echo "a b"`}
	if len(cmd.Args) != len(want) {
		t.Fatalf("args = %q, want %q", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("args = %q, want %q", cmd.Args, want)
		}
	}
}

// A quoted argument containing spaces must reach the program as one argument.
// The Windows equivalent of this used to split at every space; see
// shell_windows.go.
func TestRunKeepsQuotedArgumentsTogether(t *testing.T) {
	var out bytes.Buffer
	r := &runner{target: t.TempDir(), vars: map[string]string{}, out: &out}
	if err := r.run(`printf '[%s]' "one two" three`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := out.String(); got != "[one two][three]" {
		t.Errorf("output = %q, want %q", got, "[one two][three]")
	}
}

func TestRunExportsVariables(t *testing.T) {
	var out bytes.Buffer
	r := &runner{target: t.TempDir(), vars: map[string]string{"GREETING": "hello"}, out: &out}
	if err := r.run(`printf '%s' "$GREETING"`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := out.String(); got != "hello" {
		t.Errorf("output = %q, want %q", got, "hello")
	}
}

func TestRunFailsOnNonZeroExit(t *testing.T) {
	var out bytes.Buffer
	r := &runner{target: t.TempDir(), vars: map[string]string{}, out: &out}
	if err := r.run("exit 3"); err == nil {
		t.Fatal("expected an error for a non-zero exit")
	}
}
