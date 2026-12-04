// Package source finds where a message is used in the code of a project, so
// that a translator can read it in context.
package source

import (
	"bytes"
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

// Finder locates messages in the files under Root.
type Finder struct {
	Root string

	load  sync.Once
	files []file
}

type file struct {
	path string
	text string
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
	File      string
	Generated bool
	// Loose snippets hold the text inside a longer one and may be unrelated.
	Loose bool
	// Start is the number of the first line, and Hits are the numbers of
	// the lines that use the message.
	Start int
	Lines []string
	Hits  []int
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
	// References are the "#:" lines of the message, each holding one or more
	// "path:line" locations.
	References []string
}

// Find looks up the places that use a message and returns up to limit of
// them, each with context lines of code above and below. The references of
// the message are trusted when they resolve to a file; otherwise the code is
// searched for the text.
func (f *Finder) Find(q Query, context, limit int) Usage {
	hits := f.fromReferences(q)
	if len(hits) == 0 {
		hits = f.search(q.MsgID)
	}
	hits = withContext(hits, q)
	usage := Usage{Total: len(hits)}
	hits = hits[:min(limit, len(hits))]

	for _, h := range hits {
		lines := h.file.lines()
		start := max(h.line-context, 1)
		end := min(h.line+context, len(lines))

		// A hit close to the previous one extends its snippet.
		if n := len(usage.Snippets); n > 0 {
			last := &usage.Snippets[n-1]
			lastEnd := last.Start + len(last.Lines) - 1
			if last.File == h.file.path && start <= lastEnd+1 {
				for i := lastEnd + 1; i <= end; i++ {
					last.Lines = append(last.Lines, clip(lines[i-1]))
				}
				last.Hits = append(last.Hits, h.line)
				continue
			}
		}

		snippet := Snippet{File: h.file.path, Generated: h.file.generated, Loose: h.loose, Start: start, Hits: []int{h.line}}
		for i := start; i <= end; i++ {
			snippet.Lines = append(snippet.Lines, clip(lines[i-1]))
		}
		usage.Snippets = append(usage.Snippets, snippet)
	}
	return usage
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

// names reports whether the code around the hit spells out msgctxt.
func (h hit) names(msgctxt string) bool {
	lines := h.file.lines()
	around := strings.Join(lines[max(h.line-3, 0):min(h.line+2, len(lines))], "\n")
	return slices.ContainsFunc(needles(msgctxt), func(needle string) bool {
		return strings.Contains(around, needle)
	})
}

func (f *file) lines() []string { return strings.Split(f.text, "\n") }

// fromReferences resolves "path:line" references. A line number goes stale
// when the code above it changes, so the text is looked for in the file
// first and the number is only a fallback.
func (f *Finder) fromReferences(q Query) []hit {
	var hits []hit
	for _, reference := range strings.Fields(strings.Join(q.References, " ")) {
		path, line := reference, 0
		if i := strings.LastIndex(reference, ":"); i >= 0 {
			if n, err := strconv.Atoi(reference[i+1:]); err == nil {
				path, line = reference[:i], n
			}
		}
		source, ok := readFile(f.Root, path)
		if !ok {
			continue
		}
		found := occurrences(source, q.MsgID)
		lines := found.literal
		if len(lines) == 0 {
			lines = found.loose
		}
		if len(lines) == 0 && line >= 1 && line <= len(source.lines()) {
			lines = []int{line}
		}
		for _, n := range lines {
			isKnown := slices.ContainsFunc(hits, func(h hit) bool { return h.file.path == source.path && h.line == n })
			if !isKnown {
				hits = append(hits, hit{file: source, line: n})
			}
		}
	}
	return hits
}

// search scans every file for the text. Uses as a whole string literal win
// over other matches, and hand-written code wins over generated files.
func (f *Finder) search(msgid string) []hit {
	f.load.Do(func() { f.files = loadFiles(f.Root) })

	var literal, loose, generated []hit
	for i := range f.files {
		source := &f.files[i]
		found := occurrences(source, msgid)
		for _, line := range found.literal {
			if source.generated {
				generated = append(generated, hit{file: source, line: line})
			} else {
				literal = append(literal, hit{file: source, line: line})
			}
		}
		if !source.generated {
			for _, line := range found.loose {
				loose = append(loose, hit{file: source, line: line, loose: true})
			}
		}
	}
	switch {
	case len(literal) > 0:
		return literal
	case len(generated) > 0:
		return generated
	}
	return loose
}

type matches struct {
	// literal lines hold the text as a whole string literal or as the whole
	// content of a tag; loose lines hold it inside a longer text.
	literal, loose []int
}

func occurrences(source *file, msgid string) matches {
	var found matches
	for _, needle := range needles(msgid) {
		text := source.text
		for offset := 0; ; {
			i := strings.Index(text[offset:], needle)
			if i < 0 {
				break
			}
			start, end := offset+i, offset+i+len(needle)
			offset = end
			line := strings.Count(text[:start], "\n") + 1

			before, _ := utf8.DecodeLastRuneInString(text[:start])
			after, _ := utf8.DecodeRuneInString(text[end:])
			isQuoted := before == after && strings.ContainsRune("'\"`", before)
			isTagContent := strings.HasSuffix(strings.TrimSpace(text[:start]), ">") &&
				strings.HasPrefix(strings.TrimSpace(text[end:]), "<")
			switch {
			case isQuoted || isTagContent:
				if !slices.Contains(found.literal, line) {
					found.literal = append(found.literal, line)
				}
			case !isWordRune(before) && !isWordRune(after):
				if !slices.Contains(found.loose, line) {
					found.loose = append(found.loose, line)
				}
			}
		}
	}
	slices.Sort(found.literal)
	slices.Sort(found.loose)
	return found
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// needles lists the ways msgid can be spelled in code: as it is, and escaped
// for a single-quoted or a double-quoted string.
func needles(msgid string) []string {
	list := []string{msgid}
	for _, quote := range []string{`'`, `"`} {
		escaped := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\t", `\t`, quote, `\`+quote).Replace(msgid)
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

// loadFiles reads the text files of the project. Git lists them when the
// project is a repository, which leaves out everything it ignores.
func loadFiles(root string) []file {
	paths := gitFiles(root)
	if paths == nil {
		paths = walkFiles(root)
	}

	files := make([]file, len(paths))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 16)
	for i, path := range paths {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if source, ok := readFile(root, path); ok {
				files[i] = *source
			}
		}()
	}
	wg.Wait()
	return slices.DeleteFunc(files, func(f file) bool { return f.path == "" })
}

func gitFiles(root string) []string {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
}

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

var skippedDirs = []string{".git", "node_modules", "vendor", "dist", "build", "target", "coverage"}

// skippedExtensions are catalogs themselves and files that hold no code.
var skippedExtensions = []string{".po", ".pot", ".mo", ".map", ".lock", ".svg", ".sum"}

func readFile(root, path string) (*file, bool) {
	if slices.Contains(skippedExtensions, filepath.Ext(path)) {
		return nil, false
	}
	full := path
	if !filepath.IsAbs(path) {
		full = filepath.Join(root, path)
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileSize {
		return nil, false
	}
	data, err := os.ReadFile(full)
	if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return nil, false
	}
	text := string(data)
	return &file{path: full, text: text, generated: isGenerated(text)}, true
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
