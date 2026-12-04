package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const dePO = `msgid ""
msgstr ""
"Language: de\n"
"Plural-Forms: nplurals=2; plural=n != 1;\n"

msgid "Save"
msgstr "Speichern"

msgid "Hello %{name}"
msgstr ""

msgctxt "menu"
msgid "Open"
msgstr ""

msgid "%{count} file"
msgid_plural "%{count} files"
msgstr[0] ""
msgstr[1] ""
`

const zhPO = `msgid ""
msgstr ""
"Language: zh_CN\n"
"Plural-Forms: nplurals=1; plural=0;\n"

msgid "Save"
msgstr "保存"

#, fuzzy
msgid "Hello %{name}"
msgstr "你好"

msgctxt "menu"
msgid "Open"
msgstr "打开"

msgid "%{count} file"
msgid_plural "%{count} files"
msgstr[0] "%{count} 个文件"
`

const appVue = `<template>
  <h1>{{ $gettext('Hello %{name}', { name }) }}</h1>
  <a>{{ $pgettext('menu', 'Open') }}</a>
</template>
`

// The ids of the messages above.
var (
	idSave  = catalog.MessageID("", "Save")[:8]
	idHello = catalog.MessageID("", "Hello %{name}")[:8]
	idOpen  = catalog.MessageID("menu", "Open")[:8]
	idFiles = catalog.MessageID("", "%{count} file")[:8]
)

// workspace creates the catalogs and the code in a new directory and makes
// it the working directory.
func workspace(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"locale/de.po": dePO, "locale/zh_CN.po": zhPO, "src/App.vue": appVue}
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	t.Chdir(dir)
}

// run executes the command line and returns what it printed.
func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRootCmd()
	root.SetArgs(args)
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&out)
	root.SetErr(&out)
	err := root.Execute()
	return out.String(), err
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestStats(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "stats", "locale")

	require.NoError(t, err)
	assert.Equal(t, `lang   untranslated  fuzzy  translated  total  file
de     3             0      1           4      locale/de.po
zh_CN  0             1      3           4      locale/zh_CN.po
`, out)
}

func TestListShowsWhatNeedsWork(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "list", "locale")
	require.NoError(t, err)
	assert.Equal(t, `@ all
`+idHello+`  fuzzy:zh_CN  "Hello %{name}"
@ de
`+idOpen+`  [menu] "Open"
`+idFiles+`  "%{count} file" | plural "%{count} files"
# 3 of 4 messages match --status todo
`, out)

	out, err = run(t, "", "list", "locale/zh_CN.po")
	require.NoError(t, err)
	assert.Equal(t, idHello+`  fuzzy:zh_CN  "Hello %{name}"
# 1 of 4 messages match --status todo
`, out)

	out, err = run(t, "", "list", "locale", "--limit", "1", "--offset", "1", "--exclude", "zh_CN")
	require.NoError(t, err)
	assert.Equal(t, idOpen+`  [menu] "Open"
# 3 of 4 messages match --status todo; 1 more with --offset 2
`, out)
}

func TestListSearchesTranslations(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "list", "locale", "--status", "all", "--grep", "保存|^open$", "--translations")

	require.NoError(t, err)
	assert.Equal(t, `@ all
`+idSave+`  "Save"
    de: "Speichern"
    zh_CN: "保存"
`+idOpen+`  [menu] "Open"
    zh_CN: "打开"
# 2 of 4 messages match --status all --grep "保存|^open$"
`, out)
}

func TestListRejectsUnknownSelections(t *testing.T) {
	workspace(t)

	_, err := run(t, "", "list", "locale", "--lang", "fr")
	assert.EqualError(t, err, `no catalog for language "fr" in locale (have: de, zh_CN)`)

	_, err = run(t, "", "list", "locale", "--status", "done")
	assert.EqualError(t, err, `--status "done": use todo, untranslated, fuzzy, translated or all`)

	_, err = run(t, "", "list", "src")
	assert.EqualError(t, err, "no .po file in src")
}

