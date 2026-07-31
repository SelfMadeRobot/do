package cmd

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/SelfMadeRobot/dothing/internal/dofile"
	"github.com/SelfMadeRobot/dothing/internal/image"
)

func newBuildCmd() *cobra.Command {
	var (
		dofilePath string
		tag        string
		output     string
		gzipped    bool
	)
	cmd := &cobra.Command{
		Use:   "build [context-dir]",
		Short: "Build an image from a Dofile and a build context",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctxDir := "."
			if len(args) == 1 {
				ctxDir = args[0]
			}
			if dofilePath == "" {
				dofilePath = filepath.Join(ctxDir, "Dofile")
			}

			df, err := dofile.ParseFile(dofilePath)
			if err != nil {
				return err
			}
			if err := applyTag(df, tag); err != nil {
				return err
			}
			if df.Name == "" {
				return fmt.Errorf("the Dofile has no NAME directive; add one or pass -t name:version")
			}
			if df.Version == "" {
				return fmt.Errorf("the Dofile has no VERSION directive; add one or pass -t name:version")
			}
			ensureTarget(df)

			if output == "" {
				output = fmt.Sprintf("%s-%s.tar", df.Name, df.Version)
				if gzipped {
					output += ".gz"
				}
			}

			res, err := image.Build(ctxDir, df, output, gzipped)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Built %s (%s %s: %d file(s), %s packed)\n",
				res.Output, df.Name, df.Version, res.FileCount, humanSize(res.TotalSize))
			return nil
		},
	}
	cmd.Flags().StringVarP(&dofilePath, "file", "f", "", "path to the Dofile (default <context>/Dofile)")
	cmd.Flags().StringVarP(&tag, "tag", "t", "", "image name and version as name:version (overrides NAME/VERSION)")
	cmd.Flags().StringVarP(&output, "output", "o", "", "output path (default <name>-<version>.tar)")
	cmd.Flags().BoolVarP(&gzipped, "gzip", "z", false, "gzip-compress the image (.tar.gz)")
	return cmd
}

// applyTag applies -t name[:version] over the Dofile's NAME/VERSION.
func applyTag(df *dofile.Dofile, tag string) error {
	if tag == "" {
		return nil
	}
	name, version, hasVersion := strings.Cut(tag, ":")
	if name == "" || (hasVersion && version == "") {
		return fmt.Errorf("invalid tag %q: expected name or name:version", tag)
	}
	df.Name = name
	if hasVersion {
		df.Version = version
	}
	return nil
}

// ensureTarget guarantees the image always asks for an install directory,
// even when the Dofile has no TARGET directive.
func ensureTarget(df *dofile.Dofile) {
	if df.TargetVariable() != nil {
		return
	}
	implicit := dofile.Variable{
		Name:       "TARGET",
		Prompt:     fmt.Sprintf("Where should %s be installed?", df.Name),
		Default:    "${HOME}/" + df.Name,
		HasDefault: true,
		IsTarget:   true,
	}
	df.Variables = append([]dofile.Variable{implicit}, df.Variables...)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
