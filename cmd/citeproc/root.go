/*
Copyright © 2024-2026 Front Matter <info@front-matter.io>
*/
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/front-matter/citeproc/internal/cli"
)

// version is set at release time by goreleaser (-X main.version=v0.2.0).
var version = ""

// buildVersion returns the release version, else the module version that
// "go install …@v0.2.0" records, else the version of this source tree.
func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "v0.2"
}

// rootCmd is the base command; it only groups the subcommands.
var rootCmd = &cobra.Command{
	Use:           "citeproc",
	Version:       buildVersion(),
	Short:         "Render citations and bibliographies with CSL styles",
	Long:          "citeproc renders citations and bibliographies from CSL-JSON items with Citation Style Language (CSL) 1.0.2 styles.",
	SilenceUsage:  true,
	SilenceErrors: true,
}

func newRenderCmd() *cobra.Command {
	var opts cli.RenderOptions
	cmd := &cobra.Command{
		Use:   "render [flags] items.json",
		Short: "Render citations and a bibliography from CSL-JSON",
		Long: `Render reads CSL-JSON items from a file ("-" for stdin) and writes the
bibliography, and the citations given with --cite, to stdout. Warnings go
to stderr.

Without --cite, every item is listed in the bibliography. With --cite, only
the cited items are, unless --all is given. Each --cite is one citation, a
";"-separated list of cites "key" or "key, locator". A locator may start
with a label in the output locale ("chap. 3", "Kap. 3"); without one it is
a page. Text after the locator, such as ", emphasis added", is the suffix.

Exit codes: 0 on success, 1 on errors, 2 on invalid arguments.`,
		Example: `  citeproc render --style apa refs.json
  citeproc render --cite "doe2020, 12" --cite "doe2020, chap. 3; roe1999" --format text refs.json
  citeproc render --style my-style.csl --locale de-DE --output json refs.json`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return fmt.Errorf("%w: %w", cli.ErrUsage, err)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var in io.Reader = os.Stdin
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close() //nolint:errcheck // read-only file
				in = f
			}
			output, err := cmd.Flags().GetString("output")
			if err != nil {
				return err
			}
			switch output {
			case "text":
			case "json":
				opts.JSON = true
			default:
				return fmt.Errorf("%w: --output must be text or json, not %q", cli.ErrUsage, output)
			}
			return cli.Render(cmd.OutOrStdout(), cmd.ErrOrStderr(), in, opts)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Style, "style", "apa", "embedded style name (apa, modern-language-association, vancouver) or path to a .csl file")
	f.StringVar(&opts.Locale, "locale", "", "locale as a BCP 47 tag (default: the style's default-locale, else en-US)")
	f.StringVar(&opts.Format, "format", "html", "markup of citations and entries: html or text")
	f.String("output", "text", "output: text, or json for one JSON object")
	f.StringArrayVar(&opts.Cites, "cite", nil, `a citation: "key", "key, p. 12" (label from the locale, default page) or several separated by ";" (repeatable)`)
	f.BoolVar(&opts.All, "all", false, "list every item in the bibliography, cited or not")
	return cmd
}

// Execute runs the command and exits with 1 on errors, 2 on usage errors.
func Execute() {
	rootCmd.AddCommand(newRenderCmd())
	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return fmt.Errorf("%w: %w", cli.ErrUsage, err)
	})
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err) //nolint:errcheck // nothing to do if stderr fails
		if errors.Is(err, cli.ErrUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}
