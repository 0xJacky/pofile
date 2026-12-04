package cmd

import (
	"fmt"
	"text/tabwriter"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/spf13/cobra"
)

type fileStats struct {
	Lang         string `json:"lang"`
	File         string `json:"file"`
	Total        int    `json:"total"`
	Translated   int    `json:"translated"`
	Untranslated int    `json:"untranslated"`
	Fuzzy        int    `json:"fuzzy"`
}

func newStatsCmd() *cobra.Command {
	var selected selection
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "stats <path>",
		Short: "Count translated, untranslated and fuzzy messages per language",
		Args:  withUsage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadCatalogs(args[0], selected)
			if err != nil {
				return err
			}
			var stats []fileStats
			for _, f := range c.files {
				s := fileStats{Lang: f.Lang(), File: f.Path, Total: len(f.Entries)}
				for _, e := range f.Entries {
					switch e.Status() {
					case catalog.Translated:
						s.Translated++
					case catalog.Untranslated:
						s.Untranslated++
					case catalog.Fuzzy:
						s.Fuzzy++
					}
				}
				stats = append(stats, s)
			}
			if asJSON {
				return writeJSON(cmd, stats)
			}

			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "lang\tuntranslated\tfuzzy\ttranslated\ttotal\tfile")
			for _, s := range stats {
				fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\t%s\n", s.Lang, s.Untranslated, s.Fuzzy, s.Translated, s.Total, s.File)
			}
			return w.Flush()
		},
	}
	selected.addFlags(cmd)
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}
