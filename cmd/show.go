package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/0xJacky/pofile/internal/source"
	"github.com/spf13/cobra"
)

const showHelp = `Show everything a translator needs to know about a message: its full text,
context and comments, what it is translated to in the other languages, and the
code that uses it.

The code is found through the "#:" references of the message. Catalogs that
were extracted without references are covered too: the source files are
searched for the text instead. Files that git ignores are left out.`

type shownMessage struct {
	ID           string              `json:"id"`
	Msgctxt      string              `json:"msgctxt,omitempty"`
	MsgID        string              `json:"msgid"`
	MsgIDPlural  string              `json:"msgid_plural,omitempty"`
	Comments     []string            `json:"comments,omitempty"`
	Flags        []string            `json:"flags,omitempty"`
	Untranslated []string            `json:"untranslated,omitempty"`
	Fuzzy        []string            `json:"fuzzy,omitempty"`
	Translations map[string][]string `json:"translations,omitempty"`
	// PluralForms is how many msgstr each language takes, for a plural message.
	PluralForms map[string]int `json:"plural_forms,omitempty"`
	Uses        int            `json:"uses"`
	Code        []codeSnippet  `json:"code,omitempty"`
}

type codeSnippet struct {
	File      string   `json:"file"`
	Generated bool     `json:"generated,omitempty"`
	Loose     bool     `json:"loose,omitempty"`
	Start     int      `json:"start"`
	Hits      []int    `json:"hits"`
	Lines     []string `json:"lines"`
}

