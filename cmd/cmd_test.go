package cmd

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/0xJacky/pofile/internal/source"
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

	_, err = run(t, `{"id": "`+idSave+`", "msgstr": {"de": "Speichern {0}", "zh_CN": " 保存"}}`, "apply", "locale", "--force")
	require.NoError(t, err)

	out, err = run(t, "", "check", "locale")
	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, `error de `+idSave+` placeholder: {0} not in the source text (it has: none)  "Save"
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

// decode runs a command with --json and parses what it prints.
func decode[T any](t *testing.T, stdin string, args ...string) T {
	t.Helper()
	out, err := run(t, stdin, append(args, "--json")...)
	require.NoError(t, err)
	var value T
	require.NoError(t, json.Unmarshal([]byte(out), &value), out)
	return value
}

func TestJSONOutput(t *testing.T) {
	workspace(t)

	stats := decode[[]fileStats](t, "", "stats", "locale", "--lang", "de")
	assert.Equal(t, []fileStats{{Lang: "de", File: "locale/de.po", Total: 4, Translated: 1, Untranslated: 3}}, stats)

	list := decode[listing](t, "", "list", "locale", "--limit", "1", "--translations")
	assert.Equal(t, listing{
		Matched: 3, Total: 4,
		Messages: []listedMessage{{
			ID: idHello, MsgID: "Hello %{name}",
			Langs: []string{"de", "zh_CN"}, Fuzzy: []string{"zh_CN"},
			Translations: map[string][]string{"zh_CN": {"你好"}},
		}},
	}, list)

	shown := decode[[]shownMessage](t, "", "show", "locale", idOpen, idFiles, "--src", ".", "--context", "0")
	require.Len(t, shown, 2)
	assert.Equal(t, shownMessage{
		ID: idOpen, Msgctxt: "menu", MsgID: "Open",
		Untranslated: []string{"de"},
		Translations: map[string][]string{"zh_CN": {"打开"}},
		Uses:         1,
		Code: []source.Snippet{{
			File: "src/App.vue", Start: 3, Hits: []int{3},
			Lines: []string{"  <a>{{ $pgettext('menu', 'Open') }}</a>"},
		}},
	}, shown[0])
	assert.Equal(t, map[string]int{"de": 2, "zh_CN": 1}, shown[1].PluralForms)
	assert.Zero(t, shown[1].Uses)

	applied := decode[applyResult](t, `{"id": "`+idOpen+`", "lang": "de", "msgstr": "Öffnen "}`, "apply", "locale")
	assert.Equal(t, applyResult{
		Applied:  1,
		Failed:   []applyReport{},
		Warnings: []applyReport{{Item: "item 1", Lang: "de", ID: idOpen, Message: "leading or trailing space differs from the source text"}},
		Files:    []string{"locale/de.po"},
	}, applied)

	checked := decode[checkResult](t, "", "check", "locale", "--warnings")
	assert.Equal(t, checkResult{
		Warnings: 1,
		Problems: []checkProblem{{
			Lang: "de", ID: idOpen, Kind: "whitespace", Warning: true,
			Message: "leading or trailing space differs from the source text", MsgID: "Open",
		}},
	}, checked)
}

func TestApplyReportsFailuresAsJSON(t *testing.T) {
	workspace(t)

	out, err := run(t, `{"msgid": "Nowhere", "lang": "de", "msgstr": "x"}`, "apply", "locale", "--json")

	assert.ErrorIs(t, err, errReported)
	var result applyResult
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	assert.Equal(t, []applyReport{{Item: "item 1", Lang: "de", Message: `no message with msgid "Nowhere"`}}, result.Failed)
	assert.Empty(t, result.Files)
}

func TestApplySkipsCatalogsWithoutTheMessage(t *testing.T) {
	workspace(t)
	require.NoError(t, os.WriteFile("locale/fr.po", []byte("msgid \"\"\nmsgstr \"Language: fr\\n\"\n\nmsgid \"Save\"\nmsgstr \"\"\n"), 0o644))

	out, err := run(t, `{"id": "`+idOpen+`", "msgstr": {"fr": "Ouvrir", "de": "Öffnen"}}`, "apply", "locale")

	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, `applied 1, unchanged 0, failed 1 (locale/de.po)
