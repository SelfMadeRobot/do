//go:build windows

package install

import "testing"

// The command line must reach cmd.exe verbatim. If os/exec builds it from
// Args instead, embedded quotes are escaped as \" — which cmd.exe does not
// understand — and quoted paths containing spaces are split apart.
func TestShellCommandPassesCommandLineVerbatim(t *testing.T) {
	command := `tool -Path "C:\Program Files\App 4\x.cfg" -Flag`
	cmd := shellCommand(command)
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr is nil: the command line would be escaped by os/exec")
	}
	want := "cmd /c " + command
	if cmd.SysProcAttr.CmdLine != want {
		t.Errorf("CmdLine = %q, want %q", cmd.SysProcAttr.CmdLine, want)
	}
}
