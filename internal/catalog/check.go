package catalog

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Problem is something wrong with a translation. A warning is worth a look
// but may be intended.
type Problem struct {
	Kind    string
	Message string
	Warning bool
}

// placeholderPattern matches what a program fills in at run time: "%{name}",
// "{name}", "{0}" and printf verbs such as "%s" or "%1$d". "%%" is matched so
// that it is not read as the start of a verb.
var placeholderPattern = regexp.MustCompile(
	`%%|%\{[^}]*\}|\{\w[\w.]*\}|%(?:\d+\$|\[\d+\])?[-+#0]*\d*(?:\.\d+)?(?:hh|h|ll|l|z)?[sdiuvqfgexXoct]`)

// brokenPlaceholderPattern matches a "%{name}" whose percent sign was replaced
// by a look-alike or separated from its brace.
var brokenPlaceholderPattern = regexp.MustCompile(`[％﹪٪]\{|%\s+\{`)

// Check reports what is wrong with msgstr as a translation of e, in a catalog
// that declares nplurals plural forms (0 when it declares none).
func Check(e *Entry, msgstr []string, nplurals int) []Problem {
	var problems []Problem
	report := func(kind, format string, args ...any) {
		problems = append(problems, Problem{Kind: kind, Message: fmt.Sprintf(format, args...)})
	}

	// A catalog without a Plural-Forms header does not say how many forms a
	// plural message takes.
	want := 1
	if e.IsPlural() {
		want = nplurals
	}
	if want > 0 && len(msgstr) != want {
		report("plural", "expected %d msgstr, got %d", want, len(msgstr))
	}
	empty := 0
	for _, form := range msgstr {
		if form == "" {
			empty++
		}
	}
	if empty > 0 && empty < len(msgstr) {
		report("plural", "%d of %d plural forms are empty", empty, len(msgstr))
	}

	source := placeholders(e.MsgID + " " + e.MsgIDPlural)
	for _, form := range msgstr {
		if form == "" {
			continue
		}
		used := placeholders(form)
		if unknown := without(used, source); len(unknown) > 0 {
			report("placeholder", "%s not in the source text (it has: %s)", strings.Join(unknown, " "), cmp.Or(strings.Join(source, " "), "none"))
		}
		// A plural form may leave out the count, so only a message without
		// plural forms has to use every placeholder.
		if missing := without(source, used); len(missing) > 0 && !e.IsPlural() {
			report("placeholder", "%s missing from the translation", strings.Join(missing, " "))
		}
		if broken := brokenPlaceholderPattern.FindString(form); broken != "" && strings.Contains(form, "{") {
			report("placeholder", "malformed placeholder %q", broken)
		}

		if strings.HasPrefix(e.MsgID, "\n") != strings.HasPrefix(form, "\n") {
			report("newline", "source and translation must both start with a line break, or neither")
		}
		if strings.HasSuffix(e.MsgID, "\n") != strings.HasSuffix(form, "\n") {
			report("newline", "source and translation must both end with a line break, or neither")
		}
		if edgeSpace(e.MsgID) != edgeSpace(form) {
			problems = append(problems, Problem{
				Kind:    "whitespace",
				Message: "leading or trailing space differs from the source text",
				Warning: true,
			})
		}
	}
	return problems
}

func placeholders(s string) []string {
	// Most texts have none, and the pattern is slow to say so.
	if !strings.ContainsAny(s, "%{") {
		return nil
	}
	var found []string
	for _, match := range placeholderPattern.FindAllString(s, -1) {
		if match != "%%" && !slices.Contains(found, match) {
			found = append(found, match)
		}
	}
	return found
}

func without(a, b []string) []string {
	var rest []string
	for _, s := range a {
		if !slices.Contains(b, s) {
			rest = append(rest, s)
		}
	}
	return rest
}

// edgeSpace tells whether s starts and whether it ends with a space.
func edgeSpace(s string) [2]bool {
	return [2]bool{strings.HasPrefix(s, " "), strings.HasSuffix(s, " ")}
}
