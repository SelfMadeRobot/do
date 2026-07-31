//go:build !windows

package install

import "os/exec"

// shellCommand builds the process that runs a RUN step's command line.
// execve takes an argument vector, so the command reaches sh untouched.
func shellCommand(command string) *exec.Cmd {
	return exec.Command("sh", "-c", command)
}
