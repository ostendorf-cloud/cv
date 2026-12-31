// SPDX-License-Identifier: Apache-2.0

// Command cv checks the data of Simon Ostendorf's curriculum vitae and renders it:
// `validate`, `render json`, `render pdf`, `render readme`, `suggest-skills` and `version`.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/github"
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
		Long:  "validate checks the technology catalog, logos, cv.de.yaml and cv.en.yaml against the data model and against each other.\nIt prints every problem and exits non-zero on any.",
		Args:  cobra.NoArgs,
		RunE:  func(_ *cobra.Command, _ []string) error { return runValidate(stdout, dir) },
	}
	validate.Flags().StringVar(&dir, "dir", "data", "directory with cv.de.yaml, cv.en.yaml and optional technologies.yaml and logos/")

	render := &cobra.Command{Use: "render", Short: "Render the data", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	var renderDir, out string
	renderJSON := &cobra.Command{
		Use:   "json",
		Short: "Write cv.de.json and cv.en.json",
		Long:  "json validates both data files and then writes cv.de.json and cv.en.json.\nWhen the data is invalid it writes nothing.",
		Args:  cobra.NoArgs,
		RunE:  func(_ *cobra.Command, _ []string) error { return runRenderJSON(stdout, renderDir, out) },
	}
	renderJSON.Flags().StringVar(&renderDir, "dir", "data", "directory with cv.de.yaml, cv.en.yaml and optional technologies.yaml and logos/")
	renderJSON.Flags().StringVar(&out, "out", "rendered", "directory the JSON documents are written to")
	render.AddCommand(renderJSON, readmeCommand(stdout))

	var pdfDir, pdfOut, typst, photo string
	var typstTimeout time.Duration
	var skillLevels, omitContact bool
	renderPDF := &cobra.Command{
		Use:   "pdf",
		Short: "Write cv.de.pdf and cv.en.pdf",
		Long: "pdf validates both data files, fills the typst template and runs \"typst compile\" with the binary --typst names,\n" +
			"found on PATH by default. mise installs it. --photo names the JPEG portrait of the header, and an empty\n" +
			"value renders without one. --typst-timeout stops a compile that runs too long.\n" +
			"--skill-levels prints the level of every skill. The levels of languages print without it too.\n" +
			"When the data is invalid or a compile fails it writes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if typstTimeout <= 0 {
				return usageError{fmt.Errorf("cv: --typst-timeout must be positive, got %s", typstTimeout)}
			}
			return runRenderPDF(cmd.Context(), stdout, pdfOptions{
				dir: pdfDir, out: pdfOut, typst: typst, photo: photo, timeout: typstTimeout,
				skillLevels: skillLevels, omitContact: omitContact,
			})
		},
	}
	renderPDF.Flags().StringVar(&pdfDir, "dir", "data", "directory with cv.de.yaml, cv.en.yaml and optional technologies.yaml and logos/")
	renderPDF.Flags().StringVar(&pdfOut, "out", "rendered", "directory the PDFs are written to")
	renderPDF.Flags().StringVar(&typst, "typst", "typst", "the typst binary")
	renderPDF.Flags().StringVar(&photo, "photo", "assets/portrait.jpg", "JPEG portrait of the header, empty for none")
	renderPDF.Flags().DurationVar(&typstTimeout, "typst-timeout", time.Minute, "how long one typst compile may run")
	renderPDF.Flags().BoolVar(&omitContact, "omit-contact", false, "omit the contact block from both PDFs")
	renderPDF.Flags().BoolVar(&skillLevels, "skill-levels", false, "print the level of every skill")
	render.AddCommand(renderPDF)

	drift := &cobra.Command{
		Use: "drift", Short: "Compare both catalogs with public GitHub repositories", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			de, en, err := load(dir)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()
			repos, err := github.New(github.Config{}).Inventory(ctx)
			if err != nil {
				return fmt.Errorf("incomplete public inventory: %w", err)
			}
			if err := cv.InventoryDrift(repos, de, en); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "%d public code repositories match both catalogs\n", len(repos))
			return err
		},
	}
	drift.Flags().StringVar(&dir, "dir", "data", "directory that holds both catalogs")
	root.AddCommand(validate, drift, render, suggestCommand(stdout, stderr), &cobra.Command{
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

// runRenderJSON renders both languages before opening either output.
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
	return writePair(stdout, out, cv.JSONFileName, rendered)
}

// pdfOptions are the settings of `render pdf`.
type pdfOptions struct {
	dir, out, typst, photo   string
	timeout                  time.Duration
	skillLevels, omitContact bool
}

// runRenderPDF renders both languages before opening either output.
// The expiry of a certificate and the date of the footer are judged at the time of the run.
func runRenderPDF(ctx context.Context, stdout io.Writer, opts pdfOptions) error {
	de, en, err := load(opts.dir)
	if err != nil {
		return err
	}
	var photo []byte
	if opts.photo != "" {
		if photo, err = cv.LoadPhoto(opts.photo); err != nil {
			return err
		}
	}
	docs := map[string]cv.Document{"de": de, "en": en}
	now := time.Now().UTC()
	rendered := make(map[string][]byte, len(cv.Languages))
	for _, lang := range cv.Languages {
		source, err := cv.RenderTypst(docs[lang], lang, cv.TypstOptions{Now: now, Photo: photo != nil, SkillLevels: opts.skillLevels, OmitContact: opts.omitContact})
		if err != nil {
			return err
		}
		compileCtx, cancel := context.WithTimeout(ctx, opts.timeout)
		pdf, err := cv.CompilePDF(compileCtx, opts.typst, source, photo)
		cancel()
		if err != nil {
			return err
		}
		rendered[lang] = pdf
	}
	return writePair(stdout, opts.out, cv.PDFFileName, rendered)
}

// writePair opens both files before changing either. A later I/O error can
// leave partial output, so report paths only after both files close.
func writePair(stdout io.Writer, out string, filename func(string) string, rendered map[string][]byte) error {
	if err := os.MkdirAll(out, 0o750); err != nil {
		return fmt.Errorf("cv: %w", err)
	}
	var files []*os.File
	var created []*os.File
	for _, lang := range cv.Languages {
		path := filepath.Join(out, filename(lang))
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // The operator chooses the output directory.
		if errors.Is(err, os.ErrExist) {
			f, err = os.OpenFile(path, os.O_WRONLY, 0) //nolint:gosec // The operator chooses the output directory.
		} else if err == nil {
			created = append(created, f)
		}
		if err != nil {
			for _, file := range created {
				err = errors.Join(err, removeCreated(file))
			}
			for _, file := range files {
				err = errors.Join(err, file.Close())
			}
			return fmt.Errorf("cv: %w", err)
		}
		files = append(files, f)
	}
	var err error
	for i, file := range files {
		if err == nil {
			err = overwrite(file, rendered[cv.Languages[i]])
		}
		err = errors.Join(err, file.Close())
	}
	if err != nil {
		return fmt.Errorf("cv: %w", err)
	}
	for _, file := range files {
		if _, err := fmt.Fprintln(stdout, file.Name()); err != nil {
			return err
		}
	}
	return nil
}

func removeCreated(file *os.File) error {
	original, err := file.Stat()
	if err != nil {
		return err
	}
	current, err := os.Lstat(file.Name())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return nil
	}
	return os.Remove(file.Name())
}

func overwrite(file *os.File, data []byte) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() {
		if err := file.Truncate(0); err != nil {
			return err
		}
	}
	_, err = file.Write(data)
	return err
}
