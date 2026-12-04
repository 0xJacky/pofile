package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sample = `# Translators of the sample.
msgid ""
msgstr ""
"Language: de\n"
"Plural-Forms: nplurals=2; plural=n != 1;\n"

#. Shown on the save button.
#: src/App.vue:12 src/Menu.vue:7
#, fuzzy, c-format
#| msgid "Store"
msgid "Save"
msgstr "Sichern"

msgctxt "menu"
msgid "Open"
msgstr ""

# A note by a translator.
msgid "%{count} file"
msgid_plural "%{count} files"
msgstr[0] "%{count} Datei"
msgstr[1] "%{count} Dateien"
msgid "No blank line above"
msgstr "Keine Leerzeile darüber"

msgid ""
"A text that is split "
"over \"two\" lines\n"
msgstr ""

# An obsolete entry and its comment stay where they are.
#~ msgid "Gone"
#~ msgstr "Weg"
`

func TestParseReadsEntries(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)
	require.Len(t, f.Entries, 5)
	assert.Equal(t, "de", f.Lang())
	assert.Equal(t, 2, f.NPlurals())

	save := f.Entries[0]
	assert.Equal(t, "Save", save.MsgID)
	assert.Equal(t, []string{"Sichern"}, save.MsgStr)
	assert.Equal(t, []string{"fuzzy", "c-format"}, save.Flags)
	assert.Equal(t, []string{"Shown on the save button."}, save.Extracted)
	assert.Equal(t, []string{"src/App.vue:12 src/Menu.vue:7"}, save.References)
	assert.Equal(t, Fuzzy, save.Status())

	open := f.Entries[1]
	assert.Equal(t, "menu", open.Msgctxt)
	assert.Equal(t, Untranslated, open.Status())
	assert.Equal(t, MessageID("menu", "Open"), open.ID())
	assert.NotEqual(t, MessageID("", "Open"), open.ID())

	files := f.Entries[2]
	assert.Equal(t, "%{count} files", files.MsgIDPlural)
	assert.Equal(t, []string{"%{count} Datei", "%{count} Dateien"}, files.MsgStr)
	assert.Equal(t, []string{"A note by a translator."}, files.Comments)
	assert.Equal(t, Translated, files.Status())

	assert.Equal(t, "No blank line above", f.Entries[3].MsgID)
	assert.Equal(t, "A text that is split over \"two\" lines\n", f.Entries[4].MsgID)
}

// Ids end up in scripts and notes, so they must not change between versions.
func TestMessageIDIsStable(t *testing.T) {
	assert.Equal(t, "efc007a393f66cdb14d57d385822a3d9e36ef873", MessageID("", "Save"))
	assert.Equal(t, "550b2234", MessageID("menu", "Open")[:8])
}

func TestParseKeepsEveryLine(t *testing.T) {
	inputs := map[string]string{
		"sample":              sample,
		"CRLF line endings":   strings.ReplaceAll(sample, "\n", "\r\n"),
		"no trailing newline": strings.TrimSuffix(sample, "\n"),
		"no header":           "msgid \"a\"\nmsgstr \"b\"\n",
		"empty":               "",
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			f, err := Parse(input)
			require.NoError(t, err)
			assert.Equal(t, input, string(f.Bytes()))
		})
	}
}

func TestParseRejectsBrokenCatalogs(t *testing.T) {
	inputs := map[string]string{
		"line 1: string \"text\" does not continue a msgid or msgstr": "\"text\"\n",
		"line 2: msgstr: expected a quoted string, got oops":          "msgid \"a\"\nmsgstr oops\n",
		"line 1: unexpected msgstr":                                   "msgstr \"a\"\n",
		"line 2: msgctxt without a msgid":                             "msgctxt \"a\"\n\n",
		"line 1: msgid: unescaped quote in \"a\\\"b\"":                "msgid \"a\"b\"\n",
	}
	for want, input := range inputs {
		_, err := Parse(input)
		assert.EqualError(t, err, want)
	}
}

