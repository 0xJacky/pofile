package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/spf13/cobra"
)

const applyHelp = `Write many translations at once. The input is a stream of JSON objects, one
per message, read from standard input or from --file:

  {"id": "1a2b3c4d", "lang": "de", "msgstr": "Speichern"}
  {"id": "1a2b3c4d", "msgstr": {"de": "Speichern", "fr": "Enregistrer"}}
  {"id": "5e6f7a8b", "lang": "ru", "msgstr": ["%{n} файл", "%{n} файла", "%{n} файлов"]}
  {"msgid": "Save", "msgctxt": "menu", "lang": "de", "msgstr": "Speichern"}

"msgstr" is a string, a list of plural forms, or an object of those by
language. "lang" may be left out when <path> is a single file. A message is
named by "id" or by its exact "msgid" (and "msgctxt"). "fuzzy": true marks the
translation as needing review.

Every translation is checked first: it has to keep the placeholders and the
leading and trailing line breaks of the source text, and to give one form per
plural the language has. Translations that pass are written and the others are
reported, so only those need to be sent again. --force writes them anyway.

Only the msgstr lines of the changed messages are rewritten.`

// edit is one translation to write.
type edit struct {
	// label names the edit in a report, e.g. "item 3".
	label   string
	id      string
	msgid   *string
	msgctxt string
	lang    string
	msgstr  []string
	fuzzy   bool
}

type applyResult struct {
	Applied   int           `json:"applied"`
	Unchanged int           `json:"unchanged"`
	Failed    []applyReport `json:"failed"`
	Warnings  []applyReport `json:"warnings"`
	Files     []string      `json:"files"`
	DryRun    bool          `json:"dry_run,omitempty"`
}

type applyReport struct {
	Item    string `json:"item"`
	Lang    string `json:"lang,omitempty"`
	ID      string `json:"id,omitempty"`
	Message string `json:"message"`
}

func newApplyCmd() *cobra.Command {
	var (
		selected selection
		input    string
		dryRun   bool
		force    bool
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use:   "apply <path>",
		Short: "Write translations from JSON",
		Long:  applyHelp,
		Args:  withUsage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			reader := cmd.InOrStdin()
			if input != "" && input != "-" {
				file, err := os.Open(input)
				if err != nil {
					return err
				}
				defer file.Close()
				reader = file
			}
			edits, err := readEdits(reader)
			if err != nil {
				return err
			}
			c, err := loadCatalogs(args[0], selected)
			if err != nil {
				return err
			}
			return report(cmd, c.apply(edits, force, dryRun), asJSON)
		},
	}
	selected.addFlags(cmd)
	cmd.Flags().StringVarP(&input, "file", "f", "", "read the JSON from this file instead of standard input")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "check the translations without writing them")
	cmd.Flags().BoolVar(&force, "force", false, "write translations that fail the checks")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func newSetCmd() *cobra.Command {
	var (
		lang   string
		fuzzy  bool
		force  bool
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "set <path> <id> <msgstr>...",
		Short: "Write the translation of one message",
		Long: `Write the translation of one message in one language. A plural message takes
one <msgstr> per plural form. An empty <msgstr> removes the translation.

The translation is checked like in "pofile apply", which is also the better
choice for several messages or for texts that are awkward to quote in a shell.`,
		Args: withUsage(cobra.MinimumNArgs(3)),
		RunE: func(cmd *cobra.Command, args []string) error {
			var selected selection
			if lang != "" {
				selected.langs = []string{lang}
			}
			c, err := loadCatalogs(args[0], selected)
			if err != nil {
				return err
			}
			edits := []edit{{label: "set", id: args[1], lang: lang, msgstr: args[2:], fuzzy: fuzzy}}
			return report(cmd, c.apply(edits, force, false), asJSON)
		},
	}
	cmd.Flags().StringVarP(&lang, "lang", "l", "", "the language to write, when <path> is a directory")
	cmd.Flags().BoolVar(&fuzzy, "fuzzy", false, "mark the translation as needing review")
	cmd.Flags().BoolVar(&force, "force", false, "write a translation that fails the checks")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// readEdits decodes a stream of JSON objects, or one JSON array of them.
func readEdits(reader io.Reader) ([]edit, error) {
	type item struct {
		ID      string          `json:"id"`
		MsgID   *string         `json:"msgid"`
		Msgctxt string          `json:"msgctxt"`
		Lang    string          `json:"lang"`
		MsgStr  json.RawMessage `json:"msgstr"`
		Fuzzy   bool            `json:"fuzzy"`
	}

	var items []item
	decoder := json.NewDecoder(reader)
	for {
		var raw json.RawMessage
		err := decoder.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("input after item %d is not JSON: %w", len(items), err)
		}
		var batch []item
		if strings.HasPrefix(string(raw), "[") {
			err = strictUnmarshal(raw, &batch)
		} else {
			batch = make([]item, 1)
			err = strictUnmarshal(raw, &batch[0])
		}
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", len(items)+1, err)
		}
		items = append(items, batch...)
	}
	if len(items) == 0 {
		return nil, errors.New("no translations in the input; see `pofile apply --help` for the format")
	}

	var edits []edit
	for i, it := range items {
		label := fmt.Sprintf("item %d", i+1)
		if it.ID == "" && it.MsgID == nil {
			return nil, fmt.Errorf(`%s: needs an "id" or a "msgid"`, label)
		}
		byLang, err := decodeMsgStr(it.MsgStr, it.Lang)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		for _, lang := range slices.Sorted(mapKeys(byLang)) {
			edits = append(edits, edit{
				label: label, id: it.ID, msgid: it.MsgID, msgctxt: it.Msgctxt,
				lang: lang, msgstr: byLang[lang], fuzzy: it.Fuzzy,
			})
		}
	}
	return edits, nil
}

