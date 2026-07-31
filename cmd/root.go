// Package cmd wires the dothing CLI: build, install, inspect, version.
package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// Version is stamped at release time via -ldflags "-X ...cmd.Version=v1.2.3".
var Version = "dev"

// NewRootCmd builds the dothing command tree.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "dothing",
		Short: "Package project deliverables into a portable image and install it anywhere",
		Long: `dothing packs a project's deliverables into a single portable image file
(a tar archive described by a Dofile), and installs such images on a
client machine with a few interactive questions — no Docker, no daemon.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newBuildCmd(), newInstallCmd(), newInspectCmd(), newVersionCmd())
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	if err := NewRootCmd().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "dothing: error: %v\n", err)
		return 1
	}
	return 0
}
