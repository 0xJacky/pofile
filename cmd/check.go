package cmd

import (
	"fmt"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/spf13/cobra"
)

type checkResult struct {
	Errors   int            `json:"errors"`
	Warnings int            `json:"warnings"`
	Problems []checkProblem `json:"problems"`
}

type checkProblem struct {
	Lang    string `json:"lang"`
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Warning bool   `json:"warning,omitempty"`
	Message string `json:"message"`
	MsgID   string `json:"msgid"`
}

func newCheckCmd() *cobra.Command {
	var selected selection
	var warnings, asJSON bool
	cmd := &cobra.Command{
		Use:   "check <path>",
		Short: "Verify the placeholders, line breaks and plural forms of every translation",
		Long: `Verify every translation against its source text: it has to keep the
placeholders (%{name}, {name}, %s) and the leading and trailing line breaks,
and a plural message needs one form per plural the language has. Untranslated
and fuzzy messages are skipped.

A leading or trailing space that differs from the source text is a warning,
which --warnings lists. The exit status is 1 when a translation has an error.`,
		Args: withUsage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadCatalogs(args[0], selected)
			if err != nil {
				return err
			}

			nplurals := map[*catalog.File]int{}
			for _, f := range c.files {
				nplurals[f] = f.NPlurals()
			}

			result := checkResult{Problems: []checkProblem{}}
			for _, m := range c.messages {
				for _, f := range c.files {
					e := m.entries[f]
					if e == nil || e.Status() != catalog.Translated {
						continue
					}
					for _, problem := range catalog.Check(e, e.MsgStr, nplurals[f]) {
						if problem.Warning {
							result.Warnings++
							if !warnings {
								continue
							}
						} else {
							result.Errors++
						}
						result.Problems = append(result.Problems, checkProblem{
							Lang:    f.Lang(),
							ID:      c.shortID(m),
							Kind:    problem.Kind,
							Warning: problem.Warning,
							Message: problem.Message,
							MsgID:   e.MsgID,
						})
					}
				}
			}

			if asJSON {
				if err := writeJSON(cmd, result); err != nil {
					return err
				}
			} else {
				out := cmd.OutOrStdout()
				for _, p := range result.Problems {
					level := "error"
					if p.Warning {
						level = "warning"
					}
					fmt.Fprintf(out, "%s %s %s %s: %s  %s\n", level, p.Lang, p.ID, p.Kind, p.Message, quote(clipText(p.MsgID, 60)))
				}
				summary := fmt.Sprintf("# %d errors, %d warnings in %d catalogs", result.Errors, result.Warnings, len(c.files))
				if result.Warnings > 0 && !warnings {
					summary += " (--warnings lists the warnings)"
				}
				fmt.Fprintln(out, summary)
			}
			if result.Errors > 0 {
				return errReported
			}
			return nil
		},
	}
	selected.addFlags(cmd)
	cmd.Flags().BoolVarP(&warnings, "warnings", "w", false, "list the warnings too")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}