func TestLangFallsBackToThePath(t *testing.T) {
	f, err := Parse("msgid \"a\"\nmsgstr \"\"\n")
	require.NoError(t, err)

	f.Path = "locale/zh_CN/LC_MESSAGES/app.po"
	assert.Equal(t, "zh_CN", f.Lang())
	f.Path = "language/pt_PT.po"
	assert.Equal(t, "pt_PT", f.Lang())
	assert.Equal(t, 0, f.NPlurals())
}

func TestSetTranslationRewritesOnlyTheMessage(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)

	f.SetTranslation(f.Entries[1], []string{"Öffnen"}, false)
	f.SetTranslation(f.Entries[2], []string{"eine Datei", "%{count} \"Dateien\"\n"}, false)

	want := strings.NewReplacer(
		"msgid \"Open\"\nmsgstr \"\"", "msgid \"Open\"\nmsgstr \"Öffnen\"",
		"msgstr[0] \"%{count} Datei\"\nmsgstr[1] \"%{count} Dateien\"",
		"msgstr[0] \"eine Datei\"\nmsgstr[1] \"%{count} \\\"Dateien\\\"\\n\"",
	).Replace(sample)
	assert.Equal(t, want, string(f.Bytes()))
	assert.Equal(t, Translated, f.Entries[1].Status())
}

func TestSetTranslationWrapsLongText(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)

	long := "Ein Text, der mit seinem Schlüsselwort nicht mehr in eine Zeile von 79 Spalten passt.\n"
	f.SetTranslation(f.Entries[4], []string{long}, false)

	assert.Contains(t, string(f.Bytes()), `"over \"two\" lines\n"
msgstr ""
"Ein Text, der mit seinem Schlüsselwort nicht mehr in eine Zeile von 79 "
"Spalten passt.\n"
`)

	again, err := Parse(string(f.Bytes()))
	require.NoError(t, err)
	assert.Equal(t, []string{long}, again.Entries[4].MsgStr)
}

func TestSetTranslationUpdatesTheFuzzyFlag(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)
	save, open := f.Entries[0], f.Entries[1]

	// Clearing the flag drops the previous msgid along with it.
	f.SetTranslation(save, []string{"Speichern"}, false)
	f.SetTranslation(open, []string{"Öffnen"}, true)

	text := string(f.Bytes())
	assert.Contains(t, text, "#: src/App.vue:12 src/Menu.vue:7\n#, c-format\nmsgid \"Save\"\nmsgstr \"Speichern\"\n")
	assert.Contains(t, text, "\n#, fuzzy\nmsgctxt \"menu\"\nmsgid \"Open\"\nmsgstr \"Öffnen\"\n")
	assert.Equal(t, Translated, save.Status())
	assert.Equal(t, Fuzzy, open.Status())
}

func TestSetTranslationKeepsCRLF(t *testing.T) {
	f, err := Parse(strings.ReplaceAll(sample, "\n", "\r\n"))
	require.NoError(t, err)

	f.SetTranslation(f.Entries[1], []string{"Öffnen"}, true)

	text := string(f.Bytes())
	assert.Contains(t, text, "#, fuzzy\r\nmsgctxt \"menu\"\r\nmsgid \"Open\"\r\nmsgstr \"Öffnen\"\r\n")
	assert.NotContains(t, strings.ReplaceAll(text, "\r\n", ""), "\n")
}

func TestSaveWritesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "de.po")
	require.NoError(t, os.WriteFile(path, []byte(sample), 0o600))

	f, err := Load(path)
	require.NoError(t, err)
	f.SetTranslation(f.Entries[1], []string{"Öffnen"}, false)
	require.NoError(t, f.Save())

	saved, err := Load(path)
	require.NoError(t, err)
	assert.Equal(t, []string{"Öffnen"}, saved.Entries[1].MsgStr)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*.tmp"))
	require.NoError(t, err)
	assert.Empty(t, leftovers)
}

