// Package catalog reads and edits PO files without losing anything. A File
// keeps every source line, so saving after an edit only changes the lines of
// the entries that were edited.
package catalog

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Status tells whether an entry still needs a translator.
type Status string

const (
	Untranslated Status = "untranslated"
	Fuzzy        Status = "fuzzy"
	Translated   Status = "translated"
)

// Entry is one message of a catalog.
type Entry struct {
	Msgctxt     string
	MsgID       string
	MsgIDPlural string
	MsgStr      []string
	Flags       []string
	// Comments were written by translators, Extracted come from the source code.
	Comments  []string
	Extracted []string
	// References are the "#:" lines. Each holds one or more "path:line"
	// locations, separated by spaces.
	References []string

	// The source lines of the entry: comments, then msgctxt to msgid_plural,
	// then msgstr.
	head, key, tail []string
}

// File is a parsed PO catalog.
type File struct {
	Path    string
	Entries []*Entry
	// Header is the text of the header entry: one "Key: value" per line.
	Header string

	chunks []chunk
	// lineEnd is what follows the text of a line before its "\n": "\r" in a
	// file with CRLF line endings, nothing otherwise.
	lineEnd string
}

// A chunk is either an entry or lines that belong to none, such as blank
// lines and obsolete entries.
type chunk struct {
	entry *Entry
	raw   []string
}

// Load parses the catalog at path.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f.Path = path
	return f, nil
}

// Save writes the catalog back to its path. The file is replaced in one
// step, so a failure leaves the old one whole.
func (f *File) Save() error {
	// A path that is a symbolic link stays one: the file it points to is
	// the one to replace.
	path := f.Path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err = tmp.Write(f.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Bytes returns the catalog in PO format.
func (f *File) Bytes() []byte {
	var lines []string
	for _, c := range f.chunks {
		if c.entry == nil {
			lines = append(lines, c.raw...)
			continue
		}
		lines = append(lines, c.entry.head...)
		lines = append(lines, c.entry.key...)
		lines = append(lines, c.entry.tail...)
	}
	return []byte(strings.Join(lines, "\n"))
}

// Lang is the language of the catalog: its Language header, or the locale
// that its path names when the header is missing.
func (f *File) Lang() string {
	if lang, _ := HeaderField(f.Header, "Language"); lang != "" {
		return lang
	}
	dir, name := filepath.Split(f.Path)
	if filepath.Base(dir) == "LC_MESSAGES" {
		return filepath.Base(filepath.Dir(filepath.Clean(dir)))
	}
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// HeaderField looks a field up in the text of a header entry.
func HeaderField(header, key string) (value string, ok bool) {
	for line := range strings.SplitSeq(header, "\n") {
		if name, value, isField := strings.Cut(line, ":"); isField && strings.TrimSpace(name) == key {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}

var npluralsPattern = regexp.MustCompile(`nplurals\s*=\s*(\d+)`)

// NPlurals is the number of plural forms the catalog declares, or 0 when it
// declares none.
func (f *File) NPlurals() int {
	forms, _ := HeaderField(f.Header, "Plural-Forms")
	match := npluralsPattern.FindStringSubmatch(forms)
	if match == nil {
		return 0
	}
	n, _ := strconv.Atoi(match[1])
	return n
}

// SetTranslation replaces the translation of e and its fuzzy flag, and
// reports whether that changed anything. A plural message takes one msgstr
// per plural form and any other message exactly one. A blank msgstr removes
// the translation, whatever the number of forms.
func (f *File) SetTranslation(e *Entry, msgstr []string, fuzzy bool) (changed bool, err error) {
	switch {
	case Blank(msgstr):
		msgstr = make([]string, max(len(e.MsgStr), 1))
	case !e.IsPlural() && len(msgstr) != 1:
		return false, fmt.Errorf("the message has no plural forms, but %d msgstr were given", len(msgstr))
	}
	if slices.Equal(msgstr, e.MsgStr) && fuzzy == e.IsFuzzy() {
		return false, nil
	}

	e.MsgStr = slices.Clone(msgstr)
	e.tail = renderTranslation(e.IsPlural(), e.MsgStr)
	for i := range e.tail {
		e.tail[i] += f.lineEnd
	}
	if fuzzy != e.IsFuzzy() {
		e.setFuzzy(fuzzy, f.lineEnd)
	}
	return true, nil
}

// Count tells how many messages of the catalog have each status.
func (f *File) Count() map[Status]int {
	count := map[Status]int{}
	for _, e := range f.Entries {
		count[e.Status()]++
	}
	return count
}

// Blank reports whether msgstr holds no text at all.
func Blank(msgstr []string) bool {
	return !slices.ContainsFunc(msgstr, func(form string) bool { return form != "" })
}

// MessageID derives the ID of a message from its context and msgid. It is
// the same in every catalog that holds the message.
func MessageID(msgctxt, msgid string) string {
	key := msgid
	if msgctxt != "" {
		key = msgctxt + "\x04" + msgid
	}
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (e *Entry) ID() string { return MessageID(e.Msgctxt, e.MsgID) }

func (e *Entry) IsPlural() bool { return e.MsgIDPlural != "" }

// Locations lists the "path:line" places that the references name.
func (e *Entry) Locations() []string {
	return strings.Fields(strings.Join(e.References, " "))
}

func (e *Entry) IsFuzzy() bool { return slices.Contains(e.Flags, "fuzzy") }

func (e *Entry) Status() Status {
	if len(e.MsgStr) == 0 || slices.Contains(e.MsgStr, "") {
		return Untranslated
	}
	if e.IsFuzzy() {
		return Fuzzy
	}
	return Translated
}

// setFuzzy rewrites the flag comment. Clearing the flag also drops the "#|"
// comments, which only record what a fuzzy translation was made for.
func (e *Entry) setFuzzy(fuzzy bool, lineEnd string) {
	e.Flags = slices.DeleteFunc(e.Flags, func(flag string) bool { return flag == "fuzzy" })
	if fuzzy {
		e.Flags = append([]string{"fuzzy"}, e.Flags...)
	}

	isPrevious := func(line string) bool { return marker(view(line)) == "#|" }
	head := slices.DeleteFunc(slices.Clone(e.head), func(line string) bool {
		return marker(view(line)) == "#," || (isPrevious(line) && !fuzzy)
	})
	if len(e.Flags) > 0 {
		flags := "#, " + strings.Join(e.Flags, ", ") + lineEnd
		at := slices.IndexFunc(head, isPrevious)
		if at < 0 {
			at = len(head)
		}
		head = slices.Insert(head, at, flags)
	}
	e.head = head
}
