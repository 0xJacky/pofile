package cmd

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/spf13/cobra"
)

const listHelp = `List messages, one per line: its id and its text. A message that is missing
in several languages is listed once, and a line that starts with "@" names
the languages in which the messages below it have the requested status.

By default this lists what needs work (--status todo: untranslated or fuzzy)
and stops after 50 messages; --offset continues.

To see how a term was translated before, search the translated messages:

  pofile list <path> --status all --grep 'upstream' --translations --lang de`

type listedMessage struct {
	ID          string `json:"id"`
	Msgctxt     string `json:"msgctxt,omitempty"`
	MsgID       string `json:"msgid"`
	MsgIDPlural string `json:"msgid_plural,omitempty"`
	// Langs are the languages in which the message has the listed status.
	Langs        []string            `json:"langs"`
	Fuzzy        []string            `json:"fuzzy,omitempty"`
	Translations map[string][]string `json:"translations,omitempty"`
}

type listing struct {
	Matched  int             `json:"matched"`
	Total    int             `json:"total"`
	Offset   int             `json:"offset"`
	Messages []listedMessage `json:"messages"`
}

func newListCmd() *cobra.Command {
	var (
		selected     selection
		status, grep string
		limit        int
		offset       int
		full         bool
		translations bool
		asJSON       bool
	)
	cmd := &cobra.Command{
		Use:     "list <path>",
		Aliases: []string{"ls"},
		Short:   "List the messages that need a translation, or search all of them",
		Long:    listHelp,
		Args:    withUsage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			hasStatus, err := statusFilter(status)
			if err != nil {
				return err
			}
			pattern, err := regexp.Compile("(?i)" + grep)
			if err != nil {
				return fmt.Errorf("--grep: %w", err)
			}
			c, err := loadCatalogs(args[0], selected)
			if err != nil {
				return err
			}

			result := listing{Total: len(c.messages), Offset: offset, Messages: []listedMessage{}}
			for _, m := range c.messages {
				langs := c.langsWhere(m, hasStatus)
				if len(langs) == 0 || (grep != "" && !c.matches(m, pattern)) {
					continue
				}
				result.Matched++
				if result.Matched <= offset || (limit > 0 && len(result.Messages) == limit) {
					continue
				}
				listed := listedMessage{
					ID:          c.shortID(m),
					Msgctxt:     m.source.Msgctxt,
					MsgID:       m.source.MsgID,
					MsgIDPlural: m.source.MsgIDPlural,
					Langs:       langs,
					Fuzzy:       c.langsWhere(m, (*catalog.Entry).IsFuzzy),
				}
				if translations {
					listed.Translations = c.translations(m)
				}
				result.Messages = append(result.Messages, listed)
			}
			if asJSON {
				return writeJSON(cmd, result)
			}

			out := cmd.OutOrStdout()
			textLimit := 100
			if full {
				textLimit = 0
			}
			langs := ""
			for _, m := range result.Messages {
				// Most messages are missing in the same languages, so the
				// languages are only printed when they change.
				if label := c.langLabel(m.Langs); len(c.files) > 1 && label != langs {
					langs = label
					fmt.Fprintln(out, "@ "+langs)
				}
				line := m.ID
				if len(m.Fuzzy) > 0 {
					line += "  fuzzy:" + c.langLabel(m.Fuzzy)
				}
				line += "  " + describe(m.Msgctxt, m.MsgID, m.MsgIDPlural, textLimit)
				fmt.Fprintln(out, line)
				for _, f := range c.files {
					if forms, ok := m.Translations[f.Lang()]; ok {
						fmt.Fprintf(out, "    %s: %s\n", f.Lang(), quoteForms(forms, textLimit))
					}
				}
			}

			shown := len(result.Messages)
			summary := fmt.Sprintf("%d of %d messages match --status %s", result.Matched, result.Total, status)
			if grep != "" {
				summary += " --grep " + quote(grep)
			}
			if rest := result.Matched - offset - shown; rest > 0 {
				summary += fmt.Sprintf("; %d more with --offset %d", rest, offset+shown)
			}
			fmt.Fprintln(out, "# "+summary)
			if lang := c.sourceLanguage(); lang != "" && status == "todo" && len(selected.langs) == 0 {
				fmt.Fprintf(out, "# %s has next to no translations. If it only mirrors the source text, add --exclude %s\n", lang, lang)
			}
			return nil
		},
	}
	selected.addFlags(cmd)
	cmd.Flags().StringVarP(&status, "status", "s", "todo", "todo, untranslated, fuzzy, translated or all")
	cmd.Flags().StringVarP(&grep, "grep", "g", "", "only messages whose text, context or translation matches this regexp (case-insensitive)")
	cmd.Flags().IntVarP(&limit, "limit", "n", 50, "list at most this many messages, 0 for all")
	cmd.Flags().IntVar(&offset, "offset", 0, "skip this many messages")
	cmd.Flags().BoolVar(&full, "full", false, "do not cut long texts")
	cmd.Flags().BoolVarP(&translations, "translations", "t", false, "print the existing translations below each message")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func statusFilter(status string) (func(*catalog.Entry) bool, error) {
	switch status {
	case "todo":
		return func(e *catalog.Entry) bool { return e.Status() != catalog.Translated }, nil
	case "all":
		return func(*catalog.Entry) bool { return true }, nil
	case string(catalog.Untranslated), string(catalog.Fuzzy), string(catalog.Translated):
		return func(e *catalog.Entry) bool { return string(e.Status()) == status }, nil
	}
	return nil, fmt.Errorf("--status %q: use todo, untranslated, fuzzy, translated or all", status)
}

