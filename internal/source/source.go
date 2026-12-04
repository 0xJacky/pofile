// Package source finds where a message is used in the code of a project, so
// that a translator can read it in context.
package source

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// maxFileSize keeps bundles and data dumps out of the search.
const maxFileSize = 1 << 20

// maxLineLength is where a line of a snippet is cut.
const maxLineLength = 300

// Finder locates messages in the files of the project at Root. Those are
// the files git knows of and does not ignore, or every file below Root when
// it is no git repository. Nothing outside of them is ever read, whatever a
// catalog refers to.
type Finder struct {
	Root string

	open sync.Once
	root *os.Root
	// paths lists the files of the project relative to Root, and files
	// holds the ones read so far; nil stands for a file that is no text.
	paths []string
	files map[string]*file

	readAll sync.Once
	all     []*file
}

type file struct {
	path  string
	text  string
	lines []string
	// generated files, such as a list of every message, say nothing about
	// how a message is used.
	generated bool
}

// Usage is the result of looking a message up.
type Usage struct {
	Snippets []Snippet
	// Total counts the places that use the message, including those that
	// the limit left out of Snippets.
	Total int
}

// Snippet is a run of lines from one file.
type Snippet struct {
	File      string `json:"file"`
	Generated bool   `json:"generated,omitempty"`
	// Loose snippets hold the text inside a longer one and may be unrelated.
	Loose bool `json:"loose,omitempty"`
	// Start is the number of the first line, and Hits are the numbers of
	// the lines that use the message.
	Start int      `json:"start"`
	Hits  []int    `json:"hits"`
	Lines []string `json:"lines"`
}

type hit struct {
	file *file
	line int
	// loose hits hold the text inside a longer one and may be unrelated.
	loose bool
}

// Query describes the message to look up.
type Query struct {
	MsgID   string
	Msgctxt string
	// OtherContexts are the contexts of the other messages that have the
	// same msgid. A use that names one of them belongs to that message.
	OtherContexts []string
	// Locations are the "path:line" places that the catalog records for
	// the message, with paths relative to Root.
	Locations []string
}

// Find looks up the places that use a message and returns up to limit of
// them, each with context lines of code above and below.
func (f *Finder) Find(q Query, context, limit int) Usage {
	context, limit = max(context, 0), max(limit, 0)
	hits := withContext(f.hits(q), q)
	usage := Usage{Total: len(hits)}

	for _, h := range hits[:min(limit, len(hits))] {
		start := max(h.line-context, 1)
		end := min(h.line+context, len(h.file.lines))

		// A hit close to the previous one extends its snippet.
		from := start
		if n := len(usage.Snippets); n > 0 && usage.Snippets[n-1].File == h.file.path &&
			start <= usage.Snippets[n-1].Start+len(usage.Snippets[n-1].Lines) {
			from = usage.Snippets[n-1].Start + len(usage.Snippets[n-1].Lines)
		} else {
			usage.Snippets = append(usage.Snippets, Snippet{
				File: h.file.path, Generated: h.file.generated, Loose: h.loose, Start: start,
			})
		}
		snippet := &usage.Snippets[len(usage.Snippets)-1]
		for i := from; i <= end; i++ {
			snippet.Lines = append(snippet.Lines, clip(h.file.lines[i-1]))
		}
		snippet.Hits = append(snippet.Hits, h.line)
	}
	return usage
}

// hits finds the lines that use a message. The files its locations name are
// trusted over the rest of the code, but not their line numbers, which go
// stale as soon as the code above them changes: the text is looked for
// first, and a line number only counts when the text is nowhere in the file.
func (f *Finder) hits(q Query) []hit {
	f.open.Do(f.list)
	needles := spellings(q.MsgID)

	var named []*file
	recorded := map[*file][]int{}
	for _, location := range q.Locations {
		path, line := location, 0
		if i := strings.LastIndex(location, ":"); i >= 0 {
			if n, err := strconv.Atoi(location[i+1:]); err == nil {
				path, line = location[:i], n
			}
		}
		source := f.file(filepath.Clean(filepath.FromSlash(path)))
		if source == nil {
			continue
		}
		if !slices.Contains(named, source) {
			named = append(named, source)
		}
		if line >= 1 && line <= len(source.lines) {
			recorded[source] = append(recorded[source], line)
		}
	}

	hits := uses(named, needles)
	if len(hits) == 0 {
		for _, source := range named {
			hits = appendHits(hits, source, sortedUnique(recorded[source]), false)
		}
	}
	if len(hits) > 0 {
		return hits
	}
	return uses(f.everyFile(), needles)
}

// uses returns the best matches there are in files: the text as a whole
// string in hand-written code, else as a whole string in a generated file,
// else inside a longer text.
func uses(files []*file, needles []string) []hit {
	var written, generated, loose []hit
	for _, source := range files {
		whole, inside := occurrences(source.text, needles)
		if source.generated {
			generated = appendHits(generated, source, whole, false)
			continue
		}
		written = appendHits(written, source, whole, false)
		loose = appendHits(loose, source, inside, true)
	}
	for _, hits := range [][]hit{written, generated} {
		if len(hits) > 0 {
			return hits
		}
	}
	return loose
}

func appendHits(hits []hit, source *file, lines []int, loose bool) []hit {
	for _, line := range lines {
		hits = append(hits, hit{file: source, line: line, loose: loose})
	}
	return hits
}

