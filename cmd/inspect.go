package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/SelfMadeRobot/dothing/internal/image"
)

func newInspectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <image.tar>",
		Short: "Show an image's metadata, variables, install steps and files",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			img, err := image.Open(args[0])
			if err != nil {
				return err
			}
			m := img.Manifest
			out := cmd.OutOrStdout()

			fmt.Fprintf(out, "Name:        %s\n", m.Name)
			fmt.Fprintf(out, "Version:     %s\n", m.Version)
			if m.Description != "" {
				fmt.Fprintf(out, "Description: %s\n", m.Description)
			}
			fmt.Fprintf(out, "Built:       %s\n", m.BuiltAt.Format("2006-01-02 15:04:05 MST"))
			fmt.Fprintf(out, "Format:      %d\n", m.FormatVersion)

			fmt.Fprintf(out, "\nVariables (%d):\n", len(m.Variables))
			for _, v := range m.Variables {
				line := fmt.Sprintf("  %-14s %s", v.Name, v.Prompt)
				switch {
				case len(v.Choices) > 0:
					line += fmt.Sprintf(" [choice: %s]", strings.Join(v.Choices, "|"))
				case v.Confirm:
					line += fmt.Sprintf(" [yes/no, default: %s]", v.Default)
				case v.HasDefault:
					line += fmt.Sprintf(" [default: %s]", v.Default)
				}
				for _, c := range v.Conditions {
					line += fmt.Sprintf(" [asked only if %s]", strings.Join(c, " "))
				}
				fmt.Fprintln(out, line)
			}

			fmt.Fprintf(out, "\nInstall steps (%d):\n", len(m.Steps))
			depth := 0
			for i, s := range m.Steps {
				if (s.Type == "endstage" || s.Type == "endif") && depth > 0 {
					depth--
				}
				fmt.Fprintf(out, "  %2d. %s%s\n", i+1, strings.Repeat("  ", depth), s.Describe())
				if s.Type == "stage" || s.Type == "if" {
					depth++
				}
			}

			fmt.Fprintf(out, "\nFiles (%d):\n", len(m.Files))
			var total int64
			for _, f := range m.Files {
				fmt.Fprintf(out, "  %-9s %10d  %s\n", fmt.Sprintf("%o", f.Mode), f.Size, f.Path)
				total += f.Size
			}
			fmt.Fprintf(out, "Total packed size: %s\n", humanSize(total))
			return nil
		},
	}
}