failed  item 1 fr `+idOpen+`: the message is not in locale/fr.po
`, out)
}

func TestSetWritesPluralFormsAndTheFuzzyFlag(t *testing.T) {
	workspace(t)

	_, err := run(t, "", "set", "locale/de.po", idFiles, "eine Datei", "%{count} Dateien", "--fuzzy")
	require.NoError(t, err)
	assert.Contains(t, read(t, "locale/de.po"),
		"#, fuzzy\nmsgid \"%{count} file\"\nmsgid_plural \"%{count} files\"\nmsgstr[0] \"eine Datei\"\nmsgstr[1] \"%{count} Dateien\"\n")

	out, err := run(t, "", "set", "locale/de.po", idHello, "Hallo")
	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, "applied 0, unchanged 0, failed 1\nfailed  set de "+idHello+": %{name} missing from the translation\n", out)

	_, err = run(t, "", "set", "locale/de.po", idHello, "Hallo", "--force")
	require.NoError(t, err)
	assert.Contains(t, read(t, "locale/de.po"), "msgid \"Hello %{name}\"\nmsgstr \"Hallo\"\n")
}

func TestListCutsLongTexts(t *testing.T) {
	workspace(t)
	long := strings.Repeat("word ", 30)
	require.NoError(t, os.WriteFile("locale/de.po", []byte("msgid \""+long+"\"\nmsgstr \"\"\n"), 0o644))

	out, err := run(t, "", "list", "locale/de.po")
	require.NoError(t, err)
	assert.Contains(t, out, `"`+long[:100]+`…"`)

	out, err = run(t, "", "list", "locale/de.po", "--full")
	require.NoError(t, err)
	assert.Contains(t, out, `"`+long+`"`)
}

func TestListPointsOutTheSourceLanguage(t *testing.T) {
	workspace(t)
	require.NoError(t, os.WriteFile("locale/en.po", []byte(strings.ReplaceAll(strings.ReplaceAll(dePO, "Language: de", "Language: en"), `"Speichern"`, `""`)), 0o644))
	hint := "# en has next to no translations. If it only mirrors the source text, add --exclude en\n"

	out, err := run(t, "", "list", "locale")
	require.NoError(t, err)
	assert.Contains(t, out, "@ en\n"+idSave+`  "Save"`)
	assert.True(t, strings.HasSuffix(out, hint), out)

	// The hint is for a first look. It goes once a choice has been made.
	for _, flags := range [][]string{{"--exclude", "en"}, {"--lang", "en"}, {"--status", "all"}} {
		out, err = run(t, "", append([]string{"list", "locale"}, flags...)...)
		require.NoError(t, err)
		assert.NotContains(t, out, hint)
	}
}

func TestShowOptions(t *testing.T) {
	workspace(t)
	require.NoError(t, os.WriteFile("src/more.ts", []byte("a($gettext('Save'))\n\n\n\nb($gettext('Save'))\n\n\n\nc($gettext('Save'))\n"), 0o644))

	out, err := run(t, "", "show", "locale", idSave, "--src", ".", "--context", "0", "--max-uses", "2", "--lang", "de")
	require.NoError(t, err)
	assert.Equal(t, idSave+`
  msgid: "Save"
  de: "Speichern"
  code: 3 uses, showing 2 (--max-uses for more)
  src/more.ts
  >    1  a($gettext('Save'))
  src/more.ts
  >    5  b($gettext('Save'))
`, out)

	out, err = run(t, "", "show", "locale", idSave, "--no-code", "--lang", "zh_CN")
	require.NoError(t, err)
	assert.Equal(t, idSave+"\n  msgid: \"Save\"\n  zh_CN: \"保存\"\n", out)
}

// Without --src the code is the git repository of the catalog, minus what
// it ignores.
func TestShowSearchesTheGitRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	workspace(t)
	require.NoError(t, exec.Command("git", "init", "--quiet").Run())
	require.NoError(t, os.WriteFile(".gitignore", []byte("dist/\n"), 0o644))
	require.NoError(t, os.MkdirAll("dist", 0o755))
	require.NoError(t, os.WriteFile("dist/bundle.js", []byte("x($pgettext('menu', 'Open'))\n"), 0o644))
	t.Chdir("locale")

	out, err := run(t, "", "show", "de.po", idOpen, "--context", "0")

	require.NoError(t, err)
	assert.Equal(t, idOpen+`
  msgctxt: "menu"
  msgid: "Open"
  untranslated: de
  `+mustAbs(t, "../src/App.vue")+`
  >    3    <a>{{ $pgettext('menu', 'Open') }}</a>
