// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/github"
)

const suggestLong = `suggest-skills prints what the repositories in projects say against what the skills
section claims, as a diff to review. It never writes to data/: the owner edits the data
file by hand.

A language no skill claims is a line starting with +. A skill whose evidence names a
project that no longer uses it is a line starting with -. A language proves no skill
level, so no level is suggested. The command exits zero when it has nothing to suggest,
and when GitHub cannot be reached: it is information only. Invalid data fails it, like
every command that reads data. A suggestion is not remembered: a repeat run prints it
again until a skill claims the language.

The token comes from the file named by GITHUB_TOKEN_FILE, or else from GITHUB_TOKEN. Without
one the calls are anonymous, at GitHub's lower rate limit. The token goes to ` + github.DefaultBaseURL + ` only.`

// suggestCommand is the subcommand suggest-skills.
func suggestCommand(stdout, stderr io.Writer) *cobra.Command {
	var dir, baseURL string
	var timeout time.Duration
	c := &cobra.Command{
		Use:   "suggest-skills",
		Short: "Print skills the repositories suggest, as a diff; writes nothing",
		Long:  suggestLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSuggestSkills(cmd.Context(), stdout, stderr, dir, baseURL, timeout)
		},
	}
	c.Flags().StringVar(&dir, "dir", "data", "directory that holds cv.de.yaml and cv.en.yaml")
	c.Flags().StringVar(&baseURL, "github-url", github.DefaultBaseURL,
		"base URL of the GitHub REST API; the token is sent to "+github.DefaultBaseURL+" only")
	c.Flags().DurationVar(&timeout, "github-timeout", time.Minute, "time budget of all GitHub calls")
	return c
}

// runSuggestSkills loads both data files, looks the projects up on GitHub and prints the
// suggestions. It only reads dir. A failed lookup is a warning on stderr and no failure.
func runSuggestSkills(ctx context.Context, stdout, stderr io.Writer, dir, baseURL string, timeout time.Duration) error {
	de, en, err := load(dir)
	if err != nil {
		return err
	}
	token, err := github.TokenFromEnv(os.Getenv, os.ReadFile)
	if err != nil {
		return fmt.Errorf("cv: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := github.New(github.Config{BaseURL: baseURL, Token: tokenFor(baseURL, token)})
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	enr := cv.Enrich(ctx, client, log, en)
	if err := cv.SuggestSkills(de, en, enr).Write(stdout); err != nil {
		return fmt.Errorf("cv: %w", err)
	}
	return nil
}

// tokenFor returns the token to send to baseURL: the token for the real API and none for any
// other host, so --github-url can never carry a credential to a host of someone's choosing.
func tokenFor(baseURL, token string) string {
	if baseURL != github.DefaultBaseURL {
		return ""
	}
	return token
}
