package cmd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/spf13/cobra"
)

// catalogs are the PO files a command works on, with their messages matched
// up across languages.
type catalogs struct {
	files    []*catalog.File
	messages []*message
	// idLength is how many characters of an ID tell every message apart.
	idLength int
}

// message is one msgid and its entry in each file that has it.
type message struct {
	id      string
	entries map[*catalog.File]*catalog.Entry
	// source is the entry of the first file that has the message. The text
	// to translate is the same in all of them.
	source *catalog.Entry
}

// selection holds the flags that narrow a directory of catalogs down.
type selection struct {
	langs, exclude []string
}

func (s *selection) addFlags(cmd *cobra.Command) {
	cmd.Flags().StringSliceVarP(&s.langs, "lang", "l", nil, "only these languages, e.g. zh_CN,de")
	cmd.Flags().StringSliceVarP(&s.exclude, "exclude", "x", nil, "all languages but these")
}

// loadCatalogs reads the .po file at path, or every .po file below it when
// path is a directory, and keeps the languages that s selects.
func loadCatalogs(path string, s selection) (*catalogs, error) {
	paths, err := catalogPaths(path)
	if err != nil {
		return nil, err
	}

	var all []*catalog.File
	for _, p := range paths {
		f, err := catalog.Load(p)
		if err != nil {
			return nil, err
		}
		all = append(all, f)
	}
	slices.SortStableFunc(all, func(a, b *catalog.File) int { return cmp.Compare(a.Lang(), b.Lang()) })

	known := func(lang string) bool {
		return slices.ContainsFunc(all, func(f *catalog.File) bool { return f.Lang() == lang })
	}
	for _, lang := range slices.Concat(s.langs, s.exclude) {
		if !known(lang) {
			return nil, fmt.Errorf("no catalog for language %q in %s (have: %s)", lang, path, langList(all))
		}
	}

	// A language names its catalog, in --lang as in the input of apply.
	for i := 1; i < len(all); i++ {
		if all[i].Lang() == all[i-1].Lang() {
			return nil, fmt.Errorf("%s and %s are both catalogs for %s; pass one of them instead of %s",
				all[i-1].Path, all[i].Path, all[i].Lang(), path)
		}
	}

	c := &catalogs{}
	for _, f := range all {
		if len(s.langs) > 0 && !slices.Contains(s.langs, f.Lang()) {
			continue
		}
		if slices.Contains(s.exclude, f.Lang()) {
			continue
		}
		c.files = append(c.files, f)
	}
	if len(c.files) == 0 {
		return nil, fmt.Errorf("--lang and --exclude leave no catalog in %s", path)
	}
	c.match()
	return c, nil
}

func catalogPaths(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}

	var paths []string
	err = filepath.WalkDir(path, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "node_modules" || entry.Name() == ".git") {
			return filepath.SkipDir
		}
		if !entry.IsDir() && filepath.Ext(p) == ".po" {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no .po file in %s", path)
	}
	return paths, nil
}

// match groups the entries of all files by message, in the order of the
// first file and then of each file that adds new ones.
func (c *catalogs) match() {
	byID := map[string]*message{}
	for _, f := range c.files {
		for _, e := range f.Entries {
			id := e.ID()
			m := byID[id]
			if m == nil {
				m = &message{id: id, source: e, entries: map[*catalog.File]*catalog.Entry{}}
				byID[id] = m
				c.messages = append(c.messages, m)
			}
			if m.entries[f] == nil {
				m.entries[f] = e
			}
		}
	}

	c.idLength = 8
	for c.idLength < 40 && !c.idsAreUnique() {
		c.idLength++
	}
}

func (c *catalogs) idsAreUnique() bool {
	seen := map[string]bool{}
	for _, m := range c.messages {
		short := c.shortID(m)
		if seen[short] {
			return false
		}
		seen[short] = true
	}
	return true
}

func (c *catalogs) shortID(m *message) string { return m.id[:c.idLength] }

// find returns the message that id names. id may be any prefix of an ID that
// belongs to a single message.
func (c *catalogs) find(id string) (*message, error) {
	prefix := strings.ToLower(strings.TrimSpace(id))
	var found []*message
	for _, m := range c.messages {
		if prefix != "" && strings.HasPrefix(m.id, prefix) {
			found = append(found, m)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no message with id %q in %s; `pofile list` prints the ids", id, langList(c.files))
	case 1:
		return found[0], nil
	}
	var candidates []string
	for _, m := range found[:min(len(found), 5)] {
		candidates = append(candidates, c.shortID(m)+" "+quote(clipText(m.source.MsgID, 40)))
	}
	return nil, fmt.Errorf("id %q matches %d messages: %s", id, len(found), strings.Join(candidates, ", "))
}

// findByText returns the message with exactly this context and msgid.
func (c *catalogs) findByText(msgctxt, msgid string) (*message, error) {
	id := catalog.MessageID(msgctxt, msgid)
	for _, m := range c.messages {
		if m.id == id {
			return m, nil
		}
	}
	return nil, fmt.Errorf("no message with msgid %s", quote(clipText(msgid, 60)))
}

// file returns the catalog of a language. An empty lang names the only
// catalog there is.
func (c *catalogs) file(lang string) (*catalog.File, error) {
	if lang == "" {
		if len(c.files) == 1 {
			return c.files[0], nil
		}
		return nil, fmt.Errorf("no language given, and there are %d catalogs: %s", len(c.files), langList(c.files))
	}
	for _, f := range c.files {
		if f.Lang() == lang {
			return f, nil
		}
	}
	return nil, fmt.Errorf("no catalog for language %q (have: %s)", lang, langList(c.files))
}

// langsWhere lists the languages whose entry of m satisfies keep.
func (c *catalogs) langsWhere(m *message, keep func(*catalog.Entry) bool) []string {
	var langs []string
	for _, f := range c.files {
		if e := m.entries[f]; e != nil && keep(e) {
			langs = append(langs, f.Lang())
		}
	}
	return langs
}

// langLabel prints a list of languages, as "all" when it names every catalog.
func (c *catalogs) langLabel(langs []string) string {
	if len(langs) == len(c.files) && len(langs) > 1 {
		return "all"
	}
	return strings.Join(langs, ",")
}

func langList(files []*catalog.File) string {
	var langs []string
	for _, f := range files {
		langs = append(langs, f.Lang())
	}
	return strings.Join(langs, ", ")
}

// quote prints s as a JSON string, which keeps line breaks and quotes
// unambiguous on one line.
func quote(s string) string {
	var b strings.Builder
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// clipText cuts s to at most limit characters.
func clipText(s string, limit int) string {
	runes := []rune(s)
	if limit <= 0 || len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

// withUsage makes a wrong number of arguments print how the command is called.
func withUsage(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return fmt.Errorf("%w\nusage: %s", err, cmd.UseLine())
		}
		return nil
	}
}

// writeJSON prints v as indented JSON.
func writeJSON(cmd *cobra.Command, v any) error {
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}