func TestShowPrintsTranslationsAndCode(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "show", "locale", idHello[:4], idOpen, idFiles, "--context", "1", "--src", ".")

	require.NoError(t, err)
	assert.Equal(t, idHello+`
  msgid: "Hello %{name}"
  untranslated: de
  zh_CN (fuzzy): "你好"
  src/App.vue
       1  <template>
  >    2    <h1>{{ $gettext('Hello %{name}', { name }) }}</h1>
       3    <a>{{ $pgettext('menu', 'Open') }}</a>

`+idOpen+`
  msgctxt: "menu"
  msgid: "Open"
  untranslated: de
  zh_CN: "打开"
  src/App.vue
       2    <h1>{{ $gettext('Hello %{name}', { name }) }}</h1>
  >    3    <a>{{ $pgettext('menu', 'Open') }}</a>
       4  </template>

`+idFiles+`
  msgid: "%{count} file"
  msgid_plural: "%{count} files"
  plural forms: 1 (zh_CN), 2 (de)
  untranslated: de
  zh_CN: "%{count} 个文件"
  code: not found, the message may no longer be in use
`, out)
}

func TestShowRejectsUnknownAndAmbiguousIDs(t *testing.T) {
	workspace(t)

	_, err := run(t, "", "show", "locale", "ffff")
	assert.EqualError(t, err, "no message with id \"ffff\" in de, zh_CN; `pofile list` prints the ids")

	_, err = run(t, "", "show", "locale", "e")
	assert.EqualError(t, err, `id "e" matches 2 messages: `+idSave+` "Save", `+idHello+` "Hello %{name}"`)
}

func TestSetWritesOneTranslation(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "set", "locale", idOpen, "Öffnen", "--lang", "de")
	require.NoError(t, err)
	assert.Equal(t, "applied 1, unchanged 0, failed 0 (locale/de.po)\n", out)
	assert.Equal(t, strings.Replace(dePO, "msgid \"Open\"\nmsgstr \"\"", "msgid \"Open\"\nmsgstr \"Öffnen\"", 1), read(t, "locale/de.po"))

	// A confirmed translation is no longer fuzzy.
	_, err = run(t, "", "set", "locale/zh_CN.po", idHello, "你好，%{name}")
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(zhPO, "#, fuzzy\nmsgid \"Hello %{name}\"\nmsgstr \"你好\"", "msgid \"Hello %{name}\"\nmsgstr \"你好，%{name}\"", 1), read(t, "locale/zh_CN.po"))

	out, err = run(t, "", "set", "locale", idOpen, "Öffnen")
	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, "applied 0, unchanged 0, failed 1\nfailed  set: no language given, and there are 2 catalogs: de, zh_CN\n", out)
}

func TestApplyWritesWhatPassesTheChecks(t *testing.T) {
	workspace(t)

	input := `{"id": "` + idHello + `", "msgstr": {"de": "Hallo %{name}", "zh_CN": "你好，%{nom}"}}
{"msgid": "Open", "msgctxt": "menu", "lang": "de", "msgstr": "Öffnen"}
{"id": "` + idFiles + `", "lang": "de", "msgstr": ["%{count} Datei"]}
{"id": "` + idSave + `", "lang": "de", "msgstr": "Speichern"}
{"id": "` + idSave + `", "lang": "fr", "msgstr": "Enregistrer"}
[{"id": "` + idFiles + `", "lang": "de", "msgstr": ["eine Datei", "%{count} Dateien"], "fuzzy": true}]
`
	out, err := run(t, input, "apply", "locale")

	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, `applied 3, unchanged 1, failed 3 (locale/de.po)
failed  item 1 zh_CN `+idHello+`: %{nom} not in the source text (it has: %{name}); %{name} missing from the translation
failed  item 3 de `+idFiles+`: expected 2 msgstr, got 1
failed  item 5 fr: no catalog for language "fr" (have: de, zh_CN)
`, out)
	assert.Equal(t, zhPO, read(t, "locale/zh_CN.po"))
	assert.Equal(t, `msgid ""
msgstr ""
"Language: de\n"
"Plural-Forms: nplurals=2; plural=n != 1;\n"

msgid "Save"
msgstr "Speichern"

msgid "Hello %{name}"
msgstr "Hallo %{name}"

msgctxt "menu"
msgid "Open"
msgstr "Öffnen"

#, fuzzy
msgid "%{count} file"
msgid_plural "%{count} files"
msgstr[0] "eine Datei"
msgstr[1] "%{count} Dateien"
`, read(t, "locale/de.po"))
}

