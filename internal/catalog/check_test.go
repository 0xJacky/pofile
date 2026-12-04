package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheck(t *testing.T) {
	plain := &Entry{MsgID: "Hello %{name}, you have %d mails\n"}
	plural := &Entry{MsgID: "%{count} file", MsgIDPlural: "%{count} files"}

	tests := []struct {
		name     string
		entry    *Entry
		msgstr   []string
		nplurals int
		want     []string
	}{
		{name: "faithful", entry: plain, msgstr: []string{"Hallo %{name}, %d Mails\n"}},
		{name: "reordered placeholders", entry: plain, msgstr: []string{"%d Mails für %{name}\n"}},
		{
			name: "renamed placeholder", entry: plain, msgstr: []string{"Hallo %{nom}, %d Mails\n"},
			want: []string{
				"placeholder: %{nom} not in the source text (it has: %{name} %d)",
				"placeholder: %{name} missing from the translation",
			},
		},
		{
			name: "look-alike percent sign", entry: &Entry{MsgID: "Hi %{name}"}, msgstr: []string{"你好 ％{name}"},
			want: []string{
				"placeholder: {name} not in the source text (it has: %{name})",
				"placeholder: %{name} missing from the translation",
				`placeholder: malformed placeholder "％{"`,
			},
		},
		{
			name: "lost line break", entry: plain, msgstr: []string{"Hallo %{name}, %d Mails"},
			want: []string{"newline: source and translation must both end with a line break, or neither"},
		},
		{
			name: "percent sign in prose", entry: &Entry{MsgID: "100% done, 50%% off"}, msgstr: []string{"100% fertig, 50%% Rabatt"},
		},
		{
			name: "extra space", entry: &Entry{MsgID: "Name"}, msgstr: []string{"Name "},
			want: []string{"whitespace (warning): leading or trailing space differs from the source text"},
		},
		{name: "reordered arguments", entry: &Entry{MsgID: "%s of %s, %d%%"}, msgstr: []string{"%2$s von %1$s, %[3]d%%"}},
		{
			name: "verb of another kind", entry: &Entry{MsgID: "%s of %s"}, msgstr: []string{"%1$d von %2$s"},
			want: []string{"placeholder: %d not in the source text (it has: %s)"},
		},
		{name: "percent sign in a word", entry: &Entry{MsgID: "100% sure"}, msgstr: []string{"100%ig sicher"}},
		{
			name: "named placeholder in a text without any", entry: &Entry{MsgID: "100% sure"}, msgstr: []string{"{0}%ig sicher"},
			want: []string{"placeholder: {0} not in the source text (it has: none)"},
		},
		{name: "plural form without the count", entry: plural, msgstr: []string{"eine Datei", "%{count} Dateien"}, nplurals: 2},
		{
			name: "too few plural forms", entry: plural, msgstr: []string{"%{count} Datei"}, nplurals: 2,
			want: []string{"plural: expected 2 msgstr, got 1"},
		},
		{
			name: "half translated plural", entry: plural, msgstr: []string{"%{count} Datei", ""}, nplurals: 2,
			want: []string{"plural: 1 of 2 plural forms are empty"},
		},
		{name: "plural count unknown", entry: plural, msgstr: []string{"a", "b", "c"}},
		{
			name: "several msgstr for a single message", entry: &Entry{MsgID: "Name"}, msgstr: []string{"a", "b"},
			want: []string{"plural: expected 1 msgstr, got 2"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got []string
			for _, problem := range Check(test.entry, test.msgstr, test.nplurals) {
				kind := problem.Kind
				if problem.Warning {
					kind += " (warning)"
				}
				got = append(got, kind+": "+problem.Message)
			}
			assert.Equal(t, test.want, got)
		})
	}
}
