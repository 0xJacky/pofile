package catalog

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// pageWidth is the line width GNU gettext wraps PO files to.
const pageWidth = 79

// renderTranslation formats the msgstr lines of a message. A message that
// is not plural has exactly one msgstr.
func renderTranslation(plural bool, msgstr []string) []string {
	if !plural {
		return renderField("msgstr", msgstr[0])
	}
	var lines []string
	for i, form := range msgstr {
		lines = append(lines, renderField(fmt.Sprintf("msgstr[%d]", i), form)...)
	}
	return lines
}

// renderField formats one keyword and its string the way GNU gettext does: on
// one line when it fits and holds no line break, otherwise as an empty string
// followed by the wrapped text.
func renderField(keyword, value string) []string {
	paragraphs := strings.SplitAfter(value, "\n")
	if paragraphs[len(paragraphs)-1] == "" {
		paragraphs = paragraphs[:len(paragraphs)-1]
	}

	single := keyword + ` "` + escape(value) + `"`
	if len(paragraphs) <= 1 && uniseg.StringWidth(single) <= pageWidth {
		return []string{single}
	}

	lines := []string{keyword + ` ""`}
	for _, paragraph := range paragraphs {
		for _, text := range wrap(escape(paragraph), pageWidth-2) {
			lines = append(lines, `"`+text+`"`)
		}
	}
	return lines
}

// wrap splits escaped text into lines of at most width columns, breaking
// only where Unicode allows a line break and never inside an escape.
func wrap(text string, width int) []string {
	var lines []string
	line, lineWidth := "", 0
	for _, segment := range segments(text) {
		segmentWidth := uniseg.StringWidth(segment)
		if line != "" && lineWidth+segmentWidth > width {
			lines = append(lines, line)
			line, lineWidth = "", 0
		}
		line += segment
		lineWidth += segmentWidth
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// segments cuts text at every position where gettext may break a line. That
// is where Unicode allows a break, with the exceptions of mayBreak.
func segments(text string) []string {
	var result []string
	done, pending := "", ""
	state := -1
	for text != "" {
		var segment string
		segment, text, _, state = uniseg.FirstLineSegmentInString(text, state)
		pending += segment
		if text != "" && !mayBreak(done+pending, text) {
			continue
		}
		result = append(result, pending)
		done += pending
		pending = ""
	}
	return result
}

// mayBreak reports whether a line may end between before and after. Gettext
// follows a newer Unicode line breaking algorithm than uniseg, so a few
// breaks that uniseg offers are refused here: inside an escape, before the
// line break that ends the text, after a hyphen that starts a word (as in
// "nginx -V", rule LB20a) and between punctuation and the digit it
// introduces (as in "proxy_cache:10m", rule LB25).
func mayBreak(before, after string) bool {
	backslashes := len(before) - len(strings.TrimRight(before, `\`))
	if backslashes%2 == 1 || after == `\n` {
		return false
	}

	next, _ := utf8.DecodeRuneInString(after)
	for _, hyphen := range []string{"-", "\u2010"} {
		word, isHyphen := strings.CutSuffix(before, hyphen)
		startsWord := word == "" || strings.HasSuffix(word, " ") || strings.HasSuffix(word, "\u00a0")
		if isHyphen && startsWord && isAlphabetic(next) {
			return false
		}
	}
	return !(strings.ContainsRune(",.:;", rune(before[len(before)-1])) && next >= '0' && next <= '9')
}

// isAlphabetic reports whether r is a letter of an alphabet. Ideographs and
// syllables, which are wide, may start a line of their own.
func isAlphabetic(r rune) bool {
	return unicode.IsLetter(r) && uniseg.StringWidth(string(r)) == 1
}

var escaper = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
	"\n", `\n`,
	"\t", `\t`,
	"\r", `\r`,
	"\a", `\a`,
	"\b", `\b`,
	"\f", `\f`,
	"\v", `\v`,
)

func escape(s string) string { return escaper.Replace(s) }
