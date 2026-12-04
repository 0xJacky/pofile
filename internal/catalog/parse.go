package catalog

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse reads a catalog in PO format.
func Parse(text string) (*File, error) {
	p := &parser{file: &File{}}
	if strings.Contains(text, "\r\n") {
		p.file.lineEnd = "\r"
	}

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if err := p.add(line); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	if err := p.flush(); err != nil {
		return nil, fmt.Errorf("line %d: %w", len(lines), err)
	}
	return p.file, nil
}

type parser struct {
	file *File
	// entry collects the lines of the message being read, and target is the
	// string that a continuation line extends.
	entry      *Entry
	target     *string
	seenHeader bool
	// hasID tells a message from comments that are still waiting for one.
	// An empty msgid is one too, so the entry cannot tell by itself.
	hasID bool
}

// hasStr reports whether the message being read has reached its msgstr.
func (p *parser) hasStr() bool { return p.entry != nil && len(p.entry.MsgStr) > 0 }

// view is the text of a line as the PO grammar sees it.
func view(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
}

// marker tells the kinds of comment apart: "#." is extracted from the code,
// "#:" holds references, "#," flags, "#|" the previous msgid and "# " is a
// note by a translator.
func marker(text string) string { return text[:min(2, len(text))] }

func (p *parser) add(line string) error {
	text := view(line)
	switch {
	case text == "", strings.HasPrefix(text, "#~"), strings.HasPrefix(text, "domain "):
		// Lines that belong to no message. Comments right above an obsolete
		// entry belong to it, so they are flushed as plain lines too.
		if err := p.flush(); err != nil {
			return err
		}
		p.raw(line)
	case strings.HasPrefix(text, "#"):
		if p.entry != nil && len(p.entry.key) > 0 {
			if err := p.flush(); err != nil {
				return err
			}
		}
		p.comment(line, text)
	case strings.HasPrefix(text, `"`):
		if p.target == nil {
			return fmt.Errorf("string %s does not continue a msgid or msgstr", text)
		}
		value, err := unquote(text)
		if err != nil {
			return err
		}
		*p.target += value
		p.keep(line)
	default:
		return p.keyword(line, text)
	}
	return nil
}

func (p *parser) keyword(line, text string) error {
	name, rest := text, ""
	if i := strings.IndexAny(text, " \t\""); i >= 0 {
		name, rest = text[:i], strings.TrimSpace(text[i:])
	}
	value, err := unquote(rest)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	// A message may follow another one without a blank line in between.
	isStr := name == "msgstr" || strings.HasPrefix(name, "msgstr[")
	startsMessage := name == "msgctxt" || name == "msgid"
	if (startsMessage && p.hasID) || (!isStr && p.hasStr()) {
		if err := p.flush(); err != nil {
			return err
		}
	}
	if p.entry == nil {
		p.entry = &Entry{}
	}
	e := p.entry

	switch {
	case name == "msgctxt":
		p.target = &e.Msgctxt
	case name == "msgid":
		p.target = &e.MsgID
		p.hasID = true
	case name == "msgid_plural" && p.hasID:
		p.target = &e.MsgIDPlural
	case isStr && p.hasID:
		e.MsgStr = append(e.MsgStr, "")
		p.target = &e.MsgStr[len(e.MsgStr)-1]
	default:
		return fmt.Errorf("unexpected %s", name)
	}
	*p.target = value
	p.keep(line)
	return nil
}

func (p *parser) comment(line, text string) {
	if p.entry == nil {
		p.entry = &Entry{}
	}
	e := p.entry
	body := strings.TrimSpace(strings.TrimPrefix(text, marker(text)))
	switch marker(text) {
	case "#.":
		e.Extracted = append(e.Extracted, body)
	case "#:":
		// Some extractors end the line with a comma when another follows.
		e.References = append(e.References, strings.TrimRight(body, ","))
	case "#,":
		for flag := range strings.SplitSeq(body, ",") {
			if flag = strings.TrimSpace(flag); flag != "" {
				e.Flags = append(e.Flags, flag)
			}
		}
	case "# ":
		e.Comments = append(e.Comments, body)
	}
	e.head = append(e.head, line)
}

// keep files a msgctxt, msgid or msgstr line under the part of the entry it
// belongs to.
func (p *parser) keep(line string) {
	if p.hasStr() {
		p.entry.tail = append(p.entry.tail, line)
	} else {
		p.entry.key = append(p.entry.key, line)
	}
}

func (p *parser) raw(line string) {
	f := p.file
	if n := len(f.chunks); n > 0 && f.chunks[n-1].entry == nil {
		f.chunks[n-1].raw = append(f.chunks[n-1].raw, line)
		return
	}
	f.chunks = append(f.chunks, chunk{raw: []string{line}})
}

// flush ends the message being read.
func (p *parser) flush() error {
	e := p.entry
	hasID := p.hasID
	p.entry, p.target, p.hasID = nil, nil, false
	if e == nil {
		return nil
	}
	if !hasID {
		if len(e.key) > 0 {
			return fmt.Errorf("msgctxt without a msgid")
		}
		// Comments that no message follows.
		for _, line := range e.head {
			p.raw(line)
		}
		return nil
	}

	f := p.file
	f.chunks = append(f.chunks, chunk{entry: e})
	if e.MsgID == "" && e.Msgctxt == "" {
		// The header entry. A repeated one is kept as it is and ignored.
		if !p.seenHeader {
			p.seenHeader = true
			f.Header = strings.Join(e.MsgStr, "")
		}
		return nil
	}
	f.Entries = append(f.Entries, e)
	return nil
}

// unquote decodes a double-quoted PO string.
func unquote(s string) (string, error) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", fmt.Errorf("expected a quoted string, got %s", s)
	}
	s = s[1 : len(s)-1]
	// Most strings hold nothing to decode.
	if !strings.ContainsAny(s, `\"`) {
		return s, nil
	}

	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			return "", fmt.Errorf("unescaped quote in %q", s)
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i == len(s) {
			return "", fmt.Errorf("unfinished escape in %q", s)
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case 'x':
			end := i + 1
			for end < len(s) && end < i+3 && isHex(s[end]) {
				end++
			}
			n, err := strconv.ParseUint(s[i+1:end], 16, 8)
			if err != nil {
				return "", fmt.Errorf("bad escape in %q", s)
			}
			b.WriteByte(byte(n))
			i = end - 1
		case '0', '1', '2', '3', '4', '5', '6', '7':
			end := i
			for end < len(s) && end < i+3 && s[end] >= '0' && s[end] <= '7' {
				end++
			}
			n, _ := strconv.ParseUint(s[i:end], 8, 16)
			b.WriteByte(byte(n))
			i = end - 1
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String(), nil
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