func newShowCmd() *cobra.Command {
	var (
		selected selection
		context  int
		maxUses  int
		root     string
		noCode   bool
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use:   "show <path> <id>...",
		Short: "Show messages with their translations and the code that uses them",
		Long:  showHelp,
		Args:  withUsage(cobra.MinimumNArgs(2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadCatalogs(args[0], selected)
			if err != nil {
				return err
			}
			var messages []*message
			for _, id := range args[1:] {
				m, err := c.find(id)
				if err != nil {
					return err
				}
				messages = append(messages, m)
			}

			if root == "" {
				root = projectRoot(c.files[0].Path)
			}
			finder := &source.Finder{Root: root}

			var shown []shownMessage
			for _, m := range messages {
				s := c.show(m)
				if !noCode {
					usage := finder.Find(c.query(m), context, maxUses)
					s.Uses = usage.Total
					for _, snippet := range usage.Snippets {
						s.Code = append(s.Code, codeSnippet{
							File:      displayPath(snippet.File),
							Generated: snippet.Generated,
							Loose:     snippet.Loose,
							Start:     snippet.Start,
							Hits:      snippet.Hits,
							Lines:     snippet.Lines,
						})
					}
				}
				shown = append(shown, s)
			}
			if asJSON {
				return writeJSON(cmd, shown)
			}

			out := cmd.OutOrStdout()
			for i, s := range shown {
				if i > 0 {
					fmt.Fprintln(out)
				}
				fmt.Fprint(out, s.text(c, noCode))
			}
			return nil
		},
	}
	selected.addFlags(cmd)
	cmd.Flags().IntVarP(&context, "context", "C", 3, "lines of code to print above and below each use")
	cmd.Flags().IntVar(&maxUses, "max-uses", 3, "print at most this many uses per message")
	cmd.Flags().StringVar(&root, "src", "", "directory of the source code (default: the git repository of the catalog)")
	cmd.Flags().BoolVar(&noCode, "no-code", false, "do not look the message up in the code")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func (c *catalogs) show(m *message) shownMessage {
	e := m.source
	s := shownMessage{
		ID:           c.shortID(m),
		Msgctxt:      e.Msgctxt,
		MsgID:        e.MsgID,
		MsgIDPlural:  e.MsgIDPlural,
		Comments:     slices.Concat(e.Extracted, e.Comments),
		Untranslated: c.langsWhere(m, func(e *catalog.Entry) bool { return e.Status() == catalog.Untranslated }),
		Fuzzy:        c.langsWhere(m, (*catalog.Entry).IsFuzzy),
		Translations: c.translations(m),
	}
	for _, flag := range e.Flags {
		if flag != "fuzzy" {
			s.Flags = append(s.Flags, flag)
		}
	}
	if e.IsPlural() {
		s.PluralForms = map[string]int{}
		for _, f := range c.files {
			if m.entries[f] != nil {
				s.PluralForms[f.Lang()] = f.NPlurals()
			}
		}
	}
	return s
}

// query describes m for the lookup of its uses.
func (c *catalogs) query(m *message) source.Query {
	q := source.Query{MsgID: m.source.MsgID, Msgctxt: m.source.Msgctxt, References: m.source.References}
	for _, other := range c.messages {
		if other != m && other.source.MsgID == q.MsgID && other.source.Msgctxt != "" {
			q.OtherContexts = append(q.OtherContexts, other.source.Msgctxt)
		}
	}
	return q
}

func (s shownMessage) text(c *catalogs, noCode bool) string {
	var b strings.Builder
	field := func(name, value string) { fmt.Fprintf(&b, "  %s: %s\n", name, value) }

	fmt.Fprintln(&b, s.ID)
	if s.Msgctxt != "" {
		field("msgctxt", quote(s.Msgctxt))
	}
	field("msgid", quote(s.MsgID))
	if s.MsgIDPlural != "" {
		field("msgid_plural", quote(s.MsgIDPlural))
		field("plural forms", c.pluralForms(s.PluralForms))
	}
	for _, comment := range s.Comments {
		field("comment", comment)
	}
	if len(s.Flags) > 0 {
		field("flags", strings.Join(s.Flags, ", "))
	}
	if len(s.Untranslated) > 0 {
		field("untranslated", c.langLabel(s.Untranslated))
	}
	for _, f := range c.files {
		forms, ok := s.Translations[f.Lang()]
		if !ok {
			continue
		}
		name := f.Lang()
		if slices.Contains(s.Fuzzy, name) {
			name += " (fuzzy)"
		}
		field(name, quoteForms(forms, 0))
	}
	if noCode {
		return b.String()
	}

	shownUses := 0
	for _, snippet := range s.Code {
		shownUses += len(snippet.Hits)
	}
	switch {
	case s.Uses == 0:
		field("code", "not found, the message may no longer be in use")
	case s.Uses > shownUses:
		field("code", fmt.Sprintf("%d uses, showing %d (--max-uses for more)", s.Uses, shownUses))
	}
	for _, snippet := range s.Code {
		title := snippet.File
		switch {
		case snippet.Loose:
			title += " (found inside a longer text, may be unrelated)"
		case snippet.Generated:
			title += " (generated file)"
		}
		fmt.Fprintf(&b, "  %s\n", title)
		for i, line := range snippet.Lines {
			number := snippet.Start + i
			mark := " "
			if slices.Contains(snippet.Hits, number) {
				mark = ">"
			}
			fmt.Fprintf(&b, "  %s %4d  %s\n", mark, number, line)
		}
	}
	return b.String()
}

// pluralForms prints how many msgstr a plural message takes per language,
// e.g. "1 (ja zh_CN), 2 (de fr)".
func (c *catalogs) pluralForms(byLang map[string]int) string {
	var counts []int
	langs := map[int][]string{}
	for _, f := range c.files {
		n, ok := byLang[f.Lang()]
		if !ok {
			continue
		}
		if !slices.Contains(counts, n) {
			counts = append(counts, n)
		}
		langs[n] = append(langs[n], f.Lang())
	}
	slices.Sort(counts)
	var parts []string
	for _, n := range counts {
		parts = append(parts, fmt.Sprintf("%d (%s)", n, strings.Join(langs[n], " ")))
	}
	return strings.Join(parts, ", ")
}

// projectRoot is the git repository that holds the catalog, or the current
// directory when there is none.
func projectRoot(catalogPath string) string {
	out, err := exec.Command("git", "-C", filepath.Dir(catalogPath), "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "."
	}
	return strings.TrimSpace(string(out))
}

// displayPath prints a path relative to the current directory when it lies
// below it.
func displayPath(path string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	// The working directory may be reached through a symlink.
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return abs
	}
	return rel
}