func strictUnmarshal(data []byte, v any) error {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(v)
}

// decodeMsgStr reads the three shapes "msgstr" may have and returns the
// plural forms by language. A msgstr that is not keyed by language belongs
// to lang.
func decodeMsgStr(raw json.RawMessage, lang string) (map[string][]string, error) {
	if len(raw) == 0 {
		return nil, errors.New(`needs a "msgstr"`)
	}
	if forms, err := decodeForms(raw); err == nil {
		return map[string][]string{lang: forms}, nil
	}

	var byLang map[string]json.RawMessage
	if err := json.Unmarshal(raw, &byLang); err != nil || len(byLang) == 0 {
		return nil, errors.New(`"msgstr" must be a string, a list of strings or an object of those by language`)
	}
	if lang != "" {
		return nil, errors.New(`"lang" cannot be combined with a "msgstr" that is keyed by language`)
	}
	result := map[string][]string{}
	for l, value := range byLang {
		forms, err := decodeForms(value)
		if err != nil {
			return nil, fmt.Errorf(`"msgstr" for %s must be a string or a list of strings`, l)
		}
		result[l] = forms
	}
	return result, nil
}

func decodeForms(raw json.RawMessage) ([]string, error) {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}, nil
	}
	var forms []string
	err := json.Unmarshal(raw, &forms)
	return forms, err
}

func mapKeys[V any](m map[string]V) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for key := range m {
			if !yield(key) {
				return
			}
		}
	}
}

// apply writes the edits that pass the checks and saves the files they
// changed.
func (c *catalogs) apply(edits []edit, force, dryRun bool) applyResult {
	result := applyResult{Failed: []applyReport{}, Warnings: []applyReport{}, Files: []string{}, DryRun: dryRun}
	var changed []*catalog.File

	for _, ed := range edits {
		entry := applyReport{Item: ed.label, Lang: ed.lang}
		fail := func(format string, args ...any) {
			entry.Message = fmt.Sprintf(format, args...)
			result.Failed = append(result.Failed, entry)
		}

		f, err := c.file(ed.lang)
		if err != nil {
			fail("%v", err)
			continue
		}
		entry.Lang = f.Lang()

		var m *message
		if ed.msgid != nil {
			m, err = c.findByText(ed.msgctxt, *ed.msgid)
		} else {
			m, err = c.find(ed.id)
		}
		if err != nil {
			fail("%v", err)
			continue
		}
		entry.ID = c.shortID(m)
		e := m.entries[f]
		if e == nil {
			fail("the message is not in %s", f.Path)
			continue
		}

		// Removing a translation needs no check and one empty string will
		// do for every plural form.
		msgstr := ed.msgstr
		if strings.Join(msgstr, "") == "" {
			msgstr = make([]string, max(len(e.MsgStr), 1))
		} else {
			var errs []string
			for _, problem := range catalog.Check(e, msgstr, f.NPlurals()) {
				if problem.Warning {
					warning := entry
					warning.Message = problem.Message
					result.Warnings = append(result.Warnings, warning)
				} else {
					errs = append(errs, problem.Message)
				}
			}
			if len(errs) > 0 && !force {
				fail("%s", strings.Join(errs, "; "))
				continue
			}
		}

		if slices.Equal(msgstr, e.MsgStr) && ed.fuzzy == e.IsFuzzy() {
			result.Unchanged++
			continue
		}
		f.SetTranslation(e, msgstr, ed.fuzzy)
		result.Applied++
		if !slices.Contains(changed, f) {
			changed = append(changed, f)
		}
	}

	for _, f := range changed {
		if !dryRun {
			if err := f.Save(); err != nil {
				result.Failed = append(result.Failed, applyReport{Item: "save", Lang: f.Lang(), Message: err.Error()})
				continue
			}
		}
		result.Files = append(result.Files, f.Path)
	}
	return result
}

// report prints the outcome of apply and fails the command when a
// translation was rejected.
func report(cmd *cobra.Command, result applyResult, asJSON bool) error {
	if asJSON {
		if err := writeJSON(cmd, result); err != nil {
			return err
		}
	} else {
		out := cmd.OutOrStdout()
		verb := "applied"
		if result.DryRun {
			verb = "would apply"
		}
		fmt.Fprintf(out, "%s %d, unchanged %d, failed %d", verb, result.Applied, result.Unchanged, len(result.Failed))
		if len(result.Files) > 0 {
			fmt.Fprintf(out, " (%s)", strings.Join(result.Files, ", "))
		}
		fmt.Fprintln(out)
		for _, failure := range result.Failed {
			fmt.Fprintln(out, "failed  "+failure.line())
		}
		for _, warning := range result.Warnings {
			fmt.Fprintln(out, "warning "+warning.line())
		}
	}
	if len(result.Failed) > 0 {
		return errReported
	}
	return nil
}

func (r applyReport) line() string {
	parts := []string{r.Item}
	if r.Lang != "" {
		parts = append(parts, r.Lang)
	}
	if r.ID != "" {
		parts = append(parts, r.ID)
	}
	return strings.Join(parts, " ") + ": " + r.Message
}