// The catalogs this package writes should look like the ones GNU gettext
// writes, so that other tools do not reformat them.
func TestRenderMatchesMsgcat(t *testing.T) {
	f, err := Load("testdata/msgcat.po")
	require.NoError(t, err)
	require.NotEmpty(t, f.Entries)

	for _, e := range f.Entries {
		var key []string
		if e.Msgctxt != "" {
			key = append(key, renderField("msgctxt", e.Msgctxt)...)
		}
		key = append(key, renderField("msgid", e.MsgID)...)
		if e.IsPlural() {
			key = append(key, renderField("msgid_plural", e.MsgIDPlural)...)
		}
		assert.Equal(t, e.key, key, e.MsgID)
		assert.Equal(t, e.tail, renderTranslation(e.IsPlural(), e.MsgStr), e.MsgID)
	}
}

func TestParseDecodesEscapes(t *testing.T) {
	f, err := Parse(`msgid "tab\there \"quoted\" back\\slash \a\b\f\v\r \101\x42\x4a\60 \q"` + "\nmsgstr \"\"\n")
	require.NoError(t, err)
	assert.Equal(t, "tab\there \"quoted\" back\\slash \a\b\f\v\r ABJ0 q", f.Entries[0].MsgID)
}

func TestSetTranslationEscapesWhatItWrites(t *testing.T) {
	texts := []string{
		`C:\new\table`,
		`say "hi"`,
		"tab\there",
		"bell\a back\b feed\f vertical\v return\r",
		"\nfirst\n\nlast\n",
		`ends with a backslash \`,
		strings.Repeat(`\"`, 60),
	}
	for _, text := range texts {
		f, err := Parse(sample)
		require.NoError(t, err)

		f.SetTranslation(f.Entries[1], []string{text}, false)

		again, err := Parse(string(f.Bytes()))
		require.NoError(t, err, text)
		assert.Equal(t, []string{text}, again.Entries[1].MsgStr)
	}
}

func TestParseSkipsWhatIsNoMessage(t *testing.T) {
	input := "\ufeffmsgid \"\"\nmsgstr \"Language: de\\n\"\n\ndomain \"other\"\n\n" +
		"msgid \"a\"\nmsgstr \"b\"\n\n" +
		// A second header is kept as it is, but it does not count.
		"msgid \"\"\nmsgstr \"Language: fr\\n\"\n\n" +
		"# A comment that no message follows.\n"

	f, err := Parse(input)

	require.NoError(t, err)
	assert.Equal(t, input, string(f.Bytes()))
	assert.Equal(t, "de", f.Lang())
	require.Len(t, f.Entries, 1)
	assert.Equal(t, "a", f.Entries[0].MsgID)
}

func TestParseAcceptsAMessageWithoutMsgstr(t *testing.T) {
	f, err := Parse("msgid \"a\"\n\nmsgid \"b\"\nmsgstr \"c\"\n")
	require.NoError(t, err)
	require.Len(t, f.Entries, 2)
	assert.Empty(t, f.Entries[0].MsgStr)
	assert.Equal(t, Untranslated, f.Entries[0].Status())

	f.SetTranslation(f.Entries[0], []string{"x"}, false)
	assert.Equal(t, "msgid \"a\"\nmsgstr \"x\"\n\nmsgid \"b\"\nmsgstr \"c\"\n", string(f.Bytes()))
}

func TestParseRejectsBrokenEscapes(t *testing.T) {
	inputs := map[string]string{
		`line 1: msgid: bad escape in "\\xzz"`:          `msgid "\xzz"`,
		`line 1: msgid: unfinished escape in "a\\"`:     `msgid "a\"`,
		`line 1: unexpected msgid_plural`:               `msgid_plural "a"`,
		`line 1: msgid: expected a quoted string, got `: `msgid`,
	}
	for want, input := range inputs {
		_, err := Parse(input)
		assert.EqualError(t, err, want)
	}
}

func TestHeaderField(t *testing.T) {
	header := "Project-Id-Version: app 1.0\nLanguage: de\nX-Empty:\nPlural-Forms: nplurals=3; plural=n%10;\n"

	value, ok := HeaderField(header, "Language")
	assert.True(t, ok)
	assert.Equal(t, "de", value)

	value, ok = HeaderField(header, "X-Empty")
	assert.True(t, ok)
	assert.Empty(t, value)

	// A key is a whole field name, not a part of one.
	_, ok = HeaderField(header, "Version")
	assert.False(t, ok)
}

func TestLoadNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(filepath.Join(dir, "missing.po"))
	assert.ErrorIs(t, err, os.ErrNotExist)

	path := filepath.Join(dir, "broken.po")
	require.NoError(t, os.WriteFile(path, []byte("msgid \"a\"\nmsgstr b\n"), 0o644))
	_, err = Load(path)
	assert.EqualError(t, err, path+": line 2: msgstr: expected a quoted string, got b")
}

func TestSaveFailsWhenTheDirectoryIsGone(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)
	f.Path = filepath.Join(t.TempDir(), "gone", "de.po")
	assert.Error(t, f.Save())
}

func TestSetTranslationLeavesAnUnchangedMessageAlone(t *testing.T) {
	// The msgstr is longer than gettext would leave on one line.
	long := strings.Repeat("lang ", 20) + "Text"
	input := "msgid \"a\"\nmsgstr \"" + long + "\"\n"
	f, err := Parse(input)
	require.NoError(t, err)

	changed, err := f.SetTranslation(f.Entries[0], []string{long}, false)

	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, input, string(f.Bytes()))
}

func TestSetTranslationRemovesATranslation(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)
	save, files := f.Entries[0], f.Entries[2]

	// One empty string stands for every plural form.
	changed, err := f.SetTranslation(files, []string{""}, false)
	require.NoError(t, err)
	assert.True(t, changed)
	changed, err = f.SetTranslation(save, nil, false)
	require.NoError(t, err)
	assert.True(t, changed)

	text := string(f.Bytes())
	assert.Contains(t, text, "msgid_plural \"%{count} files\"\nmsgstr[0] \"\"\nmsgstr[1] \"\"\n")
	assert.Contains(t, text, "msgid \"Save\"\nmsgstr \"\"\n")
	assert.Equal(t, Untranslated, files.Status())
	assert.True(t, Blank(save.MsgStr))
}

func TestSetTranslationRejectsPluralFormsForASingleMessage(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)

	changed, err := f.SetTranslation(f.Entries[1], []string{"eins", "viele"}, false)

	assert.EqualError(t, err, "the message has no plural forms, but 2 msgstr were given")
	assert.False(t, changed)
	assert.Equal(t, sample, string(f.Bytes()))
}

func TestSetTranslationFindsIndentedFlags(t *testing.T) {
	f, err := Parse("  #, fuzzy, c-format\n  #| msgid \"b\"\nmsgid \"a\"\nmsgstr \"x\"\n")
	require.NoError(t, err)

	_, err = f.SetTranslation(f.Entries[0], []string{"y"}, false)

	require.NoError(t, err)
	assert.Equal(t, "#, c-format\nmsgid \"a\"\nmsgstr \"y\"\n", string(f.Bytes()))
}

func TestCount(t *testing.T) {
	f, err := Parse(sample)
	require.NoError(t, err)
	assert.Equal(t, map[Status]int{Fuzzy: 1, Untranslated: 2, Translated: 2}, f.Count())
}

func TestLocations(t *testing.T) {
	f, err := Parse("#: src/a.vue:1 src/b.vue:2,\n#: src/c.vue:3\nmsgid \"a\"\nmsgstr \"\"\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"src/a.vue:1", "src/b.vue:2", "src/c.vue:3"}, f.Entries[0].Locations())
}

func TestSaveWritesThroughASymbolicLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "shared.po")
	link := filepath.Join(dir, "de.po")
	require.NoError(t, os.WriteFile(target, []byte(sample), 0o644))
	require.NoError(t, os.Symlink("shared.po", link))

	f, err := Load(link)
	require.NoError(t, err)
	_, err = f.SetTranslation(f.Entries[1], []string{"Öffnen"}, false)
	require.NoError(t, err)
	require.NoError(t, f.Save())

	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)
	saved, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Contains(t, string(saved), "msgstr \"Öffnen\"")
}
