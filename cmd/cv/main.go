// SPDX-License-Identifier: Apache-2.0

// Command cv checks the data of Simon Ostendorf's curriculum vitae and renders it:
// `validate`, `render json`, `render readme`, `suggest-skills` and `version`.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ostendorf-cloud/cv/internal/cv"
)

// Set at build time: -ldflags "-X main.version=1.2.3 -X main.revision=<commit>".
var (
	version  = "dev"
	revision = "unknown"
)

// Exit codes: 1 for a failed command, 2 for a wrong use.
const (
	exitFailed = 1
	exitUsage  = 2
)

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

// usageError marks a mistake of the person who runs the command.
type usageError struct{ error }

func execute(args []string, stdout, stderr io.Writer) int {
	root := command(stdout, stderr)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SilenceUsage = true
	root.SilenceErrors = true
	// A wrong flag is a mistake of use too.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		var u usageError
		if errors.As(err, &u) || strings.HasPrefix(err.Error(), "unknown command") {
			return exitUsage
		}
		return exitFailed
	}
	return 0
}

func command(stdout, stderr io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:     "cv",
		Short:   "Validate and render the curriculum vitae",
		Long:    "cv checks data/cv.de.yaml and data/cv.en.yaml against the data model, renders them as JSON and\nsuggests skills from the languages GitHub reports for the projects.",
		Version: version + " (" + revision + ")",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.SetVersionTemplate("cv {{.Version}}\n")

	var dir string
	validate := &cobra.Command{
		Use:   "validate",
		Short: "Validate both data files",
		Long:  "validate checks cv.de.yaml and cv.en.yaml against the data model and against each other.\nIt prints every problem and exits non-zero on any.",
		Args:  cobra.NoArgs,
		RunE:  func(_ *cobra.Command, _ []string) error { return runValidate(stdout, dir) },
	}
	validate.Flags().StringVar(&dir, "dir", "data", "directory that holds cv.de.yaml and cv.en.yaml")

	render := &cobra.Command{Use: "render", Short: "Render the data", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	var renderDir, out string
	renderJSON := &cobra.Command{
		Use:   "json",
		Short: "Write cv.de.json and cv.en.json",
		Long:  "json validates both data files and then writes cv.de.json and cv.en.json.\nWhen the data is invalid it writes nothing.",
		Args:  cobra.NoArgs,
		RunE:  func(_ *cobra.Command, _ []string) error { return runRenderJSON(stdout, renderDir, out) },
	}
	renderJSON.Flags().StringVar(&renderDir, "dir", "data", "directory that holds cv.de.yaml and cv.en.yaml")
	renderJSON.Flags().StringVar(&out, "out", "rendered", "directory the JSON documents are written to")
	render.AddCommand(renderJSON, readmeCommand(stdout))

	root.AddCommand(validate, render, suggestCommand(stdout, stderr), &cobra.Command{
		Use:   "version",
		Short: "Print the version and the revision",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "cv %s (%s)\n", version, revision)
		},
	})
	return root
}

// load reads and validates the pair of data files in dir.
func load(dir string) (de, en cv.Document, err error) {
	return cv.LoadPair(filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml"))
}

func runValidate(stdout io.Writer, dir string) error {
	if _, _, err := load(dir); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "cv: %s and %s are valid\n", filepath.Join(dir, "cv.de.yaml"), filepath.Join(dir, "cv.en.yaml"))
	return err
}

// runRenderJSON renders both languages before it writes either, so a failure leaves no half set.
func runRenderJSON(stdout io.Writer, dir, out string) error {
	de, en, err := load(dir)
	if err != nil {
		return err
	}
	docs := map[string]cv.Document{"de": de, "en": en}
	rendered := make(map[string][]byte, len(cv.Languages))
	for _, lang := range cv.Languages {
		data, err := cv.RenderJSON(docs[lang], lang)
		if err != nil {
			return err
		}
		rendered[lang] = data
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return fmt.Errorf("cv: %w", err)
	}
	for _, lang := range cv.Languages {
		path := filepath.Join(out, cv.JSONFileName(lang))
		if err := os.WriteFile(path, rendered[lang], 0o600); err != nil {
			return fmt.Errorf("cv: %w", err)
		}
		if _, err := fmt.Fprintln(stdout, path); err != nil {
			return err
		}
	}
	return nil
}
