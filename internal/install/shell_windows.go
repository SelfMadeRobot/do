//go:build windows

package install

import (
	"os/exec"
	"syscall"
)

// shellCommand builds the process that runs a RUN step's command line.
//
// The command line is handed to Windows verbatim through SysProcAttr.CmdLine.
// Left to itself, os/exec escapes each argument with the C runtime convention,
// which turns an embedded " into \" — but cmd.exe has no backslash escape, so
// it reads the backslash literally and lets the quote end the string. A RUN
// like:
//
//	RUN@windows tool -Path "C:\Program Files\App\x.cfg"
//
// then reaches the tool split across three arguments ("C:\Program, Files\App,
// x.cfg"), which is how quoted paths containing spaces used to break.
func shellCommand(command string) *exec.Cmd {
	cmd := exec.Command("cmd")
	// CmdLine replaces the whole command line, including the program name that
	// os/exec would otherwise put first; the executable itself is located from
	// Path, which exec.Command has already resolved.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: "cmd /c " + command}
	return cmd
}