func TestApplyOptions(t *testing.T) {
	workspace(t)
	bad := `{"id": "` + idHello + `", "lang": "de", "msgstr": "Hallo"}`

	out, err := run(t, bad, "apply", "locale", "--dry-run", "--force")
	require.NoError(t, err)
	assert.Equal(t, "would apply 1, unchanged 0, failed 0 (locale/de.po)\n", out)
	assert.Equal(t, dePO, read(t, "locale/de.po"))

	require.NoError(t, os.WriteFile("edits.json", []byte(bad), 0o644))
	_, err = run(t, "", "apply", "locale", "--force", "--file", "edits.json")
	require.NoError(t, err)
	assert.Contains(t, read(t, "locale/de.po"), "msgid \"Hello %{name}\"\nmsgstr \"Hallo\"\n")

	// An empty translation takes the message back to untranslated.
	_, err = run(t, `{"id": "`+idFiles+`", "lang": "zh_CN", "msgstr": ""}`, "apply", "locale")
	require.NoError(t, err)
	assert.Contains(t, read(t, "locale/zh_CN.po"), "msgid_plural \"%{count} files\"\nmsgstr[0] \"\"\n")
}

func TestApplyRejectsMalformedInput(t *testing.T) {
	workspace(t)
	inputs := map[string]string{
		``:                                           "no translations in the input; see `pofile apply --help` for the format",
		`{"id": "a", "msgstr": "x"} oops`:            "input after item 1 is not JSON: invalid character 'o' looking for beginning of value",
		`{"id": "a", "translation": "x"}`:            `item 1: json: unknown field "translation"`,
		`{"lang": "de", "msgstr": "x"}`:              `item 1: needs an "id" or a "msgid"`,
		`{"id": "a", "lang": "de"}`:                  `item 1: needs a "msgstr"`,
		`{"id": "a", "msgstr": 1}`:                   `item 1: "msgstr" must be a string, a list of strings or an object of those by language`,
		`{"id": "a", "msgstr": {"de": 1}}`:           `item 1: "msgstr" for de must be a string or a list of strings`,
		`{"id":"a","lang":"de","msgstr":{"de":"x"}}`: `item 1: "lang" cannot be combined with a "msgstr" that is keyed by language`,
	}
	for input, want := range inputs {
		_, err := run(t, input, "apply", "locale")
		assert.EqualError(t, err, want, input)
	}
	assert.Equal(t, dePO, read(t, "locale/de.po"))
}

func TestCheckReportsBrokenTranslations(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "check", "locale")
	require.NoError(t, err)
	assert.Equal(t, "# 0 errors, 0 warnings in 2 catalogs\n", out)

	_, err = run(t, `{"id": "`+idSave+`", "msgstr": {"de": "Speichern %s", "zh_CN": " 保存"}}`, "apply", "locale", "--force")
	require.NoError(t, err)

	out, err = run(t, "", "check", "locale")
	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, `error de `+idSave+` placeholder: %s not in the source text (it has: none)  "Save"
# 1 errors, 1 warnings in 2 catalogs (--warnings lists the warnings)
`, out)

	out, err = run(t, "", "check", "locale", "--warnings", "--lang", "zh_CN")
	require.NoError(t, err)
	assert.Equal(t, `warning zh_CN `+idSave+` whitespace: leading or trailing space differs from the source text  "Save"
# 0 errors, 1 warnings in 1 catalogs
`, out)
}

func TestCommandsExplainWrongUsage(t *testing.T) {
	workspace(t)

	_, err := run(t, "", "show", "locale")
	assert.EqualError(t, err, "requires at least 2 arg(s), only received 1\nusage: pofile show <path> <id>... [flags]")
}
