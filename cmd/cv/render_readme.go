// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/ostendorf-cloud/cv/internal/cv"
)

// readmeLanguage is the language of the profile README block. The profile is
// read internationally, so the block is always English.
const readmeLanguage = "en"

// readmeCommand is "cv render readme". It validates both data files first.
// Without --into it writes the block on stdout. With --into it reads that
// README and writes it on stdout with the block replaced, so the caller
// decides what to do with the result and nothing here writes a file.
func readmeCommand(stdout io.Writer) *cobra.Command {
	var dir, into, user, variantName string
	var noStats bool
	c := &cobra.Command{
		Use:   "readme",
		Short: "Write the block for the GitHub profile README",
		Long: "readme validates both data files and writes the English block for a GitHub profile README on stdout,\n" +
			"between the markers <!-- cv:begin --> and <!-- cv:end -->.\n" +
			"With --into it reads that README and writes it with the block replaced. It never writes a file.\n" +
			"The skills variant needs --github-user for the stats images, or --no-stats.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			variant, err := cv.ParseReadmeVariant(variantName)
			if err != nil {
				return usageError{err}
			}
			// The stats block is on by default and needs a user. An explicitly
			// empty user turns it off, a missing one is a mistake and fails. The
			// projects variant has no stats, so it needs neither flag.
			if variant == cv.ReadmeVariantSkills && !noStats && !cmd.Flags().Changed("github-user") {
				return usageError{fmt.Errorf("cv: render readme: --github-user is required, or pass --no-stats")}
			}
			opts := cv.ReadmeOptions{GithubUser: user, Variant: variant}
			if noStats {
				opts.GithubUser = ""
			}
			return runRenderReadme(stdout, dir, into, opts)
		},
	}
	c.Flags().StringVar(&dir, "dir", "data", "directory that holds cv.de.yaml and cv.en.yaml")
	c.Flags().StringVar(&into, "into", "", "README to replace the block in, written on stdout")
	c.Flags().StringVar(&user, "github-user", "", "GitHub account the stats images read, required unless --no-stats")
	c.Flags().BoolVar(&noStats, "no-stats", false, "leave out the stats images")
	c.Flags().StringVar(&variantName, "variant", "skills", "layout of the block: skills or projects")
	return c
}

func runRenderReadme(stdout io.Writer, dir, into string, opts cv.ReadmeOptions) error {
	_, en, err := load(dir)
	if err != nil {
		return err
	}
	out, err := cv.RenderReadme(en, readmeLanguage, opts)
	if err != nil {
		return err
	}
	if into != "" {
		readme, err := os.ReadFile(into) //nolint:gosec // the path is the one the caller names
		if err != nil {
			return fmt.Errorf("cv: %w", err)
		}
		if out, err = cv.ReplaceReadmeBlock(readme, out); err != nil {
			return err
		}
	}
	_, err = stdout.Write(out)
	return err
}
