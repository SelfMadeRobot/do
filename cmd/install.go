package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/SelfMadeRobot/dothing/internal/image"
	"github.com/SelfMadeRobot/dothing/internal/install"
)

func newInstallCmd() *cobra.Command {
	var (
		target string
		sets   []string
		yes    bool
		dryRun bool
	)
	cmd := &cobra.Command{
		Use:   "install <image.tar>",
		Short: "Install an image on this machine",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			img, err := image.Open(args[0])
			if err != nil {
				return err
			}
			setMap := map[string]string{}
			for _, s := range sets {
				k, v, ok := strings.Cut(s, "=")
				if !ok || k == "" {
					return fmt.Errorf("invalid --set %q: expected VAR=value", s)
				}
				setMap[k] = v
			}
			opts := install.Options{
				Target:      target,
				Sets:        setMap,
				Yes:         yes,
				DryRun:      dryRun,
				Interactive: term.IsTerminal(int(os.Stdin.Fd())),
			}
			return install.Run(img, opts, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&target, "target", "", "install directory (pre-answers the TARGET question)")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "pre-answer a question: --set VAR=value (repeatable)")
	cmd.Flags().BoolVar(&yes, "yes", false, "accept defaults for unanswered questions and skip confirmation")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would happen without touching anything")
	return cmd
}