// sourceLanguage guesses which catalog is in the language of the msgids and
// therefore meant to stay empty: the only one that is almost untranslated
// while another one is mostly done.
func (c *catalogs) sourceLanguage() string {
	var empty []string
	anyDone := false
	for _, f := range c.files {
		untranslated := 0
		for _, e := range f.Entries {
			if e.Status() == catalog.Untranslated {
				untranslated++
			}
		}
		switch share := float64(untranslated) / float64(max(len(f.Entries), 1)); {
		case share > 0.9:
			empty = append(empty, f.Lang())
		case share < 0.5:
			anyDone = true
		}
	}
	if len(empty) == 1 && anyDone {
		return empty[0]
	}
	return ""
}

// matches reports whether pattern matches the text of m, its context or one
// of its translations.
func (c *catalogs) matches(m *message, pattern *regexp.Regexp) bool {
	texts := []string{m.source.Msgctxt, m.source.MsgID, m.source.MsgIDPlural}
	for _, f := range c.files {
		if e := m.entries[f]; e != nil {
			texts = append(texts, e.MsgStr...)
		}
	}
	for _, text := range texts {
		if text != "" && pattern.MatchString(text) {
			return true
		}
	}
	return false
}

// translations returns what m is translated to, by language. Languages that
// have nothing yet are left out.
func (c *catalogs) translations(m *message) map[string][]string {
	result := map[string][]string{}
	for _, f := range c.files {
		if e := m.entries[f]; e != nil && strings.Join(e.MsgStr, "") != "" {
			result[f.Lang()] = e.MsgStr
		}
	}
	return result
}

// describe prints the text of a message on one line.
func describe(msgctxt, msgid, plural string, limit int) string {
	text := quote(clipText(msgid, limit))
	if msgctxt != "" {
		text = "[" + msgctxt + "] " + text
	}
	if plural != "" {
		text += " | plural " + quote(clipText(plural, limit))
	}
	return text
}

func quoteForms(forms []string, limit int) string {
	quoted := make([]string, len(forms))
	for i, form := range forms {
		quoted[i] = quote(clipText(form, limit))
	}
	return strings.Join(quoted, " | ")
}