`, out)
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	require.NoError(t, err)
	resolved, err := filepath.EvalSymlinks(abs)
	require.NoError(t, err)
	return resolved
}

func TestBuildWritesTranslationsJSON(t *testing.T) {
	workspace(t)

	_, err := run(t, "", "build", "--file", "locale/zh_CN.po")
	require.NoError(t, err)
	assert.JSONEq(t, `{"zh_CN": {"Save": "保存", "Open": {"menu": "打开"}, "%{count} file": "%{count} 个文件"}}`, read(t, "translations.json"))

	_, err = run(t, "", "build", "--dir", "locale")
	require.NoError(t, err)
	var built map[string]map[string]any
	require.NoError(t, json.Unmarshal([]byte(read(t, "translations.json")), &built))
	assert.Equal(t, "Speichern", built["de"]["Save"])
	assert.Equal(t, "保存", built["zh_CN"]["Save"])
}

func TestBuildRejectsDuplicateLanguages(t *testing.T) {
	workspace(t)
	t.Chdir("locale")
	adminPO := strings.Replace(dePO, "Speichern", "Sichern", 1)
	require.NoError(t, os.WriteFile("admin.po", []byte(adminPO), 0o644))

	_, err := run(t, "", "build", "--file", "admin.po")
	require.NoError(t, err)
	previous := read(t, "translations.json")

	_, err = run(t, "", "build", "--dir", ".")

	assert.EqualError(t, err, `admin.po and de.po both map to "de" in translations.json`)
	assert.Equal(t, previous, read(t, "translations.json"))
}

func TestCatalogsOfOneLanguageAreRejected(t *testing.T) {
	workspace(t)
	require.NoError(t, os.MkdirAll("locale/admin", 0o755))
	require.NoError(t, os.WriteFile("locale/admin/de.po", []byte(dePO), 0o644))

	_, err := run(t, "", "stats", "locale")
	assert.EqualError(t, err, "locale/admin/de.po and locale/de.po are both catalogs for de; pass one of them instead of locale")

	_, err = run(t, "", "stats", "locale/admin")
	assert.NoError(t, err)
}

func TestSetRejectsPluralFormsForASingleMessage(t *testing.T) {
	workspace(t)

	out, err := run(t, "", "set", "locale/de.po", idOpen, "Öffnen", "Öffnen alle", "--force")

	assert.ErrorIs(t, err, errReported)
	assert.Equal(t, "applied 0, unchanged 0, failed 1\nfailed  set de "+idOpen+": the message has no plural forms, but 2 msgstr were given\n", out)
	assert.Equal(t, dePO, read(t, "locale/de.po"))
}

func TestApplyFailsWhenACatalogCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write to a read-only directory")
	}
	workspace(t)
	// What goes into the catalog that cannot be written is reported as
	// failed, and the other catalog is saved all the same.
	require.NoError(t, os.MkdirAll("writable", 0o755))
	require.NoError(t, os.Rename("locale/zh_CN.po", "writable/zh_CN.po"))
	require.NoError(t, os.Symlink("../writable/zh_CN.po", "locale/zh_CN.po"))
	require.NoError(t, os.Chmod("locale", 0o555))
	t.Cleanup(func() { _ = os.Chmod("locale", 0o755) })

	out, err := run(t, `{"id": "`+idOpen+`", "msgstr": {"de": "Öffnen", "zh_CN": "开启"}}`, "apply", "locale")

	assert.ErrorIs(t, err, errReported)
	lines := strings.Split(out, "\n")
	assert.Equal(t, "applied 1, unchanged 0, failed 1 (locale/zh_CN.po)", lines[0])
	assert.True(t, strings.HasPrefix(lines[1], "failed  item 1 de "+idOpen+": not saved: "), lines[1])
	assert.Contains(t, lines[1], "permission denied")
	assert.Equal(t, dePO, read(t, "locale/de.po"))
	assert.Contains(t, read(t, "writable/zh_CN.po"), "msgstr \"开启\"")
}

func TestApplyKeepsASymbolicLinkToACatalog(t *testing.T) {
	workspace(t)
	require.NoError(t, os.MkdirAll("shared", 0o755))
	require.NoError(t, os.Rename("locale/de.po", "shared/de.po"))
	require.NoError(t, os.Symlink("../shared/de.po", "locale/de.po"))

	_, err := run(t, "", "set", "locale/de.po", idOpen, "Öffnen")
	require.NoError(t, err)

	info, err := os.Lstat("locale/de.po")
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink, "the link was replaced by a file")
	assert.Contains(t, read(t, "shared/de.po"), "msgstr \"Öffnen\"")
}

func TestApplyDoesNotTakeNullForAnEmptyTranslation(t *testing.T) {
	workspace(t)
	inputs := map[string]string{
		`{"id": "a", "lang": "zh_CN", "msgstr": null}`:  `item 1: "msgstr" must be a string, a list of strings or an object of those by language`,
		`{"id": "a", "lang": "zh_CN", "msgstr": []}`:    `item 1: "msgstr" must be a string, a list of strings or an object of those by language`,
		`{"id": "a", "msgstr": {"zh_CN": null}}`:        `item 1: "msgstr" for zh_CN must be a string or a list of strings`,
		`{"id": "a", "msgstr": {"zh_CN": ["x", null]}}`: `item 1: "msgstr" for zh_CN must be a string or a list of strings`,
	}
	for input, want := range inputs {
		_, err := run(t, strings.Replace(input, `"a"`, `"`+idSave+`"`, 1), "apply", "locale")
		assert.EqualError(t, err, want, input)
	}
	assert.Equal(t, zhPO, read(t, "locale/zh_CN.po"))
}

func TestShowSurvivesOddInput(t *testing.T) {
	workspace(t)
	// A context without a msgid is a message of its own, and its text is
	// everywhere in the code.
	require.NoError(t, os.WriteFile("locale/de.po", []byte("msgctxt \"empty\"\nmsgid \"\"\nmsgstr \"\"\n"), 0o644))

	out, err := run(t, "", "show", "locale/de.po", catalog.MessageID("empty", "")[:8], "--src", ".")
	require.NoError(t, err)
	assert.Contains(t, out, "code: not found")

	out, err = run(t, "", "show", "locale/zh_CN.po", idOpen, "--src", ".", "--max-uses", "-1", "--context", "-5")
	require.NoError(t, err)
	assert.Contains(t, out, "code: 1 uses, showing 0")
}

func TestShowLooksNextToACatalogOutsideOfTheWorkingDirectory(t *testing.T) {
	workspace(t)
	project, err := os.Getwd()
	require.NoError(t, err)
	// The command runs somewhere else, in a directory with code of its own.
	elsewhere := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(elsewhere, "other.ts"), []byte("$pgettext('menu', 'Open')\n"), 0o644))
	t.Chdir(elsewhere)

	out, err := run(t, "", "show", filepath.Join(project, "locale", "zh_CN.po"), idOpen)

	require.NoError(t, err)
	assert.NotContains(t, out, "other.ts")
}

func TestBuildLeavesTemplatesOut(t *testing.T) {
	workspace(t)
	require.NoError(t, os.WriteFile("locale/messages.pot", []byte("msgid \"\"\nmsgstr \"\"\n\nmsgid \"Save\"\nmsgstr \"\"\n"), 0o644))

	_, err := run(t, "", "build", "--dir", "locale")
	require.NoError(t, err)

	var built map[string]any
	require.NoError(t, json.Unmarshal([]byte(read(t, "translations.json")), &built))
	assert.ElementsMatch(t, []string{"de", "zh_CN"}, slices.Collect(maps.Keys(built)))
}

// A reference of a catalog must not make show print a file that is not
// part of the project.
func TestShowDoesNotFollowReferencesOutOfTheProject(t *testing.T) {
	workspace(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("password\n"), 0o644))
	require.NoError(t, os.WriteFile("locale/de.po", []byte("#: "+secret+":1 ../../../../../../etc/hosts:1\nmsgid \"New\"\nmsgstr \"\"\n"), 0o644))

	out, err := run(t, "", "show", "locale/de.po", catalog.MessageID("", "New")[:8], "--src", ".")

	require.NoError(t, err)
	assert.Contains(t, out, "code: not found")
	assert.NotContains(t, out, "password")
}

func TestVersion(t *testing.T) {
	out, err := run(t, "", "--version")
	require.NoError(t, err)
	assert.Equal(t, "(devel)\n", out)
}