// withContext tells apart the uses of messages that share a msgid. A use of
// a message with a context names that context next to the text, as in
// pgettext("menu", "Open"), so such uses are kept for the message with that
// context and dropped for the others.
func withContext(hits []hit, q Query) []hit {
	if q.Msgctxt != "" {
		var named []hit
		for _, h := range hits {
			if h.names(q.Msgctxt) {
				named = append(named, h)
			}
		}
		if len(named) > 0 {
			return named
		}
		return hits
	}
	return slices.DeleteFunc(hits, func(h hit) bool {
		return slices.ContainsFunc(q.OtherContexts, h.names)
	})
}

// names reports whether the code around the hit spells out msgctxt as a
// string of its own.
func (h hit) names(msgctxt string) bool {
	whole, _ := occurrences(h.file.text, spellings(msgctxt))
	return slices.ContainsFunc(whole, func(line int) bool {
		return line >= h.line-2 && line <= h.line+1
	})
}

// occurrences returns the numbers of the lines that hold one of the needles:
// as a whole string literal or as the whole content of a tag, and inside a
// longer text.
func occurrences(text string, needles []string) (whole, inside []int) {
	for _, needle := range needles {
		// An empty text is everywhere and says nothing.
		if needle == "" {
			continue
		}
		line, counted := 1, 0
		for offset := 0; ; {
			i := strings.Index(text[offset:], needle)
			if i < 0 {
				break
			}
			start, end := offset+i, offset+i+len(needle)
			offset = end
			line += strings.Count(text[counted:start], "\n")
			counted = start

			before, _ := utf8.DecodeLastRuneInString(text[:start])
			after, _ := utf8.DecodeRuneInString(text[end:])
			isQuoted := before == after && strings.ContainsRune("'\"`", before)
			isTagContent := strings.HasSuffix(strings.TrimSpace(text[:start]), ">") &&
				strings.HasPrefix(strings.TrimSpace(text[end:]), "<")
			switch {
			case isQuoted || isTagContent:
				whole = append(whole, line)
			case !isWordRune(before) && !isWordRune(after):
				inside = append(inside, line)
			}
		}
	}
	return sortedUnique(whole), sortedUnique(inside)
}

func sortedUnique(lines []int) []int {
	slices.Sort(lines)
	return slices.Compact(lines)
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// spellings lists the ways a text can be written in code: as it is, and
// escaped for a single-quoted or a double-quoted string.
func spellings(text string) []string {
	list := []string{text}
	for _, quote := range []string{`'`, `"`} {
		escaped := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\t", `\t`, quote, `\`+quote).Replace(text)
		if !slices.Contains(list, escaped) {
			list = append(list, escaped)
		}
	}
	return list
}

func clip(line string) string {
	line = strings.TrimRight(line, "\r")
	if len(line) <= maxLineLength {
		return line
	}
	cut := maxLineLength
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut] + "…"
}

// list finds out which files the project has.
func (f *Finder) list() {
	root, err := os.OpenRoot(f.Root)
	if err != nil {
		return
	}
	f.root = root
	f.files = map[string]*file{}
	f.paths = gitFiles(f.Root)
	if f.paths == nil {
		f.paths = walkFiles(f.Root)
	}
}

// file returns a file of the project by its path relative to Root, or nil
// when the project has no such text file.
func (f *Finder) file(path string) *file {
	if !slices.Contains(f.paths, path) {
		return nil
	}
	source, isRead := f.files[path]
	if !isRead {
		source = f.read(path)
		f.files[path] = source
	}
	return source
}

// everyFile reads all files of the project.
func (f *Finder) everyFile() []*file {
	f.readAll.Do(func() {
		read := make([]*file, len(f.paths))
		var wg sync.WaitGroup
		slots := make(chan struct{}, 16)
		for i, path := range f.paths {
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				read[i] = f.read(path)
			}()
		}
		wg.Wait()

		for i, path := range f.paths {
			f.files[path] = read[i]
			if read[i] != nil {
				f.all = append(f.all, read[i])
			}
		}
	})
	return f.all
}

// skippedExtensions are catalogs themselves and files that hold no code.
var skippedExtensions = []string{".po", ".pot", ".mo", ".map", ".lock", ".svg", ".sum"}

// read loads a text file of the project. It is opened through the root, so
// that neither the path nor a symbolic link can lead out of the project.
func (f *Finder) read(path string) *file {
	if slices.Contains(skippedExtensions, filepath.Ext(path)) {
		return nil
	}
	handle, err := f.root.Open(path)
	if err != nil {
		return nil
	}
	defer handle.Close()
	if info, err := handle.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxFileSize {
		return nil
	}
	data, err := io.ReadAll(handle)
	if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return nil
	}
	text := string(data)
	return &file{
		path:      filepath.Join(f.Root, path),
		text:      text,
		lines:     strings.Split(text, "\n"),
		generated: isGenerated(text),
	}
}

// isGenerated recognises the notice that generators put at the top of a file.
func isGenerated(text string) bool {
	head := text[:min(len(text), 400)]
	for _, mark := range []string{"DO NOT EDIT", "auto-generated", "autogenerated", "@generated"} {
		if strings.Contains(head, mark) {
			return true
		}
	}
	return false
}

// gitFiles lists the files of the repository at root that git does not
// ignore, or returns nil when root is no repository.
func gitFiles(root string) []string {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil
	}
	var paths []string
	for path := range strings.SplitSeq(strings.TrimRight(string(out), "\x00"), "\x00") {
		paths = append(paths, filepath.FromSlash(path))
	}
	return paths
}

var skippedDirs = []string{".git", "node_modules", "vendor", "dist", "build", "target", "coverage"}

func walkFiles(root string) []string {
	var paths []string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if slices.Contains(skippedDirs, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			paths = append(paths, rel)
		}
		return nil
	})
	return paths
}
