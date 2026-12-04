package cmd

import (
	"errors"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// errReported ends a command with a failing exit status after it has
// already printed what went wrong.
var errReported = errors.New("reported")

const rootHelp = `pofile reads and edits gettext PO catalogs. It is made for translating with
little output: list what needs work, read each message next to the code that
uses it, write the translations back, and leave every other line untouched.

A typical session, where <path> is one .po file or a directory of them:

  pofile stats <path>                  how much is left, per language
  pofile list <path>                   messages that need a translation
  pofile show <path> <id>...           a message, its translations in other
                                       languages and the code that uses it
  pofile apply <path> <<'EOF'          write translations, one JSON per line
  {"id":"1a2b3c4d","msgstr":{"de":"Speichern","fr":"Enregistrer"}}
  EOF
  pofile check <path>                  verify placeholders and plural forms

A message has the same <id> in every catalog, and any unique prefix of it is
accepted. Narrow a directory down with --lang or --exclude, for example
"--exclude en" when en.po only mirrors the source text.`

// version is set by the release build. Other builds report the version of
// the module they were built from.
var version string

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "pofile",
		Short:         "Read and edit gettext PO catalogs",
		Long:          rootHelp,
		Version:       buildVersion(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{{.Version}}\n")
	root.AddCommand(
		newStatsCmd(),
		newListCmd(),
		newShowCmd(),
		newSetCmd(),
		newApplyCmd(),
		newCheckCmd(),
		newBuildCmd(),
	)
	return root
}

// Execute runs the command line and exits with status 1 when it fails.
func Execute() {
	err := newRootCmd().Execute()
	if err == nil {
		return
	}
	if !errors.Is(err, errReported) {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(1)
}
